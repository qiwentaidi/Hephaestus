package taskstate

import (
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// StageEvent is one timeline entry persisted in checkpoint meta under
// "stageEvents". The task list renders these while hovering the progress bar.
type StageEvent struct {
	Time  time.Time `json:"time"`
	Stage string    `json:"stage"`
	Label string    `json:"label"`
}

// StageTracker keeps a bounded, de-duplicated stage timeline for a scan module.
// Re-recording the same stage updates its timestamp and label in place, so
// progress updates do not flood the timeline. It is safe for concurrent use.
type StageTracker struct {
	mu      sync.Mutex
	events  []StageEvent
	lastIdx map[string]int
	limit   int
}

// NewStageTracker restores previously persisted events so a resumed scan keeps
// its earlier timeline. A non-positive limit uses the default of 30 events.
func NewStageTracker(checkpoint Checkpoint, limit int) *StageTracker {
	if limit <= 0 {
		limit = 30
	}
	tracker := &StageTracker{lastIdx: make(map[string]int), limit: limit}
	if checkpoint.Meta == nil {
		return tracker
	}
	rawEvents, ok := checkpoint.Meta["stageEvents"]
	if !ok {
		return tracker
	}
	data, err := json.Marshal(rawEvents)
	if err != nil {
		return tracker
	}
	var events []StageEvent
	if err = json.Unmarshal(data, &events); err != nil {
		return tracker
	}
	for _, event := range events {
		if event.Stage == "" || event.Label == "" {
			continue
		}
		if event.Time.IsZero() {
			event.Time = time.Now()
		}
		tracker.events = append(tracker.events, event)
		tracker.lastIdx[event.Stage] = len(tracker.events) - 1
	}
	tracker.trim()
	return tracker
}

func (t *StageTracker) Record(stage, label string) {
	stage = strings.TrimSpace(stage)
	label = strings.TrimSpace(label)
	if stage == "" || label == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	if idx, ok := t.lastIdx[stage]; ok {
		t.events[idx].Time = now
		t.events[idx].Label = label
		return
	}
	t.events = append(t.events, StageEvent{Time: now, Stage: stage, Label: label})
	t.lastIdx[stage] = len(t.events) - 1
	t.trimLocked()
}

func (t *StageTracker) Events() []StageEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]StageEvent, len(t.events))
	copy(out, t.events)
	return out
}

// Meta merges module-specific fields with the current timeline.
func (t *StageTracker) Meta(fields map[string]interface{}) map[string]interface{} {
	meta := make(map[string]interface{}, len(fields)+1)
	for key, value := range fields {
		meta[key] = value
	}
	meta["stageEvents"] = t.Events()
	return meta
}

func (t *StageTracker) trim() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trimLocked()
}

func (t *StageTracker) trimLocked() {
	if t.limit <= 0 || len(t.events) <= t.limit {
		return
	}
	t.events = t.events[len(t.events)-t.limit:]
	t.lastIdx = make(map[string]int, len(t.events))
	for i, event := range t.events {
		t.lastIdx[event.Stage] = i
	}
}
