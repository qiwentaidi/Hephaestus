package database

import (
	"testing"
	"time"
)

type legacyAPIDocTestTask struct {
	APIDocTestTask `gorm:"embedded"`
	MaxEndpoints   int `gorm:"column:max_endpoints;default:120"`
}

func (legacyAPIDocTestTask) TableName() string {
	return "api_doc_test_task"
}

func TestDropAPIDocMaxEndpointsColumn(t *testing.T) {
	db := openMigrationTestDB(t)
	if err := db.AutoMigrate(&legacyAPIDocTestTask{}); err != nil {
		t.Fatalf("migrate legacy api_doc_test_task: %v", err)
	}
	if !db.Migrator().HasColumn(&APIDocTestTask{}, "max_endpoints") {
		t.Fatal("test setup did not create max_endpoints")
	}

	now := time.Now()
	task := legacyAPIDocTestTask{
		APIDocTestTask: APIDocTestTask{
			ID:        "legacy-task",
			TaskName:  "legacy",
			Status:    "completed",
			SourceURL: "https://example.com/openapi.json",
			CreatedAt: now,
			UpdatedAt: now,
		},
		MaxEndpoints: 120,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("seed legacy task: %v", err)
	}

	if err := dropAPIDocMaxEndpointsColumn(db); err != nil {
		t.Fatalf("drop max_endpoints column: %v", err)
	}
	if db.Migrator().HasColumn(&APIDocTestTask{}, "max_endpoints") {
		t.Fatal("max_endpoints column still exists")
	}

	var stored APIDocTestTask
	if err := db.Where("id = ?", task.ID).First(&stored).Error; err != nil {
		t.Fatalf("task data was lost while dropping the column: %v", err)
	}
	if stored.TaskName != task.TaskName || stored.SourceURL != task.SourceURL {
		t.Fatalf("task data changed while dropping the column: %+v", stored)
	}

	if err := dropAPIDocMaxEndpointsColumn(db); err != nil {
		t.Fatalf("dropping an absent column must be a no-op: %v", err)
	}
}
