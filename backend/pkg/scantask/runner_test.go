package scantask

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/scanexec"
	"hephaestus-backend/pkg/taskstate"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFinalizePausedLocalTaskMarksRequestedPause(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}); err != nil {
		t.Fatalf("migrate vuln scan task: %v", err)
	}

	task := database.VulnScanTask{
		ID:             "task-1",
		Version:        1,
		TaskName:       "pause test",
		ScanMode:       "local",
		ScanType:       "webscan",
		Status:         taskstate.StatusRunning,
		PauseRequested: true,
		Progress:       89,
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}

	if err := FinalizePausedLocalTask(db, &task); err != nil {
		t.Fatalf("finalize paused task: %v", err)
	}

	var got database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&got).Error; err != nil {
		t.Fatalf("load task: %v", err)
	}
	if got.Status != taskstate.StatusPaused {
		t.Fatalf("expected status %q, got %q", taskstate.StatusPaused, got.Status)
	}
	if got.PauseRequested {
		t.Fatalf("expected pause_requested to be cleared")
	}
	if got.Progress != 89 {
		t.Fatalf("expected progress to be preserved, got %d", got.Progress)
	}
}

func TestLocalQueuedTaskStaysPendingUntilClaimedAndRunsOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}); err != nil {
		t.Fatalf("migrate vuln scan task: %v", err)
	}

	task := database.VulnScanTask{
		ID: "pending-local-scan", Version: 1, TaskName: "pending scan",
		ScanMode: "local", ScanType: "webscan", Status: taskstate.StatusPending,
		Targets: `["https://example.com"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}

	originalHandler := scanexec.Handlers["webscan"]
	var calls atomic.Int32
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	scanexec.Handlers["webscan"] = func(ctx context.Context, _ string, _ []string, _ map[string]interface{}) error {
		calls.Add(1)
		entered <- struct{}{}
		<-release
		return ctx.Err()
	}
	t.Cleanup(func() { scanexec.Handlers["webscan"] = originalHandler })

	exited := make(chan error, 1)
	go func() { exited <- RunLocalTaskWithDB(db, task.ID) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("pending queued task did not start")
	}
	var running database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&running).Error; err != nil {
		t.Fatal(err)
	}
	if running.Status != taskstate.StatusRunning {
		t.Fatalf("task status while handler runs = %q, want running", running.Status)
	}

	// A duplicate queue entry (for example after clicking Start again) must
	// not turn into a second concurrent handler for the same task.
	duplicate := make(chan error, 1)
	go func() { duplicate <- RunLocalTaskWithDB(db, task.ID) }()
	select {
	case err := <-duplicate:
		if err != nil {
			t.Fatalf("duplicate queue entry returned error: %v", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("duplicate queue entry started a second handler")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}

	unblock()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("local scan returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("local scan did not finish")
	}
	var completed database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&completed).Error; err != nil {
		t.Fatal(err)
	}
	if completed.Status != taskstate.StatusCompleted {
		t.Fatalf("task status after handler exit = %q, want completed", completed.Status)
	}
}

func TestResetForResumeRequeuesWorkerItems(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatalf("migrate vuln scan task: %v", err)
	}
	task := database.VulnScanTask{
		ID: "resume-local", Version: 1, TaskName: "resume local",
		ScanMode: "local", ScanType: "webscan", Status: taskstate.StatusPaused,
		Targets: `["https://example.com"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	item := database.VulnScanTaskItem{
		TaskID: task.ID, Version: task.Version, ScanType: "webscan", Target: "https://example.com",
		Status: "paused", WorkerAgentID: "local-worker",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	if err := ResetForResume(db, &task); err != nil {
		t.Fatalf("reset paused local task: %v", err)
	}
	var resumed database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&resumed).Error; err != nil {
		t.Fatal(err)
	}
	if resumed.Status != taskstate.StatusRunning || resumed.PauseRequested {
		t.Fatalf("resumed worker task should be running: %+v", resumed)
	}
	var resumedItem database.VulnScanTaskItem
	if err := db.First(&resumedItem, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if resumedItem.Status != "pending" || resumedItem.WorkerAgentID != "" || resumedItem.LeaseExpiresAt != nil {
		t.Fatalf("resumed worker item was not requeued: %+v", resumedItem)
	}

	if err := db.Model(&database.VulnScanTaskItem{}).Where("id = ?", item.ID).
		Update("status", taskstate.StatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	if err := ResetForResume(db, &task); err == nil {
		t.Fatal("reset ignored a running worker item")
	}
}
