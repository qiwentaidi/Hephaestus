package agentasset

import (
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"hephaestus-backend/pkg/database"
)

// legacyScanAssetFile mirrors the pre-fix model: each key column was declared
// unique on its own, which allowed only one screenshot/favicon row per type.
type legacyScanAssetFile struct {
	ID            uint      `gorm:"primaryKey;autoIncrement"`
	AssetType     string    `gorm:"column:asset_type;type:varchar(20);not null;index:idx_scan_asset_file_type_name,priority:1;unique"`
	FileName      string    `gorm:"column:file_name;type:varchar(255);not null;index:idx_scan_asset_file_type_name,priority:2;unique"`
	ContentType   string    `gorm:"column:content_type;type:varchar(100)"`
	Data          []byte    `gorm:"column:data"`
	Size          int64     `gorm:"column:size;default:0"`
	SourceTaskID  string    `gorm:"column:source_task_id;type:varchar(255);index"`
	SourceVersion int       `gorm:"column:source_version;default:1;index"`
	CreatedAt     time.Time `gorm:"column:created_at;default:CURRENT_TIMESTAMP;index"`
	UpdatedAt     time.Time `gorm:"column:updated_at;default:CURRENT_TIMESTAMP"`
}

func (legacyScanAssetFile) TableName() string { return "scan_asset_file" }

func TestAutoMigrateReplacesAssetTypeUniqueWithCompositeKey(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "asset-schema.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&legacyScanAssetFile{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&legacyScanAssetFile{AssetType: "screenshot", FileName: "legacy.webp"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&database.ScanAssetFile{}); err != nil {
		t.Fatal(err)
	}

	first := &database.ScanAssetFile{AssetType: "screenshot", FileName: "first.webp", ContentType: "image/webp", Data: []byte("one"), Size: 3}
	second := &database.ScanAssetFile{AssetType: "screenshot", FileName: "second.webp", ContentType: "image/webp", Data: []byte("two"), Size: 3}
	for _, record := range []*database.ScanAssetFile{first, second} {
		if err := UpsertScanAssetRecord(db, record); err != nil {
			t.Fatalf("upsert %s: %v", record.FileName, err)
		}
	}
	var count int64
	if err := db.Model(&database.ScanAssetFile{}).Where("asset_type = ?", "screenshot").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("screenshot rows = %d, want 3: per-column unique constraints must be gone", count)
	}

	// The same (asset_type, file_name) must still update rather than duplicate.
	first.Data = []byte("updated")
	first.Size = 7
	if err := UpsertScanAssetRecord(db, first); err != nil {
		t.Fatal(err)
	}
	var stored database.ScanAssetFile
	if err := db.Where("asset_type = ? AND file_name = ?", "screenshot", "first.webp").First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if string(stored.Data) != "updated" || stored.Size != 7 {
		t.Fatalf("composite key upsert did not update the existing row: %+v", stored)
	}
	if err := db.Model(&database.ScanAssetFile{}).Where("asset_type = ?", "screenshot").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("screenshot rows after update = %d, want 3", count)
	}
}
