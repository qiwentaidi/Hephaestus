package agentruntime

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

func openPortScanShardTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "portscan-shards.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanTaskItem{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func portScanShardTestTargets(count int) []string {
	targets := make([]string, count)
	for i := range targets {
		targets[i] = fmt.Sprintf("host-%d.example.test", i)
	}
	return targets
}

func TestEnsureAgentTaskItemsBatchesPortScanTargets(t *testing.T) {
	db := openPortScanShardTestDB(t)
	targets := portScanShardTestTargets(500)
	rawTargets, _ := json.Marshal(targets)
	config := map[string]interface{}{
		"portRange":         "1-320",
		"portDiscoveryMode": "syn",
		"synRate":           3000,
		"timeout":           10,
	}
	rawConfig, _ := json.Marshal(config)
	task := database.VulnScanTask{
		ID: "portscan-shard", Version: 1, ScanMode: "local", ScanType: "portscan",
		Status: "pending", Targets: string(rawTargets), TotalCount: len(targets), Config: string(rawConfig),
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := EnsureAgentTaskItems(db, &task); err != nil {
		t.Fatal(err)
	}

	var items []database.VulnScanTaskItem
	if err := db.Where("task_id = ? AND version = ?", task.ID, task.Version).Order("id").Find(&items).Error; err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("batch items = %d, want 3 (188 + 188 + 124 targets)", len(items))
	}
	var flattened []string
	for index, item := range items {
		var chunk []string
		if err := json.Unmarshal([]byte(item.Targets), &chunk); err != nil {
			t.Fatalf("item %d targets not decodable: %v", index, err)
		}
		if len(chunk) == 0 || item.Target != chunk[0] {
			t.Fatalf("item %d display target = %q, chunk = %v", index, item.Target, chunk)
		}
		if item.ScanType != "portscan" || item.Status != "pending" {
			t.Fatalf("item %d has scan_type=%q status=%q", index, item.ScanType, item.Status)
		}
		if !reflect.DeepEqual(claimTargets(item.Target, item.Targets), chunk) {
			t.Fatalf("item %d claim targets = %v, want %v", index, claimTargets(item.Target, item.Targets), chunk)
		}
		flattened = append(flattened, chunk...)
	}
	if !reflect.DeepEqual(flattened, targets) {
		t.Fatal("batched items did not cover every target in order exactly once")
	}
	var saved database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.TotalCount != len(targets) {
		t.Fatalf("total_count = %d, want %d targets", saved.TotalCount, len(targets))
	}

	// Re-ensuring must not add a second copy of the shards.
	if err := EnsureAgentTaskItems(db, &saved); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&database.VulnScanTaskItem{}).Where("task_id = ? AND version = ?", task.ID, task.Version).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("re-ensure created %d items, want 3", count)
	}
}

func TestPortScanBatchSizeChangesWithConfiguredRate(t *testing.T) {
	db := openPortScanShardTestDB(t)
	targets := portScanShardTestTargets(500)
	rawTargets, _ := json.Marshal(targets)
	create := func(id string, rate int) int {
		t.Helper()
		rawConfig, _ := json.Marshal(map[string]interface{}{
			"portRange": "1-320", "portDiscoveryMode": "syn", "synRate": rate, "timeout": 10,
		})
		task := database.VulnScanTask{
			ID: id, Version: 1, ScanMode: "local", ScanType: "portscan",
			Status: "pending", Targets: string(rawTargets), TotalCount: len(targets), Config: string(rawConfig),
		}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		if err := EnsureAgentTaskItems(db, &task); err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Model(&database.VulnScanTaskItem{}).Where("task_id = ? AND version = ?", id, 1).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		return int(count)
	}
	highRateItems := create("portscan-high-rate", 3000)
	lowRateItems := create("portscan-low-rate", 1000)
	if lowRateItems <= highRateItems {
		t.Fatalf("low-rate items = %d, high-rate items = %d; a higher rate must produce fewer, larger shards", lowRateItems, highRateItems)
	}
}

func TestAggregatePortScanProgressWeightsBatchItemsByTargets(t *testing.T) {
	db := openPortScanShardTestDB(t)
	task := database.VulnScanTask{
		ID: "portscan-progress", Version: 1, ScanMode: "local", ScanType: "portscan",
		Status: "running", Targets: `["a","b","c","d","e"]`, TotalCount: 5,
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
	var got database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Progress != 60 || got.TotalCount != 5 || got.Status != "running" {
		t.Fatalf("progress=%d total_count=%d status=%s, want 60/5/running", got.Progress, got.TotalCount, got.Status)
	}
	if err := db.Model(&database.VulnScanTaskItem{}).Where("id = ?", items[1].ID).
		Update("status", "completed").Error; err != nil {
		t.Fatal(err)
	}
	if err := AggregateAgentTaskProgress(db, task.ID, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("id = ? AND version = ?", task.ID, task.Version).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Progress != 100 || got.Status != "completed" {
		t.Fatalf("completed progress=%d status=%s, want 100/completed", got.Progress, got.Status)
	}
}
