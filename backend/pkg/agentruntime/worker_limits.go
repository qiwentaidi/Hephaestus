package agentruntime

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"hephaestus-backend/pkg/database"
)

// MaxAgentWorkerConcurrency bounds the per-node quota a UI can request. The
// worker loops start a gated pool up to this size, so an increased quota needs
// no process restart. Larger values coming from an existing config.yaml are
// still tolerated by WorkerPoolCeiling.
const MaxAgentWorkerConcurrency = 64

const workerLimitPollInterval = 2 * time.Second

// AgentWorkerLimits are the DB-persisted worker quotas for one scan agent.
type AgentWorkerLimits struct {
	AIConcurrency   int
	ScanConcurrency int
}

// LoadAgentWorkerLimits reads the quotas stored on the node row. The returned
// bool is false when no row exists yet. Callers must treat a zero field as
// unset and fall back to the process configuration.
func LoadAgentWorkerLimits(db *gorm.DB, agentID string) (AgentWorkerLimits, bool, error) {
	var node database.ScanAgentNode
	err := db.Select("ai_concurrency", "scan_concurrency").
		Where("agent_id = ?", agentID).First(&node).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentWorkerLimits{}, false, nil
	}
	if err != nil {
		return AgentWorkerLimits{}, false, err
	}
	return AgentWorkerLimits{AIConcurrency: node.AIConcurrency, ScanConcurrency: node.ScanConcurrency}, true, nil
}

// ResolveAgentWorkerLimits applies the DB-first rule: a positive persisted
// value wins; a missing row or zero field falls back to the supplied config
// value. It never writes the fallback back to the row.
func ResolveAgentWorkerLimits(db *gorm.DB, agentID string, fallbackAI, fallbackScan int) AgentWorkerLimits {
	limits, ok, err := LoadAgentWorkerLimits(db, agentID)
	if err != nil || !ok {
		return AgentWorkerLimits{AIConcurrency: fallbackAI, ScanConcurrency: fallbackScan}
	}
	if limits.AIConcurrency <= 0 {
		limits.AIConcurrency = fallbackAI
	}
	if limits.ScanConcurrency <= 0 {
		limits.ScanConcurrency = fallbackScan
	}
	return limits
}

// WatchAgentWorkerLimits polls the DB-authoritative quotas until ctx ends and
// reports changes to apply. A gated worker loop can then start claiming with
// the new limit without restarting the node.
func WatchAgentWorkerLimits(ctx context.Context, db *gorm.DB, agentID string, interval time.Duration, apply func(AgentWorkerLimits)) {
	if apply == nil {
		return
	}
	if interval <= 0 {
		interval = workerLimitPollInterval
	}
	var last AgentWorkerLimits
	haveLast := false
	refresh := func() {
		limits, ok, err := LoadAgentWorkerLimits(db, agentID)
		if err != nil || !ok || limits.AIConcurrency <= 0 || limits.ScanConcurrency <= 0 {
			return
		}
		if haveLast && limits == last {
			return
		}
		last, haveLast = limits, true
		apply(limits)
	}
	refresh()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}

// WorkerPoolCeiling returns the number of gated worker goroutines to start for
// an initial quota. A config-defined quota above the UI bound is preserved.
func WorkerPoolCeiling(initial int) int {
	if initial > MaxAgentWorkerConcurrency {
		return initial
	}
	return MaxAgentWorkerConcurrency
}

// WorkerSlotActive reports whether a 1-based worker slot may claim work under
// the current quota. A quota change only toggles admission; it never cancels a
// task that is already running.
func WorkerSlotActive(workerID, limit int) bool {
	return workerID >= 1 && workerID <= limit
}
