package scantask

import (
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/database"
)

func TestNormalizeMode(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "auto", false},
		{" LOCAL ", "local", false},
		{"agent", "agent", false},
		{"auto", "auto", false},
		{"remote", "", true},
	}
	for _, tt := range tests {
		got, err := NormalizeMode(tt.in)
		if (err != nil) != tt.wantErr {
			t.Fatalf("NormalizeMode(%q) error=%v wantErr=%v", tt.in, err, tt.wantErr)
		}
		if !tt.wantErr && got != tt.want {
			t.Fatalf("NormalizeMode(%q)=%q want %q", tt.in, got, tt.want)
		}
	}
}

func TestUsePersistentWorkers(t *testing.T) {
	sqliteDB := openSQLite(t, ":memory:")
	if !UsePersistentWorkers(sqliteDB, "agent") {
		t.Fatal("agent mode always uses persistent workers")
	}
	if !UsePersistentWorkers(sqliteDB, "local") || !UsePersistentWorkers(sqliteDB, "auto") {
		t.Fatal("sqlite scans must use the embedded Agent worker queue")
	}
}

func TestScanRunningCountIgnoresExpiredSQLiteLease(t *testing.T) {
	db := openSQLite(t, t.TempDir()+"/running-count.db")
	if err := db.AutoMigrate(&database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}

	expired := time.Now().Add(-time.Minute)
	live := time.Now().Add(time.Minute)
	items := []database.VulnScanTaskItem{
		{TaskID: "running-count", Version: 1, ScanType: "webscan", Target: "expired", Status: "running", WorkerAgentID: "node-1", LeaseExpiresAt: &expired},
		{TaskID: "running-count", Version: 1, ScanType: "webscan", Target: "live", Status: "running", WorkerAgentID: "node-1", LeaseExpiresAt: &live},
	}
	if err := db.Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	if got := ScanRunningCount(db, "node-1"); got != 1 {
		t.Fatalf("ScanRunningCount=%d, want 1: an expired SQLite lease must not count as running", got)
	}
}

func TestDesktopSQLiteCreateSeedsWorkerItems(t *testing.T) {
	config.SetRuntimeMode(config.RuntimeModeDesktop)
	t.Cleanup(func() { config.SetRuntimeMode(config.RuntimeModeServer) })
	db := openSQLite(t, t.TempDir()+"/desktop-worker.db")
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}
	targets := []string{"https://a.example.test", "https://b.example.test"}
	id, err := CreateAndEnqueueWithDB(db, "webscan", "desktop-worker", "local", "", targets, map[string]interface{}{}, ScheduleConfig{}, false)
	if err != nil {
		t.Fatal(err)
	}
	var task database.VulnScanTask
	if err := db.Where("id = ?", id).First(&task).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != "pending" || task.ScanMode != "local" {
		t.Fatalf("desktop task = status %s mode %s, want pending local", task.Status, task.ScanMode)
	}
	var items []database.VulnScanTaskItem
	if err := db.Where("task_id = ? AND version = ?", id, task.Version).Find(&items).Error; err != nil {
		t.Fatal(err)
	}
	if len(items) != len(targets) {
		t.Fatalf("desktop worker items = %d, want %d", len(items), len(targets))
	}
	for _, item := range items {
		if item.Status != "pending" || item.ScanType != "webscan" {
			t.Fatalf("unexpected desktop worker item: %+v", item)
		}
	}
}

func TestCancelMissingTaskIsNotCancelable(t *testing.T) {
	db := openSQLite(t, t.TempDir()+"/cancel.db")
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}, &database.CombinationTask{}); err != nil {
		t.Fatal(err)
	}
	err := CancelTaskWithDB(db, "missing")
	if !errors.Is(err, ErrNotCancelable) {
		t.Fatalf("expected ErrNotCancelable, got %v", err)
	}
}

func openSQLite(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
