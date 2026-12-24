package agentruntime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"hephaestus-backend/pkg/database"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDesktopSQLitePortScanStageRejectsExpiredLease(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "portscan-stage.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}

	task := database.VulnScanTask{
		ID: "portscan-stage", Version: 1, ScanMode: "local", ScanType: "portscan",
		Status: "running", Targets: `["127.0.0.1"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Minute)
	item := database.VulnScanTaskItem{
		TaskID: task.ID, Version: task.Version, ScanType: "portscan", Target: "127.0.0.1",
		Status: "running", WorkerAgentID: "local", WorkerGeneration: 1,
		LeaseExpiresAt: &expired,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	payload := &TaskPayload{
		ID: task.ID, Version: task.Version, ItemID: item.ID,
		AgentID: "local", Generation: 1,
	}

	if err := saveWorkerPortScanStage(context.Background(), db, payload, "portscan:alive", "存活探测"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expired SQLite lease wrote a stage: %v", err)
	}
	var afterReject database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&afterReject).Error; err != nil {
		t.Fatal(err)
	}
	if afterReject.CheckpointJSON != "" {
		t.Fatalf("expired lease changed checkpoint: %s", afterReject.CheckpointJSON)
	}

	live := time.Now().Add(time.Minute)
	if err := db.Model(&database.VulnScanTaskItem{}).Where("id = ?", item.ID).
		Update("lease_expires_at", &live).Error; err != nil {
		t.Fatal(err)
	}
	if err := saveWorkerPortScanStage(context.Background(), db, payload, "portscan:alive", "存活探测"); err != nil {
		t.Fatalf("live SQLite lease was rejected: %v", err)
	}
}
