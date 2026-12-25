package toolbox

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

const (
	apiDocTestDefaultPageSize = 20
	apiDocTestMaxPageSize     = 50
	apiDocTestDefaultBodySize = 8000
	apiDocTestMaxBodySize     = 16000
)

// APIDocTestTaskInput is shared by the AI and MCP tool handlers.
type APIDocTestTaskInput struct {
	SourceURL      string            `json:"sourceUrl"`
	BaseURL        string            `json:"baseUrl"`
	DocumentType   string            `json:"documentType"`
	Headers        map[string]string `json:"headers"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
}

type APIDocTestTaskQuery struct {
	Search   string `json:"search"`
	Status   string `json:"status"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

type APIDocTestResultQuery struct {
	TaskID     string `json:"taskId"`
	Search     string `json:"search"`
	Method     string `json:"method"`
	StatusCode int    `json:"statusCode"`
	Page       int    `json:"page"`
	PageSize   int    `json:"pageSize"`
}

type APIDocTestResultDetailQuery struct {
	TaskID   string `json:"taskId"`
	ResultID string `json:"resultId"`
	Field    string `json:"field"`
	Offset   int    `json:"offset"`
	Length   int    `json:"length"`
}

func normalizeAPIDocTestTaskInput(input APIDocTestTaskInput) (APIDocTestTaskInput, error) {
	input.SourceURL = strings.TrimSpace(input.SourceURL)
	if input.SourceURL == "" {
		return APIDocTestTaskInput{}, fmt.Errorf("sourceUrl 不能为空")
	}
	input.BaseURL = strings.TrimSpace(input.BaseURL)
	input.DocumentType = strings.ToLower(strings.TrimSpace(input.DocumentType))
	if input.DocumentType == "" {
		input.DocumentType = "auto"
	}
	switch input.DocumentType {
	case "auto", "openapi", "swagger", "wsdl", "graphql", "text":
	default:
		return APIDocTestTaskInput{}, fmt.Errorf("documentType 必须是 auto、openapi、swagger、wsdl、graphql 或 text")
	}
	if input.TimeoutSeconds < 0 {
		return APIDocTestTaskInput{}, fmt.Errorf("timeoutSeconds 不能为负数")
	}
	input.Headers = sanitizeAPIDocHeaders(input.Headers)
	return input, nil
}

func createAPIDocTestTaskWithDB(db *gorm.DB, input APIDocTestTaskInput, now time.Time) (database.APIDocTestTask, error) {
	input, err := normalizeAPIDocTestTaskInput(input)
	if err != nil {
		return database.APIDocTestTask{}, err
	}
	task := database.APIDocTestTask{
		ID:           "api_doc_test_" + database.GenerateNanoid(),
		TaskName:     defaultAPIDocTaskName(input.SourceURL, now),
		Status:       "pending",
		Progress:     0,
		SourceURL:    input.SourceURL,
		BaseURL:      input.BaseURL,
		DocumentType: input.DocumentType,
		Headers:      input.Headers,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&task).Error; err != nil {
		return database.APIDocTestTask{}, fmt.Errorf("创建接口文档测试任务失败: %w", err)
	}
	return task, nil
}

// StartAPIDocTestTask creates an API documentation test task and executes it
// in the background. The returned ID is the same task shown in the UI.
func StartAPIDocTestTask(input APIDocTestTaskInput) (map[string]any, error) {
	normalized, err := normalizeAPIDocTestTaskInput(input)
	if err != nil {
		return nil, err
	}
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	task, err := createAPIDocTestTaskWithDB(db, normalized, time.Now())
	if err != nil {
		return nil, err
	}
	go executeAPIDocTestTask(context.Background(), task.ID, input.TimeoutSeconds)
	return apiDocTestTaskView(task), nil
}

func apiDocTestTaskView(task database.APIDocTestTask) map[string]any {
	return map[string]any{
		"taskId":        task.ID,
		"taskName":      task.TaskName,
		"status":        task.Status,
		"progress":      task.Progress,
		"sourceUrl":     task.SourceURL,
		"baseUrl":       task.BaseURL,
		"documentType":  task.DocumentType,
		"endpointCount": task.EndpointCount,
		"testedCount":   task.TestedCount,
		"errorMsg":      task.ErrorMsg,
		"createdAt":     task.CreatedAt.Format(time.RFC3339),
		"updatedAt":     task.UpdatedAt.Format(time.RFC3339),
		"startedAt":     apiDocTestTime(task.StartedAt),
		"completedAt":   apiDocTestTime(task.CompletedAt),
	}
}

func apiDocTestTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.Format(time.RFC3339)
}

