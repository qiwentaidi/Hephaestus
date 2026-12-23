package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"hephaestus-backend/lib/pentest"
	aipkg "hephaestus-backend/pkg/ai"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/findingevidence"
	"hephaestus-backend/pkg/logger"
)

// Scan findings live in the scan domain (vulnerability_info /
// vuln_scan_js_vulnerability), not in pentest_findings. They have no AI project
// or conversation, so a retest conversation is created in a dedicated project
// derived from the scan task and the result is written back by scan reference.

const (
	scanFindingSourceWeb = "web"
	scanFindingSourceJS  = "js"

	scanRetestResultStillVulnerable = "still_vulnerable"
	scanRetestResultFixed           = "fixed"
	scanRetestResultInconclusive    = "inconclusive"
)

// openScanFindingDB is replaced by tests. Production uses the application DB,
// which also holds the pentest store tables.
var openScanFindingDB = func() (*gorm.DB, error) { return database.GetDB() }

// openScanRetestStore is replaced by tests so the prepare handler can run
// without the application-wide database singleton.
var openScanRetestStore = func(ctx context.Context) (*pentest.SQLStore, error) {
	return aipkg.StoreFromAppDB(ctx)
}

type scanFindingRecord struct {
	Source             string
	TaskID             string
	Version            int
	NativeID           string
	TaskName           string
	Title              string
	Severity           string
	URL                string
	VulnerabilityType  string
	TemplateID         string
	Method             string
	Request            string
	Response           string
	Description        string
	Impact             string
	Remediation        string
	Extract            string
	Reference          string
	Confidence         string
	ConfidenceReason   string
	PrincipleDetection bool
	CreatedAt          time.Time
}

func normalizeScanFindingID(raw string) string {
	value := strings.TrimSpace(raw)
	// Accept "#id", "web:task@v2#id" and the raw id so operators and models can
	// paste the reference form shown by the scan detail page.
	if index := strings.LastIndex(value, "#"); index >= 0 {
		if tail := strings.TrimSpace(value[index+1:]); tail != "" {
			value = tail
		}
	}
	return strings.TrimSpace(value)
}

func loadScanFindingByID(ctx context.Context, db *gorm.DB, rawID string) (scanFindingRecord, error) {
	id := normalizeScanFindingID(rawID)
	if id == "" || db == nil {
		return scanFindingRecord{}, sql.ErrNoRows
	}
	var web database.VulnerabilityInfo
	err := db.WithContext(ctx).Where("id = ?", id).First(&web).Error
	if err == nil {
		return scanFindingFromWeb(ctx, db, web), nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return scanFindingRecord{}, err
	}
	var js database.VulnScanJSVulnerability
	err = db.WithContext(ctx).Where("id = ?", id).First(&js).Error
	if err == nil {
		return scanFindingFromJS(ctx, db, js), nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return scanFindingRecord{}, sql.ErrNoRows
	}
	return scanFindingRecord{}, err
}

func scanFindingFromWeb(ctx context.Context, db *gorm.DB, row database.VulnerabilityInfo) scanFindingRecord {
	return scanFindingRecord{
		Source:             scanFindingSourceWeb,
		TaskID:             row.TaskID,
		Version:            row.Version,
		NativeID:           row.ID,
		TaskName:           scanTaskName(ctx, db, row.TaskID, row.Version),
		Title:              row.VulnName,
		Severity:           row.Severity,
		URL:                row.VulnURL,
		VulnerabilityType:  row.Protocol,
		TemplateID:         row.TemplateID,
		Request:            row.Request,
		Response:           row.Response,
		Description:        row.Description,
		Impact:             row.Impact,
		Remediation:        row.Remediation,
		Extract:            row.Extract,
		Reference:          row.Reference,
		PrincipleDetection: row.PrincipDetection,
	}
}

func scanFindingFromJS(ctx context.Context, db *gorm.DB, row database.VulnScanJSVulnerability) scanFindingRecord {
	return scanFindingRecord{
		Source:            scanFindingSourceJS,
		TaskID:            row.TaskID,
		Version:           row.Version,
		NativeID:          row.ID,
		TaskName:          scanTaskName(ctx, db, row.TaskID, row.Version),
		Title:             row.Title,
		Severity:          row.Level,
		URL:               row.URL,
		VulnerabilityType: row.Type,
		Method:            row.Method,
		Request:           row.Request,
		Response:          row.Response,
		Description:       row.Description,
		Confidence:        row.Confidence,
		ConfidenceReason:  row.ConfidenceReason,
		CreatedAt:         row.CreatedAt,
	}
}

