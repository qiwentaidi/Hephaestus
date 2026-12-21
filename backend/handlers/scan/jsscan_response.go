package scan

import (
	"fmt"
	"hephaestus-backend/pkg/database"
	"net/http"
	"strings"

	"gorm.io/gorm"
)

// normalizeJSScanVulnerabilityResponse backfills legacy body-only finding
// evidence with the response head captured by the same scan. The body must
// match the saved API exchange exactly, so headers from an unrelated replay
// are never attached to different evidence.
func normalizeJSScanVulnerabilityResponse(db *gorm.DB, vuln *database.VulnScanJSVulnerability) {
	if db == nil || vuln == nil || strings.TrimSpace(vuln.Response) == "" || hasRawHTTPResponseStatusLine(vuln.Response) {
		return
	}

	var resource database.VulnScanJSAPIResource
	err := db.Where(
		"task_id = ? AND version = ? AND url = ? AND method = ?",
		vuln.TaskID, vuln.Version, vuln.URL, vuln.Method,
	).Order("fetched_at DESC").Order("id DESC").First(&resource).Error
	if err != nil || resource.ResponseCode < 100 || resource.ResponseCode > 999 || resource.ResponseBody != vuln.Response {
		return
	}

	vuln.Response = buildJSScanRawResponse(resource.ResponseCode, resource.ResponseHeaders, resource.ResponseBody)
}

func hasRawHTTPResponseStatusLine(raw string) bool {
	line := raw
	if index := strings.IndexAny(line, "\r\n"); index >= 0 {
		line = line[:index]
	}
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") || len(fields[1]) != 3 {
		return false
	}
	for _, char := range fields[1] {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func buildJSScanRawResponse(statusCode int, responseHeaders map[string]string, body string) string {
	status := fmt.Sprintf("%d", statusCode)
	if text := http.StatusText(statusCode); text != "" {
		status += " " + text
	}

	headers := make(http.Header, len(responseHeaders))
	for key, value := range responseHeaders {
		headers[key] = append(headers[key], value)
	}

	var builder strings.Builder
	builder.WriteString("HTTP/1.1 ")
	builder.WriteString(status)
	builder.WriteString("\r\n")
	_ = headers.Write(&builder)
	builder.WriteString("\r\n")
	builder.WriteString(body)
	return builder.String()
}
