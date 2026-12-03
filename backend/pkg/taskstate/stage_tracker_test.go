package taskstate

import (
	"testing"
	"time"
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