func scanTaskName(ctx context.Context, db *gorm.DB, taskID string, version int) string {
	if db == nil || strings.TrimSpace(taskID) == "" {
		return ""
	}
	var task database.VulnScanTask
	if err := db.WithContext(ctx).Where("id = ? AND version = ?", taskID, version).First(&task).Error; err != nil {
		return ""
	}
	return task.TaskName
}

func listScanFindingRetests(ctx context.Context, db *gorm.DB, finding scanFindingRecord) ([]database.ScanFindingRetest, error) {
	if db == nil {
		return nil, fmt.Errorf("scan finding database is not configured")
	}
	rows := make([]database.ScanFindingRetest, 0, 4)
	err := db.WithContext(ctx).
		Where("source = ? AND task_id = ? AND version = ? AND native_id = ?", finding.Source, finding.TaskID, finding.Version, finding.NativeID).
		Order("created_at DESC").
		Find(&rows).Error
	return rows, err
}

func recordScanFindingRetest(ctx context.Context, db *gorm.DB, finding scanFindingRecord, conversationID, result, summary, evidence string, executionRefs []string) (database.ScanFindingRetest, error) {
	if db == nil {
		return database.ScanFindingRetest{}, fmt.Errorf("scan finding database is not configured")
	}
	switch result {
	case scanRetestResultStillVulnerable, scanRetestResultFixed, scanRetestResultInconclusive:
	default:
		return database.ScanFindingRetest{}, fmt.Errorf("result 必须是 still_vulnerable、fixed 或 inconclusive")
	}
	if strings.TrimSpace(summary) == "" {
		return database.ScanFindingRetest{}, fmt.Errorf("summary 不能为空")
	}
	encodedRefs := "[]"
	if len(executionRefs) > 0 {
		data, err := json.Marshal(executionRefs)
		if err != nil {
			return database.ScanFindingRetest{}, err
		}
		encodedRefs = string(data)
	}
	row := database.ScanFindingRetest{
		ID:             uuid.NewString(),
		Source:         finding.Source,
		TaskID:         finding.TaskID,
		Version:        finding.Version,
		NativeID:       finding.NativeID,
		ConversationID: conversationID,
		Result:         result,
		Summary:        summary,
		Evidence:       evidence,
		ExecutionRefs:  encodedRefs,
		CreatedAt:      time.Now(),
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		return database.ScanFindingRetest{}, err
	}
	return row, nil
}

func scanFindingRetestView(row database.ScanFindingRetest) gin.H {
	refs := []string{}
	_ = json.Unmarshal([]byte(row.ExecutionRefs), &refs)
	return gin.H{
		"id":             row.ID,
		"source":         row.Source,
		"taskId":         row.TaskID,
		"version":        row.Version,
		"nativeId":       row.NativeID,
		"conversationId": row.ConversationID,
		"result":         row.Result,
		"summary":        row.Summary,
		"evidence":       row.Evidence,
		"executionRefs":  refs,
		"createdAt":      row.CreatedAt.Format(time.RFC3339),
	}
}

// scanFindingRetestContext is the read-only half of the retest tool contract.
// The model must still perform the actual request; this only supplies evidence.
func scanFindingRetestContext(finding scanFindingRecord, retests []database.ScanFindingRetest) gin.H {
	history := make([]gin.H, 0, len(retests))
	for _, retest := range retests {
		history = append(history, scanFindingRetestView(retest))
	}
	return gin.H{
		"findingId":            "#" + finding.NativeID,
		"kind":                 "scan",
		"source":               finding.Source,
		"taskId":               finding.TaskID,
		"version":              finding.Version,
		"taskName":             finding.TaskName,
		"title":                finding.Title,
		"severity":             finding.Severity,
		"target":               finding.URL,
		"vulnerabilityType":    finding.VulnerabilityType,
		"templateId":           finding.TemplateID,
		"method":               finding.Method,
		"description":          finding.Description,
		"impact":               finding.Impact,
		"recommendation":       finding.Remediation,
		"extract":              finding.Extract,
		"reference":            finding.Reference,
		"confidence":           finding.Confidence,
		"confidenceReason":     finding.ConfidenceReason,
		"principleDetection":   finding.PrincipleDetection,
		"request":              finding.Request,
		"response":             finding.Response,
		"retests":              history,
		"origin":               "扫描任务漏洞（不属于任何 AI 项目，无需项目关联）",
		"writeBackTool":        "record_vulnerability_retest",
		"writeBackFindingHint": "#" + finding.NativeID,
		"instruction":          "仅对该扫描任务漏洞做一次最小化复核，遵守原扫描任务的目标与授权范围；请求失败不能直接判定为已修复。由本会话调用 record_vulnerability_retest 写回同一 findingId（可带 # 前缀），保留原始证据与人工处置状态，不重复创建 AI 漏洞记录。",
	}
}

