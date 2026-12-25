package agentruntime

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/taskstate"
)

func TestResetAgentBatchTaskItemQueuesWholeTargetList(t *testing.T) {
	db, local, _ := postgresScanWorkerFixture(t)
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	// ClaimNextAgentTask consults scan_schedule; the shared worker fixture does
	// not migrate it yet.
	if err := db.AutoMigrate(&database.ScanSchedule{}); err != nil {
		t.Fatal(err)
	}

	targets := []string{
		"http://a.example.test:80",
		"http://b.example.test:80",
		"http://c.example.test:80",
	}
	raw, err := json.Marshal(targets)
	if err != nil {
		t.Fatal(err)
	}
	task := database.VulnScanTask{
		ID: "batch-item-fixture", Version: 1, ScanMode: "local", ScanType: "combination",
		Status: "pending", Targets: string(raw), TotalCount: 1, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	// A stale per-target item from the previous module must be replaced.
	if err := db.Create(&database.VulnScanTaskItem{
		TaskID: task.ID, Version: 1, ScanType: "subdomain", Target: "old.example.test", Status: "completed",
	}).Error; err != nil {
		t.Fatal(err)
	}
	// The parent dispatch narrows the module scan type and targets before
	// queueing the item; mirror that here.
	task.ScanType = "webscan"
	if err := db.Model(&database.VulnScanTask{}).Where("id = ? AND version = ?", task.ID, task.Version).
		Update("scan_type", "webscan").Error; err != nil {
		t.Fatal(err)
	}
	if err := ResetAgentBatchTaskItem(db, &task); err != nil {
		t.Fatal(err)
	}

	var items []database.VulnScanTaskItem
	if err := db.Where("task_id = ? AND version = ?", task.ID, task.Version).Find(&items).Error; err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one batch item for the module, got %d", len(items))
	}
	item := items[0]
	if item.Status != "pending" {
		t.Fatalf("batch item status = %s, want pending", item.Status)
	}
	if item.ScanType != "webscan" {
		t.Fatalf("batch item scan type = %s, want webscan", item.ScanType)
	}
	if item.Target != targets[0] {
		t.Fatalf("batch item display target = %q, want %q", item.Target, targets[0])
	}
	var stored []string
	if err := json.Unmarshal([]byte(item.Targets), &stored); err != nil {
		t.Fatalf("batch item targets not decodable: %v", err)
	}
	if !reflect.DeepEqual(stored, targets) {
		t.Fatalf("batch item targets = %v, want %v", stored, targets)
	}

	var parent database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if parent.TotalCount != len(targets) {
		t.Fatalf("parent total_count = %d, want %d targets", parent.TotalCount, len(targets))
	}

	payload, err := claimNextAgentTaskWithDB(db, local, []string{"webscan"}, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("worker did not claim the batch item")
	}
	if !reflect.DeepEqual(payload.Targets, targets) {
		t.Fatalf("claim payload targets = %v, want %v", payload.Targets, targets)
	}
	if payload.ItemID != item.ID {
		t.Fatalf("claim payload item = %d, want %d", payload.ItemID, item.ID)
	}
}

func TestClaimNextAgentTaskKeepsSingleTargetItems(t *testing.T) {
	db, local, _ := postgresScanWorkerFixture(t)
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	if err := db.AutoMigrate(&database.ScanSchedule{}); err != nil {
		t.Fatal(err)
	}

	targets := []string{"http://a.example.test:80", "http://b.example.test:80"}
	raw, err := json.Marshal(targets)
	if err != nil {
		t.Fatal(err)
	}
	task := database.VulnScanTask{
		ID: "per-target-fixture", Version: 1, ScanMode: "local", ScanType: "webscan",
		Status: "pending", Targets: string(raw), TotalCount: len(targets), Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureAgentTaskItems(db, &task); err != nil {
		t.Fatal(err)
	}

	payload, err := claimNextAgentTaskWithDB(db, local, []string{"webscan"}, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("worker did not claim a per-target item")
	}
	if !reflect.DeepEqual(payload.Targets, targets[:1]) {
		t.Fatalf("per-target claim = %v, want %v", payload.Targets, targets[:1])
	}
}

func TestAggregateFailedBatchItemFailsCombinationModule(t *testing.T) {
	db, _, _ := postgresScanWorkerFixture(t)
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})

	task := database.VulnScanTask{
		ID: "batch-failed-fixture", Version: 1, ScanMode: "local", ScanType: "combination",
		Status: "running", ParentCombinationID: "combo-fixture", StepIndex: 3, StepModule: "webscan",
		Targets: `["http://a.example.test:80","http://b.example.test:80"]`, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	item := database.VulnScanTaskItem{
		TaskID: task.ID, Version: task.Version, ScanType: "webscan",
		Target: "http://a.example.test:80", Targets: `["http://a.example.test:80","http://b.example.test:80"]`,
		Status: "failed", ErrorMsg: "engine init failed",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}

	if err := AggregateAgentTaskProgress(db, task.ID, task.Version); err != nil {
		t.Fatal(err)
	}

	var saved database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "failed" {
		t.Fatalf("all-failed module status = %s, want failed", saved.Status)
	}
	checkpoint := taskstate.ScanCheckpoint(saved, "webscan", true)
	if checkpoint.Stage != "webscan:failed" {
		t.Fatalf("module checkpoint stage = %q, want webscan:failed", checkpoint.Stage)
	}
}

func TestAggregatePortScanProgressWeightsBatchTargetsPostgres(t *testing.T) {
	db, _, _ := postgresScanWorkerFixture(t)
	db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})

	task := database.VulnScanTask{
		ID: "portscan-weight-fixture", Version: 1, ScanMode: "local", ScanType: "portscan",
		Status: "running", Targets: `["a","b","c","d","e"]`, TotalCount: 5, Config: "{}",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	items := []database.VulnScanTaskItem{
		{TaskID: task.ID, Version: 1, ScanType: "portscan", Target: "a", Targets: `["a","b","c"]`, Status: "completed"},
		{TaskID: task.ID, Version: 1, ScanType: "portscan", Target: "d", Targets: `["d","e"]`, Status: "pending"},
	}
	if err := db.Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	if err := AggregateAgentTaskProgress(db, task.ID, task.Version); err != nil {
		t.Fatal(err)
	}
	var saved database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Progress != 60 || saved.TotalCount != 5 || saved.Status != "running" {
		t.Fatalf("progress=%d total_count=%d status=%s, want 60/5/running", saved.Progress, saved.TotalCount, saved.Status)
	}
}
