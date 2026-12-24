package agentruntime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/scanexec"
)

func TestDesktopSQLiteWorkerClaimsLocalModeItemsWithCapacity(t *testing.T) {
	config.SetRuntimeMode(config.RuntimeModeDesktop)
	t.Cleanup(func() { config.SetRuntimeMode(config.RuntimeModeServer) })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "worker.db")+"?_busy_timeout=5000&_txlock=immediate"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&database.VulnScanTask{},
		&database.VulnScanTaskItem{},
		&database.ScanAgentNode{},
		&database.ScanSchedule{},
	); err != nil {
		t.Fatal(err)
	}
	node := database.ScanAgentNode{
		AgentID: "local-worker", Enabled: true, ScanWorker: true, LocalWorker: true,
		ScanConcurrency: 1, AIConcurrency: 1, Status: "online",
		LastHeartbeat: time.Now(), SupportedTypes: `["webscan"]`,
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	createTask := func() string {
		t.Helper()
		task := database.VulnScanTask{
			ID: uuid.NewString(), Version: 1, ScanMode: "local", ScanType: "webscan",
			Status: "pending", Targets: `["https://example.test"]`, Config: "{}",
		}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		if err := EnsureAgentTaskItems(db, &task); err != nil {
			t.Fatal(err)
		}
		return task.ID
	}

	firstID := createTask()
	first, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second)
	if err != nil || first == nil || first.ID != firstID || first.ScanType != "webscan" {
		t.Fatalf("desktop sqlite claim = %+v, err = %v; want task %s", first, err, firstID)
	}
	secondID := createTask()
	if second, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second); err != nil || second != nil {
		t.Fatalf("desktop sqlite claimed over capacity = %+v, err = %v; want nil", second, err)
	}
	oldHandler := scanexec.Handlers["webscan"]
	scanexec.Handlers["webscan"] = func(context.Context, string, []string, map[string]interface{}) error {
		return nil
	}
	t.Cleanup(func() { scanexec.Handlers["webscan"] = oldHandler })
	if err := executeAgentTaskWithDB(context.Background(), db, first); err != nil {
		t.Fatalf("desktop sqlite worker item failed: %v", err)
	}
	var firstItem database.VulnScanTaskItem
	if err := db.Where("task_id = ? AND status = ?", firstID, "completed").First(&firstItem).Error; err != nil {
		t.Fatalf("desktop sqlite worker did not complete item: %v", err)
	}
	next, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second)
	if err != nil || next == nil || next.ID != secondID {
		t.Fatalf("desktop sqlite next claim = %+v, err = %v; want %s", next, err, secondID)
	}
}

func TestDesktopSQLiteWorkerSharesSlotsAcrossTasks(t *testing.T) {
	config.SetRuntimeMode(config.RuntimeModeDesktop)
	t.Cleanup(func() { config.SetRuntimeMode(config.RuntimeModeServer) })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "worker-fair.db")+"?_busy_timeout=5000&_txlock=immediate"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&database.VulnScanTask{},
		&database.VulnScanTaskItem{},
		&database.ScanAgentNode{},
		&database.ScanSchedule{},
	); err != nil {
		t.Fatal(err)
	}
	node := database.ScanAgentNode{
		AgentID: "local-worker", Enabled: true, ScanWorker: true, LocalWorker: true,
		ScanConcurrency: 4, AIConcurrency: 1, Status: "online",
		LastHeartbeat: time.Now(), SupportedTypes: `["webscan"]`,
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	base := time.Now().Add(-time.Hour)
	first := pendingMultiTargetScanFixture(t, db, "webscan", 10, base)
	second := pendingMultiTargetScanFixture(t, db, "webscan", 10, base.Add(time.Minute))
	for i, taskID := range []string{first, second, first, second} {
		claim, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second)
		if err != nil || claim == nil || claim.ID != taskID {
			t.Fatalf("claim %d = %+v, err = %v; want task %s", i+1, claim, err, taskID)
		}
	}
	if fifth, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second); err != nil || fifth != nil {
		t.Fatalf("claim above capacity = %+v, err = %v", fifth, err)
	}
}

func TestDesktopSQLiteWorkerPauseCancelsRunningItem(t *testing.T) {
	config.SetRuntimeMode(config.RuntimeModeDesktop)
	t.Cleanup(func() { config.SetRuntimeMode(config.RuntimeModeServer) })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "worker-pause.db")+"?_busy_timeout=5000&_txlock=immediate"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&database.VulnScanTask{},
		&database.VulnScanTaskItem{},
		&database.ScanAgentNode{},
		&database.ScanSchedule{},
	); err != nil {
		t.Fatal(err)
	}
	node := database.ScanAgentNode{
		AgentID: "local-worker", Enabled: true, ScanWorker: true, LocalWorker: true,
		ScanConcurrency: 1, AIConcurrency: 1, Status: "online",
		LastHeartbeat: time.Now(), SupportedTypes: `["webscan"]`,
	}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	task := database.VulnScanTask{
		ID: uuid.NewString(), Version: 1, ScanMode: "local", ScanType: "webscan",
		Status: "pending", Targets: `["https://example.test"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureAgentTaskItems(db, &task); err != nil {
		t.Fatal(err)
	}
	payload, err := claimNextAgentTaskWithDB(db, node, []string{"webscan"}, 30*time.Second)
	if err != nil || payload == nil {
		t.Fatalf("claim = %+v, err = %v", payload, err)
	}

	entered := make(chan struct{})
	canceled := make(chan struct{})
	oldHandler := scanexec.Handlers["webscan"]
	scanexec.Handlers["webscan"] = func(ctx context.Context, _ string, _ []string, _ map[string]interface{}) error {
		close(entered)
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	}
	t.Cleanup(func() { scanexec.Handlers["webscan"] = oldHandler })

	exited := make(chan error, 1)
	go func() { exited <- executeAgentTaskWithDB(context.Background(), db, payload) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("sqlite worker handler did not start")
	}
	if err := db.Model(&database.VulnScanTask{}).Where("id = ? AND version = ?", task.ID, task.Version).
		Updates(map[string]interface{}{"status": "pausing", "pause_requested": true}).Error; err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("sqlite worker did not cancel its running handler after pause")
	}
	select {
	case err := <-exited:
		if err == nil {
			t.Fatal("canceled sqlite worker returned nil")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("sqlite worker did not acknowledge pause")
	}
	var item database.VulnScanTaskItem
	if err := db.Where("task_id = ? AND version = ?", task.ID, task.Version).First(&item).Error; err != nil {
		t.Fatal(err)
	}
	if item.Status != "paused" {
		t.Fatalf("sqlite worker item after pause = %q, want paused", item.Status)
	}
	var parent database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if parent.Status != "paused" {
		t.Fatalf("sqlite worker parent after pause = %q, want paused", parent.Status)
	}
}
