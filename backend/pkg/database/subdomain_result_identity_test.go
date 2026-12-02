package database

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newSubdomainResultTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "identity.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&SubdomainScanResult{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestDedupeSubdomainResultsMergesSourcesAndCreatesIdentityIndex(t *testing.T) {
	db := newSubdomainResultTestDB(t)
	earlier := time.Date(2026, 11, 25, 5, 12, 43, 0, time.UTC)
	later := earlier.Add(3 * time.Second)

	rows := []SubdomainScanResult{
		{ID: "resolved", TaskID: "task-1", Domain: "example.test", Subdomain: "api.example.test",
			IPs: `["203.0.113.10"]`, Source: "Chaos", Sources: `["Chaos"]`, CreatedAt: earlier},
		{ID: "unresolved-later", TaskID: "task-1", Domain: "example.test", Subdomain: "api.example.test",
			IPs: `null`, Source: "THC", Sources: `["THC","AI"]`, ResolutionError: "NXDOMAIN", CreatedAt: later},
		{ID: "other-host", TaskID: "task-1", Domain: "example.test", Subdomain: "www.example.test",
			IPs: `["203.0.113.11"]`, Source: "Chaos", Sources: `["Chaos"]`, CreatedAt: earlier},
		{ID: "other-task", TaskID: "task-2", Domain: "example.test", Subdomain: "api.example.test",
			IPs: `["203.0.113.12"]`, Source: "Chaos", Sources: `["Chaos"]`, CreatedAt: earlier},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	applied, err := dedupeSubdomainResults(context.Background(), db)
	if err != nil || !applied {
		t.Fatalf("dedupe step failed: applied=%v err=%v", applied, err)
	}
	if applied, err := ensureSubdomainResultIdentityIndex(context.Background(), db); err != nil || !applied {
		t.Fatalf("identity index step failed: applied=%v err=%v", applied, err)
	}

	var remaining []SubdomainScanResult
	if err := db.Order("id").Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 3 {
		t.Fatalf("expected 3 rows after merge, got %#v", remaining)
	}

	var merged SubdomainScanResult
	if err := db.Where("id = ?", "resolved").Take(&merged).Error; err != nil {
		t.Fatal(err)
	}
	if merged.IPs != `["203.0.113.10"]` || merged.ResolutionError != "" {
		t.Fatalf("merged row must keep the resolved answer: %#v", merged)
	}
	if merged.Source != "Chaos" {
		t.Fatalf("merged source = %q, want Chaos", merged.Source)
	}
	var sources []string
	if err := json.Unmarshal([]byte(merged.Sources), &sources); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sources, []string{"Chaos", "THC", "AI"}) {
		t.Fatalf("merged sources = %#v", sources)
	}

	if !db.Migrator().HasIndex(&SubdomainScanResult{}, subdomainResultIdentityIndex) {
		t.Fatal("identity index was not created")
	}
	// Running again must be a no-op instead of failing on the existing index.
	if applied, err := dedupeSubdomainResults(context.Background(), db); err != nil || !applied {
		t.Fatalf("second dedupe run failed: applied=%v err=%v", applied, err)
	}
	if applied, err := ensureSubdomainResultIdentityIndex(context.Background(), db); err != nil || !applied {
		t.Fatalf("second index run failed: applied=%v err=%v", applied, err)
	}
}

func TestDedupeSubdomainResultsEnforcesIdentity(t *testing.T) {
	db := newSubdomainResultTestDB(t)
	if _, err := ensureSubdomainResultIdentityIndex(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	first := SubdomainScanResult{ID: "first", TaskID: "task", Domain: "example.test", Subdomain: "api.example.test", IPs: `["203.0.113.10"]`}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	duplicate := SubdomainScanResult{ID: "second", TaskID: "task", Domain: "example.test", Subdomain: "api.example.test", IPs: `["203.0.113.11"]`}
	if err := db.Create(&duplicate).Error; err == nil {
		t.Fatal("unique identity index accepted a duplicate row")
	}
}

func TestDedupeSubdomainResultsHandlesManyGroups(t *testing.T) {
	db := newSubdomainResultTestDB(t)
	groups := duplicateGroupBatchSize + 30
	for i := 0; i < groups; i++ {
		for copyIndex := 0; copyIndex < 3; copyIndex++ {
			row := SubdomainScanResult{
				ID:        fmt.Sprintf("row-%03d-%d", i, copyIndex),
				TaskID:    "task",
				Domain:    "example.test",
				Subdomain: fmt.Sprintf("host-%03d.example.test", i),
				IPs:       fmt.Sprintf(`["203.0.113.%d"]`, i%255),
				Source:    "Chaos",
				Sources:   `["Chaos"]`,
			}
			if copyIndex > 0 {
				row.IPs = `null`
				row.Sources = `["THC"]`
			}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	applied, err := dedupeSubdomainResults(context.Background(), db)
	if err != nil || !applied {
		t.Fatalf("dedupe failed: applied=%v err=%v", applied, err)
	}
	var total int64
	if err := db.Model(&SubdomainScanResult{}).Count(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != int64(groups) {
		t.Fatalf("remaining rows = %d, want %d", total, groups)
	}
}

func TestAutoMigrateAppliesSubdomainIdentityIndex(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "startup.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasIndex(&SubdomainScanResult{}, subdomainResultIdentityIndex) {
		t.Fatal("startup migration did not create the subdomain identity index")
	}
	// A second startup must not re-run the one-time step.
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
}