// ScanRetestProjectID derives a stable project id for a scan task so repeated
// retests of the same task share one workspace without depending on names.
func scanRetestProjectID(taskID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("hephaestus/scan-finding-retest/"+strings.TrimSpace(taskID))).String()
}

func scanRetestProjectName(finding scanFindingRecord) string {
	name := firstNonEmptyPentest(finding.TaskName, finding.Title, finding.URL, finding.NativeID)
	return "复核 · " + name
}

func buildScanFindingRetestPrompt(finding scanFindingRecord, language string) string {
	request := truncateScanFindingText(finding.Request, 4000)
	response := truncateScanFindingText(finding.Response, 4000)
	description := truncateScanFindingText(finding.Description, 2000)
	impact := truncateScanFindingText(finding.Impact, 1200)
	remediation := truncateScanFindingText(finding.Remediation, 1200)
	confidence := strings.TrimSpace(strings.Join([]string{finding.Confidence, finding.ConfidenceReason}, " "))
	if language == "en" {
		return strings.Join([]string{
			fmt.Sprintf("Perform one targeted retest of a vulnerability found by a scan task. This is an independent conversation; it is not tied to any AI project."),
			fmt.Sprintf("Finding reference: %s:%s@v%d#%s", finding.Source, finding.TaskID, finding.Version, finding.NativeID),
			fmt.Sprintf("Finding ID: #%s", finding.NativeID),
			fmt.Sprintf("Source: %s (web = web vulnerability scan, js = JS analysis)", finding.Source),
			fmt.Sprintf("Task: %s", finding.TaskName),
			fmt.Sprintf("Target: %s", finding.URL),
			fmt.Sprintf("Title: %s", finding.Title),
			fmt.Sprintf("Severity: %s", finding.Severity),
			fmt.Sprintf("Type: %s", finding.VulnerabilityType),
			"Description:\n" + description,
			"Impact:\n" + impact,
			"Original remediation (reference only):\n" + remediation,
			"Scanner confidence:\n" + confidence,
			"Original request (may be truncated; verify with the tool):\n" + request,
			"Original response (may be truncated; verify with the tool):\n" + response,
			strings.Join([]string{
				"Requirements:",
				fmt.Sprintf("1. First call retest_vulnerability with findingId \"#%s\" to load the complete original evidence and retest history; never conclude from the excerpts above alone.", finding.NativeID),
				"2. Test only this finding, respect the scan task's authorized targets and scope, and use the smallest necessary requests. Do not create scan tasks or expand into a full assessment.",
				"3. The executing conversation must call record_vulnerability_retest for the same findingId with result still_vulnerable, fixed or inconclusive, plus real execution references. A failed request never establishes that the issue is fixed.",
				"4. Do not create a duplicate AI finding and do not overwrite original evidence or human disposition.",
			}, "\n"),
		}, "\n\n")
	}
	return strings.Join([]string{
		fmt.Sprintf("请对扫描任务中发现的一个漏洞做一次定向复核。这是独立会话，不关联任何 AI 项目。"),
		fmt.Sprintf("漏洞引用：%s:%s@v%d#%s", finding.Source, finding.TaskID, finding.Version, finding.NativeID),
		fmt.Sprintf("漏洞 ID：#%s", finding.NativeID),
		fmt.Sprintf("来源：%s（web = Web 漏洞扫描，js = JS 分析）", finding.Source),
		fmt.Sprintf("任务：%s", finding.TaskName),
		fmt.Sprintf("目标：%s", finding.URL),
		fmt.Sprintf("标题：%s", finding.Title),
		fmt.Sprintf("严重等级：%s", finding.Severity),
		fmt.Sprintf("类型：%s", finding.VulnerabilityType),
		"描述：\n" + description,
		"影响：\n" + impact,
		"原始修复建议（仅供参考）：\n" + remediation,
		"扫描置信度：\n" + confidence,
		"原始请求（可能截断，以工具读取为准）：\n" + request,
		"原始响应（可能截断，以工具读取为准）：\n" + response,
		strings.Join([]string{
			"要求：",
			fmt.Sprintf("1. 先调用 retest_vulnerability，findingId 传入 \"#%s\"，读取完整原始证据和既往复核记录；不要只凭上面的摘录下结论。", finding.NativeID),
			"2. 只验证该漏洞，遵守原扫描任务的授权目标和范围，使用最小化请求；不创建新的扫描任务，不扩展为全面扫描。",
			"3. 由本会话调用 record_vulnerability_retest 写回同一 findingId，result 使用 still_vulnerable、fixed 或 inconclusive，并附本次真实执行引用；请求失败不能直接判定为已修复。",
			"4. 不重复创建 AI 漏洞记录，不覆盖原始证据或人工处置状态。",
		}, "\n"),
	}, "\n\n")
}

