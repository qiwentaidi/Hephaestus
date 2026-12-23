package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/pkg/database"
)

func openScanRetestTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "scan-retest.db")+"?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open scan retest db: %v", err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnerabilityInfo{}, &database.VulnScanJSVulnerability{}, &database.ScanFindingRetest{}); err != nil {
		t.Fatalf("migrate scan retest db: %v", err)
	}
	return db
}

func seedWebScanFinding(t *testing.T, db *gorm.DB) database.VulnerabilityInfo {
	t.Helper()
	ctx := context.Background()
	task := database.VulnScanTask{ID: "task-web", Version: 2, TaskName: "Web 扫描任务", ScanType: "webscan"}
	if err := db.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}
	row := database.VulnerabilityInfo{
		ID: "eb4007bf-6975-4e74-80f8-462e221ac2e0", TaskID: task.ID, Version: task.Version,
		VulnName: "PHP2Shell Active Crash Detection", Severity: "critical",
		VulnURL: "https://target.example/index.php", Protocol: "http", TemplateID: "php2shell",
		Request: "POST /index.php HTTP/1.1", Response: "HTTP/1.1 200 OK", Description: "desc",
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatalf("seed web finding: %v", err)
	}
	return row
}

func seedJSScanFinding(t *testing.T, db *gorm.DB) database.VulnScanJSVulnerability {
	t.Helper()
	ctx := context.Background()
	task := database.VulnScanTask{ID: "task-js", Version: 1, TaskName: "JS 扫描任务", ScanType: "jsscan"}
	if err := db.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("seed js task: %v", err)
	}
	row := database.VulnScanJSVulnerability{
		ID: "js-finding-1", TaskID: task.ID, Version: task.Version, Title: "硬编码密钥",
		Level: "high", Type: "sensitive", URL: "https://target.example/app.js",
		Request: "GET /app.js", Response: "const key='x'", Description: "js desc",
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatalf("seed js finding: %v", err)
	}
	return row
}

func withScanRetestDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	previous := openScanFindingDB
	openScanFindingDB = func() (*gorm.DB, error) { return db, nil }
	t.Cleanup(func() { openScanFindingDB = previous })
}

func TestLoadScanFindingByIDResolvesWebAndJS(t *testing.T) {
	ctx := context.Background()
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	js := seedJSScanFinding(t, db)

	resolved, err := loadScanFindingByID(ctx, db, "#"+web.ID)
	if err != nil {
		t.Fatalf("resolve web: %v", err)
	}
	if resolved.Source != scanFindingSourceWeb || resolved.TaskID != web.TaskID || resolved.Version != web.Version {
		t.Fatalf("unexpected web finding: %+v", resolved)
	}
	if resolved.TaskName != "Web 扫描任务" || resolved.Request == "" || resolved.NativeID != web.ID {
		t.Fatalf("lost web evidence: %+v", resolved)
	}

	resolved, err = loadScanFindingByID(ctx, db, js.ID)
	if err != nil {
		t.Fatalf("resolve js: %v", err)
	}
	if resolved.Source != scanFindingSourceJS || resolved.Title != js.Title || resolved.TaskName != "JS 扫描任务" {
		t.Fatalf("unexpected js finding: %+v", resolved)
	}

	if _, err = loadScanFindingByID(ctx, db, "missing-id"); err == nil {
		t.Fatal("missing id must not resolve")
	}
}