func apiDocTestResultView(result database.APIDocTestResult) map[string]any {
	tags := result.TestTags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"resultId":          result.ID,
		"taskId":            result.TaskID,
		"url":               result.URL,
		"method":            result.Method,
		"summary":           result.Summary,
		"statusCode":        result.StatusCode,
		"statusText":        result.StatusText,
		"responseLength":    result.ResponseLength,
		"durationMs":        result.DurationMS,
		"testTags":          tags,
		"errorMsg":          result.ErrorMsg,
		"responseTruncated": result.ResponseTruncated,
		"createdAt":         result.CreatedAt.Format(time.RFC3339),
	}
}

func normalizeAPIDocTestPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = apiDocTestDefaultPageSize
	}
	if pageSize > apiDocTestMaxPageSize {
		pageSize = apiDocTestMaxPageSize
	}
	return page, pageSize
}

// ListAPIDocTestTasks returns the task list shown in the toolbox, with search
// and status filtering.
func ListAPIDocTestTasks(query APIDocTestTaskQuery) (map[string]any, error) {
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return listAPIDocTestTasksWithDB(db, query)
}

func listAPIDocTestTasksWithDB(db *gorm.DB, query APIDocTestTaskQuery) (map[string]any, error) {
	page, pageSize := normalizeAPIDocTestPage(query.Page, query.PageSize)
	tasks := db.Model(&database.APIDocTestTask{})
	if search := strings.TrimSpace(query.Search); search != "" {
		pattern := "%" + search + "%"
		tasks = tasks.Where("LOWER(task_name) LIKE LOWER(?) OR LOWER(source_url) LIKE LOWER(?)", pattern, pattern)
	}
	if status := strings.TrimSpace(query.Status); status != "" {
		tasks = tasks.Where("LOWER(status) = LOWER(?)", status)
	}
	var total int64
	if err := tasks.Count(&total).Error; err != nil {
		return nil, fmt.Errorf("统计接口文档测试任务失败: %w", err)
	}
	var rows []database.APIDocTestTask
	if err := tasks.Order("created_at DESC").Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询接口文档测试任务失败: %w", err)
	}
	views := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		views = append(views, apiDocTestTaskView(row))
	}
	return map[string]any{
		"tasks":    views,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
		"hasMore":  int64(page*pageSize) < total,
	}, nil
}

func findAPIDocTestTask(db *gorm.DB, taskID string) (database.APIDocTestTask, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return database.APIDocTestTask{}, fmt.Errorf("taskId 不能为空")
	}
	var task database.APIDocTestTask
	if err := db.Where("id = ?", taskID).First(&task).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return database.APIDocTestTask{}, fmt.Errorf("接口文档测试任务不存在: %s", taskID)
		}
		return database.APIDocTestTask{}, fmt.Errorf("查询接口文档测试任务失败: %w", err)
	}
	return task, nil
}

// GetAPIDocTestTask returns the task status together with its result count.
func GetAPIDocTestTask(taskID string) (map[string]any, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("taskId 不能为空")
	}
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return getAPIDocTestTaskWithDB(db, taskID)
}

func getAPIDocTestTaskWithDB(db *gorm.DB, taskID string) (map[string]any, error) {
	task, err := findAPIDocTestTask(db, taskID)
	if err != nil {
		return nil, err
	}
	var resultCount int64
	if err := db.Model(&database.APIDocTestResult{}).Where("task_id = ?", task.ID).Count(&resultCount).Error; err != nil {
		return nil, fmt.Errorf("统计接口文档测试结果失败: %w", err)
	}
	view := apiDocTestTaskView(task)
	view["resultCount"] = resultCount
	return view, nil
}

// ListAPIDocTestResults pages through result summaries without returning
// full response bodies, keeping model context bounded.
func ListAPIDocTestResults(query APIDocTestResultQuery) (map[string]any, error) {
	if strings.TrimSpace(query.TaskID) == "" {
		return nil, fmt.Errorf("taskId 不能为空")
	}
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return listAPIDocTestResultsWithDB(db, query)
}

func listAPIDocTestResultsWithDB(db *gorm.DB, query APIDocTestResultQuery) (map[string]any, error) {
	task, err := findAPIDocTestTask(db, query.TaskID)
	if err != nil {
		return nil, err
	}
	page, pageSize := normalizeAPIDocTestPage(query.Page, query.PageSize)
	results := db.Model(&database.APIDocTestResult{}).Where("task_id = ?", task.ID)
	if search := strings.TrimSpace(query.Search); search != "" {
		pattern := "%" + search + "%"
		results = results.Where("LOWER(url) LIKE LOWER(?) OR LOWER(summary) LIKE LOWER(?)", pattern, pattern)
	}
	if method := strings.ToUpper(strings.TrimSpace(query.Method)); method != "" {
		results = results.Where("UPPER(method) = ?", method)
	}
	if query.StatusCode > 0 {
		results = results.Where("status_code = ?", query.StatusCode)
	}
	var total int64
	if err := results.Count(&total).Error; err != nil {
		return nil, fmt.Errorf("统计接口文档测试结果失败: %w", err)
	}
	var rows []database.APIDocTestResult
	if err := results.Order("created_at ASC").Order("id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询接口文档测试结果失败: %w", err)
	}
	views := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		views = append(views, apiDocTestResultView(row))
	}
	return map[string]any{
		"taskId":        task.ID,
		"taskStatus":    task.Status,
		"taskProgress":  task.Progress,
		"taskError":     task.ErrorMsg,
		"endpointCount": task.EndpointCount,
		"testedCount":   task.TestedCount,
		"results":       views,
		"total":         total,
		"page":          page,
		"pageSize":      pageSize,
		"hasMore":       int64(page*pageSize) < total,
	}, nil
}

