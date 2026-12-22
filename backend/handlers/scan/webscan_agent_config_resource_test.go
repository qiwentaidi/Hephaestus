package scan

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	cfg "hephaestus-backend/pkg/config"
)

func TestBuildAgentConfigResourceZipIncludesFingerprint(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", root)

	fingerprint := []byte("custom:\n  - name: agent-fingerprint\n    rule:\n      - body=\"marker\"\n")
	if err := os.WriteFile(filepath.Join(root, "finger.yaml"), fingerprint, 0o644); err != nil {
		t.Fatalf("write fingerprint file: %v", err)
	}

	data, err := buildAgentConfigResourceZip("v9.9.9")
	if err != nil {
		t.Fatalf("buildAgentConfigResourceZip() error = %v", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open resource archive: %v", err)
	}
	gotFingerprint := false
	gotVersion := false
	for _, file := range reader.File {
		switch file.Name {
		case "finger.yaml":
			gotFingerprint = true
			rc, err := file.Open()
			if err != nil {
				t.Fatalf("open fingerprint entry: %v", err)
			}
			content, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("read fingerprint entry: %v", err)
			}
			if !bytes.Equal(content, fingerprint) {
				t.Fatalf("fingerprint entry content = %q, want %q", content, fingerprint)
			}
		case cfg.ConfigUpdateVersionFileName:
			gotVersion = true
		}
	}
	if !gotFingerprint {
		t.Fatal("resource archive is missing finger.yaml")
	}
	if !gotVersion {
		t.Fatal("resource archive is missing the config version marker")
	}
}
