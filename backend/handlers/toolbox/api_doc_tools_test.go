package toolbox

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

func newTestAPIDocToolDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newTestAPIDocDB(t)
	if err := db.AutoMigrate(&database.APIDocTestResult{}); err != nil {
		t.Fatalf("migrate api_doc_test_result: %v", err)
	}
	return db
}

func TestCreateAPIDocTestTaskWithDBValidatesAndNormalizes(t *testing.T) {
	db := newTestAPIDocToolDB(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	task, err := createAPIDocTestTaskWithDB(db, APIDocTestTaskInput{
		SourceURL:    "  https://api.example.com/openapi.json  ",
		BaseURL:      "  https://api.example.com/v1  ",
		DocumentType: "  OpenAPI ",
		Headers:      map[string]string{" Authorization ": " Bearer token "},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if task.ID == "" || task.Status != "pending" || task.Progress != 0 {
		t.Fatalf("unexpected new task: %+v", task)
	}
	if task.SourceURL != "https://api.example.com/openapi.json" || task.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("input was not normalized: %+v", task)
	}
	if task.DocumentType != "openapi" || task.Headers["Authorization"] != "Bearer token" {
		t.Fatalf("document type or headers were not normalized: %+v", task)
	}
	if view := apiDocTestTaskView(task); view["taskId"] != task.ID || view["headers"] != nil {
		t.Fatalf("task view exposed unexpected fields: %#v", view)
	}

	for _, input := range []APIDocTestTaskInput{
		{},
		{SourceURL: "https://api.example.com/openapi.json", DocumentType: "unknown"},
		{SourceURL: "https://api.example.com/openapi.json", TimeoutSeconds: -1},
	} {
		if _, err := createAPIDocTestTaskWithDB(db, input, now); err == nil {
			t.Fatalf("expected validation error for %+v", input)
		}
	}
}

func TestListAPIDocTestTasksWithDBFiltersAndPages(t *testing.T) {
	db := newTestAPIDocToolDB(t)
	tasks := []database.APIDocTestTask{
		{ID: "t1", TaskName: "Orders API", Status: "completed", SourceURL: "https://api.example.com/openapi.json", CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(1, 0)},
		{ID: "t2", TaskName: "Users API", Status: "running", SourceURL: "https://users.example.com/openapi.json", CreatedAt: time.Unix(2, 0), UpdatedAt: time.Unix(2, 0)},
		{ID: "t3", TaskName: "Orders Staging", Status: "failed", SourceURL: "https://staging.example.com/swagger.json", CreatedAt: time.Unix(3, 0), UpdatedAt: time.Unix(3, 0)},
	}
	for i := range tasks {
		if err := db.Create(&tasks[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	result, err := listAPIDocTestTasksWithDB(db, APIDocTestTaskQuery{Search: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	if got := result["total"]; got != int64(2) {
		t.Fatalf("search total = %v, want 2", got)
	}

	result, err = listAPIDocTestTasksWithDB(db, APIDocTestTaskQuery{Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	if got := result["total"]; got != int64(1) {
		t.Fatalf("status total = %v, want 1", got)
	}

	result, err = listAPIDocTestTasksWithDB(db, APIDocTestTaskQuery{Page: 2, PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := result["total"]; got != int64(3) {
		t.Fatalf("paged total = %v, want 3", got)
	}
	if got := result["hasMore"]; got != true {
		t.Fatalf("hasMore = %v, want true", got)
	}
}

func TestAPIDocTestResultListAndDetailSlices(t *testing.T) {
	db := newTestAPIDocToolDB(t)
	task := database.APIDocTestTask{ID: "t1", TaskName: "Orders API", Status: "completed", SourceURL: "https://api.example.com/openapi.json", EndpointCount: 2, TestedCount: 2}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	results := []database.APIDocTestResult{
		{ID: "r1", TaskID: "t1", URL: "https://api.example.com/orders", Method: "GET", Summary: "List orders", StatusCode: 200, ResponseBody: "0123456789", RequestBody: "abc"},
		{ID: "r2", TaskID: "t1", URL: "https://api.example.com/users", Method: "POST", Summary: "Create user", StatusCode: 500, ResponseBody: "error"},
	}
	for i := range results {
		if err := db.Create(&results[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	page, err := listAPIDocTestResultsWithDB(db, APIDocTestResultQuery{TaskID: "t1", Search: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	if got := page["total"]; got != int64(1) {
		t.Fatalf("search total = %v, want 1", got)
	}
	page, err = listAPIDocTestResultsWithDB(db, APIDocTestResultQuery{TaskID: "t1", Method: "post", StatusCode: 500})
	if err != nil {
		t.Fatal(err)
	}
	if got := page["total"]; got != int64(1) {
		t.Fatalf("filtered total = %v, want 1", got)
	}
	rows, ok := page["results"].([]map[string]any)
	if !ok || len(rows) != 1 || rows[0]["resultId"] != "r2" {
		t.Fatalf("unexpected filtered results: %#v", page["results"])
	}
	if _, exists := rows[0]["body"]; exists {
		t.Fatal("list result unexpectedly included a full body")
	}

	detail, err := getAPIDocTestResultWithDB(db, APIDocTestResultDetailQuery{TaskID: "t1", ResultID: "r1", Length: 4, Offset: 3})
	if err != nil {
		t.Fatal(err)
	}
	if detail["body"] != "3456" || detail["bodyNextOffset"] != 7 || detail["bodyHasMore"] != true {
		t.Fatalf("unexpected response slice: %#v", detail)
	}
	detail, err = getAPIDocTestResultWithDB(db, APIDocTestResultDetailQuery{TaskID: "t1", ResultID: "r1", Field: "request", Length: 2, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if detail["body"] != "bc" || detail["bodyField"] != "request" {
		t.Fatalf("unexpected request slice: %#v", detail)
	}
	detail, err = getAPIDocTestResultWithDB(db, APIDocTestResultDetailQuery{TaskID: "t1", ResultID: "r1", Offset: 8, Length: 100})
	if err != nil {
		t.Fatal(err)
	}
	if detail["body"] != "89" || detail["bodyHasMore"] != false || detail["bodyNextOffset"] != nil {
		t.Fatalf("unexpected final slice: %#v", detail)
	}
}
