package webscan

import (
	"path/filepath"
	"testing"
	"time"

	"hephaestus-backend/pkg/database"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func fingerprintScopeFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "scope.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.FingerprintInfo{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rows := []database.FingerprintInfo{
		{TaskID: "task-1", Version: 1, URL: "http://a.example.test:80", Host: "a.example.test", Scheme: "http", Port: 80, Fingerprints: `["nginx"]`, AssetTags: `{}`, CreatedAt: now},
		{TaskID: "task-1", Version: 1, URL: "http://b.example.test:80", Host: "b.example.test", Scheme: "http", Port: 80, Fingerprints: `["nginx"]`, AssetTags: `{}`, CreatedAt: now},
		// Same host, different scheme: a redirect discovered by the item that
		// owns b.example.test must stay in that item's nuclei plan.
		{TaskID: "task-1", Version: 1, URL: "https://b.example.test:443/", Host: "b.example.test", Scheme: "https", Port: 443, Fingerprints: `["vue"]`, AssetTags: `{}`, CreatedAt: now},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLoadFingerprintScanContextItemScopeDropsOtherTargets(t *testing.T) {
	db := fingerprintScopeFixture(t)

	// A worker item owns only http://b.example.test:80.
	fpm, _ := loadFingerprintScanContext(db, "task-1", 1, []string{"http://b.example.test:80"}, true)

	if _, leaked := fpm["http://a.example.test:80"]; leaked {
		t.Fatalf("item inherited another target's fingerprint row: %v", keysOf(fpm))
	}
	if _, ok := fpm["http://b.example.test:80"]; !ok {
		t.Fatalf("item lost its own fingerprint row: %v", keysOf(fpm))
	}
	if _, ok := fpm["https://b.example.test:443"]; !ok {
		t.Fatalf("item lost the redirect target of its own host: %v", keysOf(fpm))
	}
	if len(fpm) != 2 {
		t.Fatalf("expected only item-scoped rows, got %v", keysOf(fpm))
	}
}

func TestLoadFingerprintScanContextBatchRunKeepsWholeTask(t *testing.T) {
	db := fingerprintScopeFixture(t)

	// A batch run owns every target of the task, so nothing is filtered.
	fpm, _ := loadFingerprintScanContext(db, "task-1", 1, []string{
		"http://a.example.test:80",
		"http://b.example.test:80",
	}, false)

	if len(fpm) != 3 {
		t.Fatalf("batch run lost rows: %v", keysOf(fpm))
	}
	if _, ok := fpm["http://a.example.test:80"]; !ok {
		t.Fatalf("batch run lost a.example.test: %v", keysOf(fpm))
	}
}

func keysOf(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}