// GetAPIDocTestResult reads one test result and a bounded slice of its request
// or response body. Omit field to read response; offset advances by Unicode
// characters using the returned bodyNextOffset.
func GetAPIDocTestResult(query APIDocTestResultDetailQuery) (map[string]any, error) {
	normalized, err := normalizeAPIDocTestResultDetailQuery(query)
	if err != nil {
		return nil, err
	}
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return getAPIDocTestResultWithDB(db, normalized)
}

func normalizeAPIDocTestResultDetailQuery(query APIDocTestResultDetailQuery) (APIDocTestResultDetailQuery, error) {
	if strings.TrimSpace(query.TaskID) == "" {
		return APIDocTestResultDetailQuery{}, fmt.Errorf("taskId 不能为空")
	}
	if strings.TrimSpace(query.ResultID) == "" {
		return APIDocTestResultDetailQuery{}, fmt.Errorf("resultId 不能为空")
	}
	field := strings.ToLower(strings.TrimSpace(query.Field))
	if field == "" {
		field = "response"
	}
	if field != "request" && field != "response" {
		return APIDocTestResultDetailQuery{}, fmt.Errorf("field 必须是 request 或 response")
	}
	if query.Offset < 0 {
		return APIDocTestResultDetailQuery{}, fmt.Errorf("offset 不能为负数")
	}
	length := query.Length
	if length <= 0 {
		length = apiDocTestDefaultBodySize
	}
	if length > apiDocTestMaxBodySize {
		length = apiDocTestMaxBodySize
	}
	query.TaskID = strings.TrimSpace(query.TaskID)
	query.ResultID = strings.TrimSpace(query.ResultID)
	query.Field = field
	query.Length = length
	return query, nil
}

func getAPIDocTestResultWithDB(db *gorm.DB, query APIDocTestResultDetailQuery) (map[string]any, error) {
	query, err := normalizeAPIDocTestResultDetailQuery(query)
	if err != nil {
		return nil, err
	}

	var result database.APIDocTestResult
	if err := db.Where("id = ? AND task_id = ?", query.ResultID, query.TaskID).First(&result).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("接口文档测试结果不存在: %s", query.ResultID)
		}
		return nil, fmt.Errorf("查询接口文档测试结果失败: %w", err)
	}
	body := result.ResponseBody
	if query.Field == "request" {
		body = result.RequestBody
	}
	runes := []rune(body)
	total := len(runes)
	offset := query.Offset
	if offset > total {
		offset = total
	}
	end := offset + query.Length
	if end > total {
		end = total
	}
	view := apiDocTestResultView(result)
	view["requestHeaders"] = result.RequestHeaders
	view["responseHeaders"] = result.ResponseHeaders
	view["requestBodyLength"] = utf8.RuneCountInString(result.RequestBody)
	view["responseBodyLength"] = utf8.RuneCountInString(result.ResponseBody)
	view["bodyField"] = query.Field
	view["bodyOffset"] = offset
	view["body"] = string(runes[offset:end])
	view["bodyHasMore"] = end < total
	if end < total {
		view["bodyNextOffset"] = end
	} else {
		view["bodyNextOffset"] = nil
	}
	return view, nil
}

// RetestAPIDocTestTask resets an existing task and runs it again with its
// saved document URL, base URL, headers and document type.
func RetestAPIDocTestTask(taskID string) (map[string]any, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("taskId 不能为空")
	}
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	task, err := findAPIDocTestTask(db, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status == "pending" || task.Status == "running" {
		return nil, fmt.Errorf("接口文档测试任务正在运行，请稍后再试")
	}
	now := time.Now()
	if err := db.Model(&database.APIDocTestTask{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status":         "pending",
		"progress":       0,
		"endpoint_count": 0,
		"tested_count":   0,
		"error_msg":      "",
		"started_at":     nil,
		"completed_at":   nil,
		"updated_at":     now,
	}).Error; err != nil {
		return nil, fmt.Errorf("重置接口文档测试任务失败: %w", err)
	}
	refreshed, err := findAPIDocTestTask(db, task.ID)
	if err != nil {
		return nil, err
	}
	go executeAPIDocTestTask(context.Background(), task.ID, 15)
	return apiDocTestTaskView(refreshed), nil
}
