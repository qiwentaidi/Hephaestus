package ai

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

func TestLookupSourceIconsOnlyReturnsLocalMatches(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/icons.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&database.FingerprintInfo{}); err != nil {
		t.Fatal(err)
	}
	rows := []database.FingerprintInfo{
		{Host: "one.example", Favicon: "data/favicon/one.png"},
		{Host: "one.example", Favicon: "https://one.example/favicon.ico"},
		{Host: "two.example", Favicon: "https://two.example/favicon.ico"},
		{Host: "three.example", Favicon: "data:image/png;base64,abcd"},
		{Host: "other.example", Favicon: "other.ico"},
	}
	if err = db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	icons, err := lookupSourceIcons(db, []string{"one.example", "two.example", "three.example", "missing.example"})
	if err != nil || len(icons) != 1 || icons["one.example"] != "one.png" {
		t.Fatalf("icons=%v err=%v", icons, err)
	}
}
