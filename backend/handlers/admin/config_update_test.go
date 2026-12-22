package admin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindConfigPayloadRootAcceptsFingerprintOnlyBundle(t *testing.T) {
	root := t.TempDir()
	writeFingerprintPayload(t, root)

	if !hasConfigPayload(root) {
		t.Fatal("hasConfigPayload() must recognize a bundle containing only finger.yaml")
	}
	got, err := findConfigPayloadRoot(root)
	if err != nil {
		t.Fatalf("findConfigPayloadRoot() error = %v", err)
	}
	if got != root {
		t.Fatalf("findConfigPayloadRoot() = %q, want %q", got, root)
	}
}

func TestFindConfigPayloadRootFindsFingerprintInsideConfigDirectory(t *testing.T) {
	extractDir := t.TempDir()
	payloadRoot := filepath.Join(extractDir, "config")
	if err := os.MkdirAll(payloadRoot, 0o755); err != nil {
		t.Fatalf("create payload directory: %v", err)
	}
	writeFingerprintPayload(t, payloadRoot)

	got, err := findConfigPayloadRoot(extractDir)
	if err != nil {
		t.Fatalf("findConfigPayloadRoot() error = %v", err)
	}
	if got != payloadRoot {
		t.Fatalf("findConfigPayloadRoot() = %q, want %q", got, payloadRoot)
	}
}

func TestCopyConfigFileReplacesExistingFile(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source.yaml")
	dst := filepath.Join(root, "config", "finger.yaml")
	if err := os.WriteFile(src, []byte("new-fingerprint"), 0o640); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatalf("create destination directory: %v", err)
	}
	if err := os.WriteFile(dst, []byte("old-fingerprint"), 0o644); err != nil {
		t.Fatalf("write destination: %v", err)
	}

	if err := copyConfigFile(src, dst); err != nil {
		t.Fatalf("copyConfigFile() error = %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if string(got) != "new-fingerprint" {
		t.Fatalf("destination content = %q, want %q", got, "new-fingerprint")
	}
}

func writeFingerprintPayload(t *testing.T, root string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "finger.yaml"), []byte("custom:\n  - name: test\n    rule:\n      - body=\"marker\"\n"), 0o644); err != nil {
		t.Fatalf("write fingerprint payload: %v", err)
	}
}
