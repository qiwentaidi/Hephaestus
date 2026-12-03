package taskstate

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

func TestStageTrackerSeedsDeduplicatesAndCaps(t *testing.T) {
	checkpoint := Checkpoint{Meta: map[string]interface{}{
		"stageEvents": []map[string]interface{}{
			{"stage": "scan", "label": "开始", "time": time.Now().Add(-time.Minute).Format(time.RFC3339Nano)},
		},
	}}
	tracker := NewStageTracker(checkpoint, 2)
	if events := tracker.Events(); len(events) != 1 || events[0].Label != "开始" {
		t.Fatalf("seed events lost: %+v", events)
	}

	tracker.Record("scan", "已处理 10/20")
	tracker.Record("complete", "扫描结束")
	events := tracker.Events()
	if len(events) != 2 || events[0].Label != "已处理 10/20" || events[1].Stage != "complete" {
		t.Fatalf("unexpected timeline: %+v", events)
	}

	tracker.Record("extra", "第三条")
	events = tracker.Events()
	if len(events) != 2 || events[0].Stage != "complete" || events[1].Stage != "extra" {
		t.Fatalf("timeline cap not applied: %+v", events)
	}

	meta := tracker.Meta(map[string]interface{}{"processed": 10})
	if meta["processed"] != 10 {
		t.Fatalf("extra meta lost: %+v", meta)
	}
	if _, ok := meta["stageEvents"].([]StageEvent); !ok {
		t.Fatalf("stageEvents missing from meta: %+v", meta)
	}
}

func TestAppendStageEventsMergesWithoutTouchingProgress(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "stage.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.VulnScanTask{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()

	standalone := database.VulnScanTask{ID: "standalone", Version: 1, ScanType: "subdomain", Status: "running", Progress: 40}
	if err := db.Create(&standalone).Error; err != nil {
		t.Fatal(err)
	}
	if err := AppendStageEvents(db, standalone.ID, standalone.Version, "subdomain", false, []StageEvent{{Time: now, Stage: "subdomain:scanning", Label: "已完成 1/2"}}); err != nil {
		t.Fatal(err)
	}
	var got database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", standalone.ID, standalone.Version).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Progress != 40 {
		t.Fatalf("progress changed: %d", got.Progress)
	}
	checkpoint := ParseCheckpoint(got.CheckpointJSON)
	if labels := eventLabels(t, checkpoint.Meta["stageEvents"]); len(labels) != 1 || labels[0] != "已完成 1/2" {
		t.Fatalf("unexpected standalone events: %v", labels)
	}

	combination := database.VulnScanTask{ID: "combination", Version: 1, ScanType: "combination", ParentCombinationID: "combo", StepModule: "subdomain", Status: "running", Progress: 33}
	if err := db.Create(&combination).Error; err != nil {
		t.Fatal(err)
	}
	if err := AppendStageEvents(db, combination.ID, combination.Version, "subdomain", true, []StageEvent{{Time: now, Stage: "subdomain:scanning", Label: "已完成 2/2"}}); err != nil {
		t.Fatal(err)
	}
	got = database.VulnScanTask{}
	if err := db.Where("id = ? AND version = ?", combination.ID, combination.Version).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Progress != 33 {
		t.Fatalf("combination progress changed: %d", got.Progress)
	}
	module := ScanCheckpoint(got, "subdomain", true)
	if labels := eventLabels(t, module.Meta["stageEvents"]); len(labels) != 1 || labels[0] != "已完成 2/2" {
		t.Fatalf("unexpected combination events: %v", labels)
	}
}

func eventLabels(t *testing.T, events interface{}) []string {
	t.Helper()
	data, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	var parsed []StageEvent
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	labels := make([]string, 0, len(parsed))
	for _, event := range parsed {
		labels = append(labels, event.Label)
	}
	return labels
}
