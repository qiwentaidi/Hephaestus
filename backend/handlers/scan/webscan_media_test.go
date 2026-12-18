package scan

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestServeScanAssetServesRegularFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "icon.png"), []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, w := testGinContext(t, "/favicon/icon.png")
	if !serveScanAsset(c, dir, "icon.png", "image/png") {
		t.Fatal("regular file not handled")
	}
	if w.Code != http.StatusOK || w.Body.String() != "png-bytes" {
		t.Fatalf("unexpected response: %d %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q", got)
	}
}

func TestServeScanAssetRefusesSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(outside, []byte("db-password-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "leak.png")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	c, w := testGinContext(t, "/favicon/leak.png")
	if !serveScanAsset(c, dir, "leak.png", "image/png") {
		t.Fatal("escape not handled")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Fatal("served a file outside the asset directory")
	}
}

func TestServeScanAssetFallsBackWhenMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := testGinContext(t, "/favicon/missing.png")
	if serveScanAsset(c, t.TempDir(), "missing.png", "image/png") {
		t.Fatal("missing file must fall back to the database")
	}
}

func testGinContext(t *testing.T, target string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	return c, w
}
