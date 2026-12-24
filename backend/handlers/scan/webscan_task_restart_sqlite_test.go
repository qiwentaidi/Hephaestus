package scan

import (
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/taskstate"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestStartSQLiteTaskRetriesVersionConflict(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "restart-conflict.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}
	task := database.VulnScanTask{
		ID: "restart-sqlite", Version: 1, TaskName: "restart", ScanMode: "local",
		ScanType: "webscan", Status: taskstate.StatusCompleted,
		Targets: `["https://example.test"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	// Simulate losing the MAX(version)+1 race with the error text SQLite
	// returns. Before the fix the handler treated only PostgreSQL's duplicate
	// key error as retryable and failed the restart instead.
	var injected atomic.Bool
	if err := db.Callback().Create().Before("gorm:create").Register("scan:test_sqlite_version_conflict", func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "vul_scan_task" {
			return
		}
		if injected.CompareAndSwap(false, true) {
			tx.AddError(errors.New("UNIQUE constraint failed: vul_scan_task.id, vul_scan_task.version"))
		}
	}); err != nil {
		t.Fatal(err)
	}

	message, err := startScanTaskByIDWithDB(db, task.ID)
	if err != nil {
		t.Fatalf("SQLite restart did not retry a version conflict: %v", err)
	}
	if message != "任务已开始" {
		t.Fatalf("restart message = %q", message)
	}

	var versions []database.VulnScanTask
	if err := db.Where("id = ?", task.ID).Order("version ASC").Find(&versions).Error; err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[1].Version != 2 {
		t.Fatalf("restarted versions = %+v, want versions 1 and 2", versions)
	}
	if !injected.Load() {
		t.Fatal("version-conflict callback was not exercised")
	}
	var items int64
	if err := db.Model(&database.VulnScanTaskItem{}).
		Where("task_id = ? AND version = ?", task.ID, 2).Count(&items).Error; err != nil {
		t.Fatal(err)
	}
	if items != 1 {
		t.Fatalf("restarted task items = %d, want 1", items)
	}
}
