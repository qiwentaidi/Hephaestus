package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestResourceArchiveRemainsReadableByWorker(t *testing.T) {
	root := t.TempDir()
	archive, err := os.Create(filepath.Join(root, "config.zip"))
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(archive)
	entries := []struct {
		name    string
		mode    os.FileMode
		content string
	}{
		{"pocs/", os.ModeDir | 0o400, ""},
		{"pocs/missing-mode.yaml", 0, "id: missing-mode"},
		{"pocs/readonly.yaml", 0o400, "id: original"},
		{"pocs/readonly.yaml", 0o400, "id: updated"},
	}
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name}
		header.SetMode(entry.mode)
		file, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	extracted := filepath.Join(root, "extracted")
	if err := unzipAgentConfigResource(archive.Name(), extracted); err != nil {
		t.Fatal(err)
	}
	// Exercise the actual next stage, not just extraction's write operation.
	copied := filepath.Join(root, "copied")
	if err := copyAgentConfigResourceDir(filepath.Join(extracted, "pocs"), copied); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"missing-mode.yaml": "id: missing-mode", "readonly.yaml": "id: updated"} {
		data, err := os.ReadFile(filepath.Join(copied, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s: got %q, want %q", name, data, want)
		}
	}
}

func TestHasAgentConfigResourcePayloadAcceptsFingerprintFile(t *testing.T) {
	root := t.TempDir()
	if hasAgentConfigResourcePayload(root) {
		t.Fatal("empty directory must not be treated as a config resource payload")
	}
	if err := os.WriteFile(filepath.Join(root, "finger.yaml"), []byte("custom: []\n"), 0o644); err != nil {
		t.Fatalf("write fingerprint file: %v", err)
	}
	if !hasAgentConfigResourcePayload(root) {
		t.Fatal("finger.yaml-only payload must be accepted")
	}
}

func TestApplyAgentConfigResourceZipUpdatesFingerprint(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", root)

	pocPath := filepath.Join(root, "pocs", "existing.yaml")
	if err := os.MkdirAll(filepath.Dir(pocPath), 0o755); err != nil {
		t.Fatalf("create pocs directory: %v", err)
	}
	if err := os.WriteFile(pocPath, []byte("id: existing\n"), 0o644); err != nil {
		t.Fatalf("write existing poc: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "finger.yaml"), []byte("old: []\n"), 0o644); err != nil {
		t.Fatalf("write old fingerprint: %v", err)
	}

	zipPath := filepath.Join(t.TempDir(), "config.zip")
	archive, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	writer := zip.NewWriter(archive)
	entry, err := writer.Create("finger.yaml")
	if err != nil {
		t.Fatalf("create fingerprint entry: %v", err)
	}
	if _, err := entry.Write([]byte("custom:\n  - name: updated\n    rule:\n      - body=\"updated\"\n")); err != nil {
		t.Fatalf("write fingerprint entry: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close archive writer: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("close archive: %v", err)
	}

	if err := applyAgentConfigResourceZip(zipPath, "v1.2.3"); err != nil {
		t.Fatalf("applyAgentConfigResourceZip() error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "finger.yaml"))
	if err != nil {
		t.Fatalf("read updated fingerprint: %v", err)
	}
	if string(got) != "custom:\n  - name: updated\n    rule:\n      - body=\"updated\"\n" {
		t.Fatalf("updated fingerprint content = %q", got)
	}
	if _, err := os.Stat(pocPath); err != nil {
		t.Fatalf("pocs missing from the archive must not delete local resources: %v", err)
	}
	version, err := os.ReadFile(filepath.Join(root, agentConfigVersionFileName))
	if err != nil {
		t.Fatalf("read config version: %v", err)
	}
	if string(version) != "v1.2.3\n" {
		t.Fatalf("config version = %q, want %q", version, "v1.2.3\n")
	}
}