func truncateScanFindingText(value string, limit int) string {
	if limit <= 0 || value == "" {
		return value
	}
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit]) + "\n…（内容已截断，请用工具读取完整记录）"
}

type scanFindingRetestPrepareRequest struct {
	Source   string `json:"source"`
	TaskID   string `json:"taskId"`
	Version  int    `json:"version"`
	NativeID string `json:"nativeId"`
	Language string `json:"language"`
}

// PrepareScanFindingRetestHandler resolves a scan finding, ensures the retest
// workspace project exists, and returns the first message for the independent
// retest conversation. The caller then creates a normal solo session with it.
func PrepareScanFindingRetestHandler(c *gin.Context) {
	var req scanFindingRetestPrepareRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid retest request"})
		return
	}
	req.NativeID = normalizeScanFindingID(req.NativeID)
	if req.NativeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "nativeId 不能为空"})
		return
	}
	db, err := openScanFindingDB()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	finding, err := loadScanFindingByID(c.Request.Context(), db, req.NativeID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "扫描漏洞不存在: " + req.NativeID})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	if req.Source != "" && req.Source != finding.Source {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "source 与漏洞记录不一致"})
		return
	}
	if req.TaskID != "" && req.TaskID != finding.TaskID {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "taskId 与漏洞记录不一致"})
		return
	}
	if req.Version > 0 && req.Version != finding.Version {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "version 与漏洞记录不一致"})
		return
	}
	store, err := openScanRetestStore(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	project, err := ensureScanRetestProject(c.Request.Context(), store, finding)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	language := strings.TrimSpace(req.Language)
	if language == "" {
		language = "zh"
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"project":  projectViewBase(project),
		"content":  buildScanFindingRetestPrompt(finding, language),
		"target":   firstNonEmptyPentest(finding.URL, finding.TaskName, finding.NativeID),
		"finding":  scanFindingPrepareView(finding),
		"source":   finding.Source,
		"taskId":   finding.TaskID,
		"version":  finding.Version,
		"nativeId": finding.NativeID,
	}})
}

func scanFindingPrepareView(finding scanFindingRecord) gin.H {
	return gin.H{
		"source":   finding.Source,
		"taskId":   finding.TaskID,
		"version":  finding.Version,
		"nativeId": finding.NativeID,
		"taskName": finding.TaskName,
		"title":    finding.Title,
		"severity": finding.Severity,
		"target":   finding.URL,
	}
}

func ensureScanRetestProject(ctx context.Context, store *pentest.SQLStore, finding scanFindingRecord) (pentest.Project, error) {
	projectID := scanRetestProjectID(finding.TaskID)
	project, err := store.GetProject(ctx, projectID)
	if err == nil {
		return project, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return pentest.Project{}, err
	}
	return store.UpsertProject(ctx, pentest.Project{
		ID:          projectID,
		Name:        scanRetestProjectName(finding),
		Description: "扫描任务漏洞复核（自动创建，用于独立复核会话）",
		Status:      "active",
	})
}

