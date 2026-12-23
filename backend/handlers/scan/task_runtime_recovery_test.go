package scan

import (
	"sort"
	"testing"
	"time"

	"hephaestus-backend/internal/testfixture"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/taskstate"
)

func TestRecoverInterruptedLocalTasksRequeuesQueuedPendingWork(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	if err := db.AutoMigrate(&database.ScanSchedule{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-2 * taskstate.HeartbeatTimeout)
	create := func(id, status string, heartbeat *time.Time, pauseRequested, scheduled bool) {
		t.Helper()
		task := database.VulnScanTask{
			ID: id, Version: 1, TaskName: id,
			ScanMode: "local", ScanType: "webscan", Status: status,
			Targets: `["https://example.test"]`, Config: "{}",
			PauseRequested: pauseRequested, HeartbeatAt: heartbeat,
		}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		if scheduled {
			if err := db.Create(&database.ScanSchedule{
				ID: "schedule-" + id, TaskID: id, Enabled: true, Spec: `{"kind":"interval","seconds":3600}`,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	create("queued-immediate", taskstate.StatusPending, nil, false, false)
	create("queued-scheduled", taskstate.StatusPending, &now, false, true)
	create("scheduled-future", taskstate.StatusPending, nil, false, true)
	create("paused-queue-entry", taskstate.StatusPending, &now, true, false)
	create("running-stale", taskstate.StatusRunning, &old, false, false)
	create("running-fresh", taskstate.StatusRunning, &now, false, false)

	var enqueued []string
	enqueue := func(id string) error {
		enqueued = append(enqueued, id)
		return nil
	}
	recoverInterruptedLocalTasksWithDB(db, now, enqueue)
	sort.Strings(enqueued)

	wantEnqueued := []string{"queued-immediate", "queued-scheduled", "running-fresh", "running-stale"}
	if len(enqueued) != len(wantEnqueued) {
		t.Fatalf("enqueued = %v, want %v", enqueued, wantEnqueued)
	}
	for i := range wantEnqueued {
		if enqueued[i] != wantEnqueued[i] {
			t.Fatalf("enqueued = %v, want %v", enqueued, wantEnqueued)
		}
	}

	wantStatus := map[string]string{
		"queued-immediate":   taskstate.StatusRunning,
		"queued-scheduled":   taskstate.StatusRunning,
		"scheduled-future":   taskstate.StatusPending,
		"paused-queue-entry": taskstate.StatusPending,
		"running-stale":      taskstate.StatusRunning,
		"running-fresh":      taskstate.StatusRunning,
	}
	for id, want := range wantStatus {
		var got database.VulnScanTask
		if err := db.Where("id = ? AND version = ?", id, 1).First(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got.Status != want {
			t.Fatalf("task %s status = %q, want %q", id, got.Status, want)
		}
	}
}

func TestRecoverInterruptedLocalTasksMigratesDesktopLegacyQueueTasks(t *testing.T) {
	config.SetRuntimeMode(config.RuntimeModeDesktop)
	t.Cleanup(func() { config.SetRuntimeMode(config.RuntimeModeServer) })
	db := testfixture.SQLiteDB(t)
	if err := db.AutoMigrate(&database.ScanSchedule{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	legacy := database.VulnScanTask{
		ID: "desktop-legacy", Version: 1, ScanMode: "local", ScanType: "webscan",
		Status: taskstate.StatusRunning, Targets: `["https://legacy.example.test"]`, Config: "{}",
		HeartbeatAt: &now,
	}
	workerTask := database.VulnScanTask{
		ID: "desktop-worker", Version: 1, ScanMode: "local", ScanType: "webscan",
		Status: taskstate.StatusPending, Targets: `["https://worker.example.test"]`, Config: "{}",
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&workerTask).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.VulnScanTaskItem{
		TaskID: workerTask.ID, Version: 1, ScanType: "webscan",
		Target: "https://worker.example.test", Status: "pending",
	}).Error; err != nil {
		t.Fatal(err)
	}

	var enqueued []string
	recoverInterruptedLocalTasksWithDB(db, now, func(id string) error {
		enqueued = append(enqueued, id)
		return nil
	})
	if len(enqueued) != 1 || enqueued[0] != legacy.ID {
		t.Fatalf("migrated local tasks = %v, want only legacy task", enqueued)
	}
	var gotLegacy, gotWorker database.VulnScanTask
	if err := db.Where("id = ?", legacy.ID).First(&gotLegacy).Error; err != nil {
		t.Fatal(err)
	}
	if gotLegacy.Status != taskstate.StatusRunning {
		t.Fatalf("legacy task status = %q, want running after worker migration", gotLegacy.Status)
	}
	if err := db.Where("id = ?", workerTask.ID).First(&gotWorker).Error; err != nil {
		t.Fatal(err)
	}
	if gotWorker.Status != taskstate.StatusPending {
		t.Fatalf("worker task queued status changed to %q", gotWorker.Status)
	}
}
