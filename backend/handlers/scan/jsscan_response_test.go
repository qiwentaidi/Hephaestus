package scan

import (
	"hephaestus-backend/pkg/database"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newJSScanResponseTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "jsscan-response.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.VulnScanJSVulnerability{}, &database.VulnScanJSAPIResource{}); err != nil {
		t.Fatalf("migrate models: %v", err)
	}
	return db
}

func TestNormalizeJSScanVulnerabilityResponseBackfillsCapturedHead(t *testing.T) {
	db := newJSScanResponseTestDB(t)
	const body = `{"id":123,"name":"alice"}`
	resource := database.VulnScanJSAPIResource{
		ID: "resource-1", TaskID: "task-1", Version: 2,
		URL: "https://example.test/api/users/123", Method: "GET",
		ResponseCode: 200,
		ResponseHeaders: map[string]string{
			"Content-Type": "application/json",
			"X-Request-Id": "request-1",
		},
		ResponseBody: body,
	}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatalf("create api resource: %v", err)
	}

	vuln := database.VulnScanJSVulnerability{
		ID: "vuln-1", TaskID: "task-1", Version: 2,
		URL: resource.URL, Method: "GET", Response: body,
	}
	normalizeJSScanVulnerabilityResponse(db, &vuln)

	if !strings.HasPrefix(vuln.Response, "HTTP/1.1 200 OK\r\n") {
		t.Fatalf("missing status line: %q", vuln.Response)
	}
	if !strings.Contains(vuln.Response, "Content-Type: application/json\r\n") ||
		!strings.Contains(vuln.Response, "X-Request-Id: request-1\r\n") {
		t.Fatalf("missing captured response headers: %q", vuln.Response)
	}
	if !strings.HasSuffix(vuln.Response, "\r\n\r\n"+body) {
		t.Fatalf("missing original response body: %q", vuln.Response)
	}
}

func TestNormalizeJSScanVulnerabilityResponseRejectsWrongOrMissingCapture(t *testing.T) {
	db := newJSScanResponseTestDB(t)
	resource := database.VulnScanJSAPIResource{
		ID: "resource-1", TaskID: "task-1", Version: 2,
		URL: "https://example.test/api/users/123", Method: "GET",
		ResponseCode: 200, ResponseHeaders: map[string]string{"Content-Type": "application/json"},
		ResponseBody: `{"different":true}`,
	}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatalf("create api resource: %v", err)
	}

	unchanged := database.VulnScanJSVulnerability{
		ID: "vuln-1", TaskID: "task-1", Version: 2,
		URL: resource.URL, Method: "GET", Response: `{"id":123}`,
	}
	normalizeJSScanVulnerabilityResponse(db, &unchanged)
	if unchanged.Response != `{"id":123}` {
		t.Fatalf("mismatched capture must not be attached to finding evidence: %q", unchanged.Response)
	}

	missing := database.VulnScanJSVulnerability{
		ID: "vuln-2", TaskID: "task-1", Version: 2,
		URL: "https://example.test/api/other", Method: "GET", Response: `{"id":456}`,
	}
	normalizeJSScanVulnerabilityResponse(db, &missing)
	if missing.Response != `{"id":456}` {
		t.Fatalf("missing capture must leave body-only evidence unchanged: %q", missing.Response)
	}
}

func TestNormalizeJSScanVulnerabilityResponseKeepsExistingRawResponse(t *testing.T) {
	db := newJSScanResponseTestDB(t)
	raw := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n{\"id\":123}"
	vuln := database.VulnScanJSVulnerability{Response: raw}
	normalizeJSScanVulnerabilityResponse(db, &vuln)
	if vuln.Response != raw {
		t.Fatalf("existing raw response was changed: %q", vuln.Response)
	}
}