// ListScanFindingRetestsHandler returns the AI retest history for one scan
// finding so the scan detail page can show conclusions next to the record.
func ListScanFindingRetestsHandler(c *gin.Context) {
	nativeID := normalizeScanFindingID(firstNonEmptyPentest(c.Query("id"), c.Query("nativeId")))
	if nativeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "id 不能为空"})
		return
	}
	db, err := openScanFindingDB()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	finding, err := loadScanFindingByID(c.Request.Context(), db, nativeID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "扫描漏洞不存在: " + nativeID})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	rows, err := listScanFindingRetests(c.Request.Context(), db, finding)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	views := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		views = append(views, scanFindingRetestView(row))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": views})
}

// ListScanFindingRetestSessionsHandler returns every retest conversation linked
// to one scan finding, including attempts that are still running or ended
// without saving a result. The immutable outcome history remains in
// ListScanFindingRetestsHandler.
func ListScanFindingRetestSessionsHandler(c *gin.Context) {
	nativeID := normalizeScanFindingID(firstNonEmptyPentest(c.Query("id"), c.Query("nativeId")))
	if nativeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "id 不能为空"})
		return
	}
	db, err := openScanFindingDB()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	finding, err := loadScanFindingByID(c.Request.Context(), db, nativeID)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "扫描漏洞不存在: " + nativeID})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	store, err := openScanRetestStore(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	links, err := store.ListFindingRetestSessions(c.Request.Context(), scanRetestSessionFilter(finding))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	views, err := findingRetestSessionViews(c.Request.Context(), store, links)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": views})
}

// runScanFindingRetestTool executes the retest tool contract when the finding
// id resolves to a scan finding rather than a project AI finding.
func runScanFindingRetestTool(ctx context.Context, cfg pentest.AgentLoopConfig, name string, args findingRetestToolArgs) (any, bool, error) {
	db, err := openScanFindingDB()
	if err != nil {
		return nil, true, err
	}
	finding, err := loadScanFindingByID(ctx, db, args.FindingID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, true, fmt.Errorf("未找到漏洞 %q：既不是当前项目的 AI 漏洞，也不是可访问的扫描任务漏洞", "#"+normalizeScanFindingID(args.FindingID))
	}
	if err != nil {
		return nil, true, err
	}
	switch name {
	case "retest_vulnerability":
		retests, err := listScanFindingRetests(ctx, db, finding)
		if err != nil {
			return nil, true, err
		}
		if linkErr := beginScanRetestSession(ctx, cfg.Store, finding, cfg.Conversation.ID, cfg.Project.ID); linkErr != nil {
			logger.Warning("关联扫描漏洞复测会话失败: %v", linkErr)
		}
		return scanFindingRetestContext(finding, retests), true, nil
	case "record_vulnerability_retest":
		if strings.TrimSpace(args.Result) == "" || strings.TrimSpace(args.Summary) == "" {
			return nil, true, fmt.Errorf("result 和 summary 不能为空")
		}
		for i, ref := range args.ExecutionRefs {
			ref = strings.TrimSpace(ref)
			execution, executionErr := cfg.Store.GetToolExecution(ctx, ref)
			if executionErr != nil {
				return nil, true, fmt.Errorf("executionRef %q 不存在", ref)
			}
			if execution.ConversationID != cfg.Conversation.ID {
				return nil, true, fmt.Errorf("executionRef %q 不属于当前会话", ref)
			}
			if execution.Status != pentest.ToolExecutionStatusCompleted {
				return nil, true, fmt.Errorf("executionRef %q 不是当前会话已完成的执行", ref)
			}
			args.ExecutionRefs[i] = execution.ID
		}
		if err := findingevidence.Validate(finding.URL, "", args.Evidence, args.HTTPVerified); err != nil {
			return nil, true, err
		}
		stored, err := recordScanFindingRetest(ctx, db, finding, cfg.Conversation.ID, args.Result, args.Summary, args.Evidence, args.ExecutionRefs)
		if err != nil {
			return nil, true, err
		}
		if linkErr := completeScanRetestSession(ctx, cfg.Store, finding, cfg.Conversation.ID, cfg.Project.ID, stored.ID); linkErr != nil {
			logger.Warning("关联扫描漏洞复测会话失败: %v", linkErr)
		}
		return scanFindingRetestView(stored), true, nil
	default:
		return nil, false, nil
	}
}
