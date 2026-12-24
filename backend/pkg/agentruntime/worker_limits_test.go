package agentruntime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"hephaestus-backend/pkg/database"
)

func TestUpsertAgentNodeKeepsPersistedWorkerQuotas(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "worker-limits.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.ScanAgentNode{}); err != nil {
		t.Fatal(err)
	}

	node, err := upsertAgentNodeInDB(db, "quota-node", []string{"webscan"}, NodeUpsertOption{
		DisplayName: "node", AIConcurrency: 4, ScanConcurrency: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if node.AIConcurrency != 4 || node.ScanConcurrency != 3 {
		t.Fatalf("first registration = AI %d / Scan %d, want config fallback 4 / 3", node.AIConcurrency, node.ScanConcurrency)
	}

	// A later heartbeat carrying the same config must not overwrite a quota
	// changed in the UI (simulated by the direct row update below).
	if _, err := upsertAgentNodeInDB(db, "quota-node", []string{"webscan"}, NodeUpsertOption{AIConcurrency: 8, ScanConcurrency: 7}); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := LoadAgentWorkerLimits(db, "quota-node")
	if err != nil || !ok {
		t.Fatalf("load limits: ok=%v err=%v", ok, err)
	}
	if loaded.AIConcurrency != 4 || loaded.ScanConcurrency != 3 {
		t.Fatalf("heartbeat overwrote DB quota: %+v", loaded)
	}

	if err := db.Model(&database.ScanAgentNode{}).Where("agent_id = ?", "quota-node").
		Updates(map[string]interface{}{"ai_concurrency": 9, "scan_concurrency": 6}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := upsertAgentNodeInDB(db, "quota-node", []string{"webscan"}, NodeUpsertOption{AIConcurrency: 8, ScanConcurrency: 7}); err != nil {
		t.Fatal(err)
	}
	loaded, _, _ = LoadAgentWorkerLimits(db, "quota-node")
	if loaded.AIConcurrency != 9 || loaded.ScanConcurrency != 6 {
		t.Fatalf("heartbeat reset the UI quota: %+v", loaded)
	}

	// A zero field means the node row has no preference, so the config value
	// is used again as the fallback.
	if err := db.Model(&database.ScanAgentNode{}).Where("agent_id = ?", "quota-node").
		Updates(map[string]interface{}{"ai_concurrency": 0, "scan_concurrency": 0}).Error; err != nil {
		t.Fatal(err)
	}
	resolved := ResolveAgentWorkerLimits(db, "quota-node", 5, 2)
	if resolved.AIConcurrency != 5 || resolved.ScanConcurrency != 2 {
		t.Fatalf("fallback quotas = %+v, want 5 / 2", resolved)
	}
}

func TestResolveAgentWorkerLimitsFallsBackForMissingNode(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "missing-node.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.ScanAgentNode{}); err != nil {
		t.Fatal(err)
	}
	limits := ResolveAgentWorkerLimits(db, "missing", 4, 3)
	if limits.AIConcurrency != 4 || limits.ScanConcurrency != 3 {
		t.Fatalf("missing node fallback = %+v, want 4 / 3", limits)
	}
}

func TestWatchAgentWorkerLimitsReportsDatabaseChange(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "watch-limits.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.ScanAgentNode{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.ScanAgentNode{AgentID: "watch-node", Enabled: true, AIConcurrency: 4, ScanConcurrency: 3, Status: "online", LastHeartbeat: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan AgentWorkerLimits, 4)
	go WatchAgentWorkerLimits(ctx, db, "watch-node", 10*time.Millisecond, func(limits AgentWorkerLimits) {
		changes <- limits
	})

	readLimits := func(want AgentWorkerLimits) {
		t.Helper()
		deadline := time.After(time.Second)
		for {
			select {
			case got := <-changes:
				if got == want {
					return
				}
			case <-deadline:
				t.Fatalf("quota change %+v was not reported", want)
			}
		}
	}
	readLimits(AgentWorkerLimits{AIConcurrency: 4, ScanConcurrency: 3})
	if err := db.Model(&database.ScanAgentNode{}).Where("agent_id = ?", "watch-node").
		Updates(map[string]interface{}{"ai_concurrency": 6, "scan_concurrency": 5}).Error; err != nil {
		t.Fatal(err)
	}
	readLimits(AgentWorkerLimits{AIConcurrency: 6, ScanConcurrency: 5})
}

func TestWorkerSlotActiveBoundaries(t *testing.T) {
	if WorkerSlotActive(0, 4) || WorkerSlotActive(5, 4) || !WorkerSlotActive(1, 1) || !WorkerSlotActive(4, 4) {
		t.Fatal("1-based worker slot admission is out of bounds")
	}
}
