package scan

import (
	"bytes"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"hephaestus-backend/pkg/database"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Updating a JS scan finding used to reuse the SELECT chain for the UPDATE.
// GORM keeps the lookup's FROM clause on the statement, so the generated SQL
// became `UPDATE vuln_scan_js_vulnerability ... FROM vuln_scan_js_vulnerability`
// and PostgreSQL answered SQLSTATE 42712 (table name specified more than once).
func TestJSScanDisposalStatusUpdateKeepsSingleTable(t *testing.T) {
	var logs bytes.Buffer
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "jsscan.db")), &gorm.Config{
		Logger: logger.New(log.New(&logs, "", 0), logger.Config{LogLevel: logger.Info}),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&database.VulnScanTask{}, &database.VulnScanJSVulnerability{}); err != nil {
		t.Fatalf("migrate models: %v", err)
	}

	if err := db.Create(&database.VulnScanTask{ID: "task-1", Version: 1, Status: "completed", ScanType: "jsscan"}).Error; err != nil {
		t.Fatalf("create task: %v", err)
	}
	if err := db.Create(&database.VulnScanJSVulnerability{
		ID: "vuln-1", TaskID: "task-1", Version: 1,
		Title: "Reflected XSS", Level: "high", Type: "xss", URL: "https://example.test/search",
	}).Error; err != nil {
		t.Fatalf("create vulnerability: %v", err)
	}

	// Mirror the handler: locate through the shared lookup, then write.
	var found database.VulnScanJSVulnerability
	if err := findJSScanVulnerability(db, "task-1", "vuln-1", 1).First(&found).Error; err != nil {
		t.Fatalf("locate vulnerability: %v", err)
	}

	logs.Reset()
	if err := updateJSScanVulnerabilityDisposalStatus(db, &found, "fixed"); err != nil {
		t.Fatalf("update disposal status: %v", err)
	}
	updateSQL := updateStatementFromLog(t, logs.String())
	if strings.Contains(strings.ToUpper(updateSQL), " FROM ") {
		t.Fatalf("disposal status update joined the table to itself: %s", updateSQL)
	}

	var stored database.VulnScanJSVulnerability
	if err := db.Where("id = ?", "vuln-1").First(&stored).Error; err != nil {
		t.Fatalf("reload vulnerability: %v", err)
	}
	if stored.DisposalStatus != "fixed" {
		t.Fatalf("disposal status = %q, want fixed", stored.DisposalStatus)
	}

	// The lookup itself must keep honouring task and version scoping.
	if err := findJSScanVulnerability(db, "task-1", "vuln-1", 2).First(&database.VulnScanJSVulnerability{}).Error; err != gorm.ErrRecordNotFound {
		t.Fatalf("version-scoped lookup error = %v, want record not found", err)
	}
}

func updateStatementFromLog(t *testing.T, output string) string {
	t.Helper()
	for _, line := range strings.Split(output, "\n") {
		if idx := strings.Index(line, "UPDATE "); idx >= 0 {
			return line[idx:]
		}
	}
	t.Fatalf("no UPDATE statement logged:\n%s", output)
	return ""
}