func TestRecordScanFindingRetestWritesHistory(t *testing.T) {
	ctx := context.Background()
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	finding, err := loadScanFindingByID(ctx, db, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recordScanFindingRetest(ctx, db, finding, "conv-1", "not-a-result", "summary", "", nil); err == nil {
		t.Fatal("invalid result must be rejected")
	}
	stored, err := recordScanFindingRetest(ctx, db, finding, "conv-1", scanRetestResultStillVulnerable, "仍然可复现", "fresh response", []string{"exec-1"})
	if err != nil {
		t.Fatalf("record retest: %v", err)
	}
	rows, err := listScanFindingRetests(ctx, db, finding)
	if err != nil {
		t.Fatalf("list retests: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != stored.ID || rows[0].NativeID != web.ID {
		t.Fatalf("unexpected retests: %+v", rows)
	}
	if rows[0].ConversationID != "conv-1" || rows[0].Result != scanRetestResultStillVulnerable {
		t.Fatalf("unexpected retest: %+v", rows[0])
	}
	view := scanFindingRetestView(rows[0])
	if refs, _ := view["executionRefs"].([]string); len(refs) != 1 || refs[0] != "exec-1" {
		t.Fatalf("execution refs lost: %+v", view)
	}
}

func TestScanFindingRetestToolReadsScanEvidence(t *testing.T) {
	ctx := context.Background()
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	withScanRetestDB(t, db)
	store := openAIPentestHandlerTestStore(t)
	cfg := pentest.AgentLoopConfig{Store: store}

	value, handled, err := runPentestFindingRetestTool(ctx, cfg, pentest.AgentToolCall{Function: pentest.AgentFunctionCall{
		Name:      "retest_vulnerability",
		Arguments: map[string]any{"findingId": "#" + web.ID},
	}})
	if err != nil {
		t.Fatalf("retest scan finding: %v", err)
	}
	if !handled {
		t.Fatal("scan finding retest was not handled")
	}
	view, ok := value.(gin.H)
	if !ok {
		t.Fatalf("unexpected retest view type: %T", value)
	}
	if view["kind"] != "scan" || view["source"] != "web" || view["taskId"] != web.TaskID {
		t.Fatalf("unexpected scan retest view: %+v", view)
	}
	if view["request"] != web.Request || view["response"] != web.Response {
		t.Fatalf("original evidence lost: %+v", view)
	}
	if view["findingId"] != "#"+web.ID {
		t.Fatalf("finding reference lost: %+v", view)
	}
}

func TestScanFindingRetestToolWritesScanResult(t *testing.T) {
	ctx := context.Background()
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	withScanRetestDB(t, db)
	store := openAIPentestHandlerTestStore(t)
	execution, err := store.SaveToolExecution(ctx, pentest.ToolExecution{
		ConversationID: "conv-scan", ToolName: "Bash", Status: pentest.ToolExecutionStatusCompleted,
	})
	if err != nil {
		t.Fatalf("save execution: %v", err)
	}
	cfg := pentest.AgentLoopConfig{Store: store, Conversation: pentest.Conversation{ID: "conv-scan"}}

	value, handled, err := runPentestFindingRetestTool(ctx, cfg, pentest.AgentToolCall{Function: pentest.AgentFunctionCall{
		Name: "record_vulnerability_retest",
		Arguments: map[string]any{
			"findingId":     "#" + web.ID,
			"result":        "fixed",
			"summary":       "原请求已返回 404",
			"evidence":      "```http\nGET / HTTP/1.1\nHost: example.test\n\n```\n```http\nHTTP/1.1 404 Not Found\n\n```",
			"executionRefs": []string{execution.ID},
		},
	}})
	if err != nil {
		t.Fatalf("record scan retest: %v", err)
	}
	if !handled {
		t.Fatal("scan finding retest was not handled")
	}
	view, ok := value.(gin.H)
	if !ok || view["result"] != "fixed" || view["conversationId"] != "conv-scan" {
		t.Fatalf("unexpected record view: %+v", value)
	}
	finding, err := loadScanFindingByID(ctx, db, web.ID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := listScanFindingRetests(ctx, db, finding)
	if err != nil || len(rows) != 1 {
		t.Fatalf("retest not stored: %v %+v", err, rows)
	}
	if rows[0].Summary != "原请求已返回 404" || !strings.Contains(rows[0].ExecutionRefs, execution.ID) {
		t.Fatalf("unexpected stored retest: %+v", rows[0])
	}
}

func TestPrepareScanFindingRetestHandlerCreatesIndependentWorkspace(t *testing.T) {
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	withScanRetestDB(t, db)
	store := openAIPentestHandlerTestStore(t)
	previousStore := openScanRetestStore
	openScanRetestStore = func(context.Context) (*pentest.SQLStore, error) { return store, nil }
	t.Cleanup(func() { openScanRetestStore = previousStore })

	c, recorder := scanRetestGinContext(http.MethodPost, fmt.Sprintf(`{"source":"web","taskId":"task-web","version":2,"nativeId":"%s","language":"zh"}`, web.ID))
	PrepareScanFindingRetestHandler(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("prepare status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Project struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"project"`
			Content string `json:"content"`
			Target  string `json:"target"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode prepare response: %v", err)
	}
	if !response.Success || response.Data.Project.ID != scanRetestProjectID("task-web") {
		t.Fatalf("unexpected prepare response: %+v", response)
	}
	if response.Data.Project.Name != "复核 · Web 扫描任务" || !strings.Contains(response.Data.Content, "#"+web.ID) {
		t.Fatalf("unexpected retest prompt or workspace: %+v", response.Data)
	}

	c, recorder = scanRetestGinContext(http.MethodPost, fmt.Sprintf(`{"source":"js","nativeId":"%s"}`, web.ID))
	PrepareScanFindingRetestHandler(c)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("mismatched source must be rejected, got %d", recorder.Code)
	}
}

func scanRetestGinContext(method, body string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, "/api/v1/ai/scan-findings/retest", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, recorder
}

func TestEnsureScanRetestProjectReusesTaskWorkspace(t *testing.T) {
	ctx := context.Background()
	store := openAIPentestHandlerTestStore(t)
	finding := scanFindingRecord{Source: scanFindingSourceWeb, TaskID: "task-1", Version: 1, NativeID: "f-1", TaskName: "Web 任务"}
	first, err := ensureScanRetestProject(ctx, store, finding)
	if err != nil {
		t.Fatalf("ensure project: %v", err)
	}
	second, err := ensureScanRetestProject(ctx, store, finding)
	if err != nil {
		t.Fatalf("ensure project again: %v", err)
	}
	if first.ID != second.ID || first.ID != scanRetestProjectID("task-1") {
		t.Fatalf("retest project must be stable per task: %s %s", first.ID, second.ID)
	}
	if first.Name != "复核 · Web 任务" {
		t.Fatalf("unexpected project name: %s", first.Name)
	}
}

func TestScanRetestProjectIDIsStable(t *testing.T) {
	first := scanRetestProjectID("task-1")
	second := scanRetestProjectID("task-1")
	if first != second || first == scanRetestProjectID("task-2") {
		t.Fatalf("project id must be stable per task: %s %s", first, second)
	}
}

func TestNormalizeScanFindingIDAcceptsReferenceForms(t *testing.T) {
	for raw, want := range map[string]string{
		"#finding-1":                "finding-1",
		" #finding-1 ":              "finding-1",
		"web:task-1@v2#finding-1":   "finding-1",
		"finding-1":                 "finding-1",
		"js:task-2@v1#js-finding-9": "js-finding-9",
	} {
		if got := normalizeScanFindingID(raw); got != want {
			t.Fatalf("normalize %q = %q, want %q", raw, got, want)
		}
	}
}

func TestScanFindingRetestPromptUsesHashReference(t *testing.T) {
	finding := scanFindingRecord{Source: "web", TaskID: "task-1", Version: 3, NativeID: "finding-1", Title: "t", TaskName: "task"}
	prompt := buildScanFindingRetestPrompt(finding, "zh")
	if !strings.Contains(prompt, "#finding-1") || !strings.Contains(prompt, "retest_vulnerability") || !strings.Contains(prompt, "record_vulnerability_retest") {
		t.Fatalf("prompt missing retest contract: %s", prompt)
	}
}
