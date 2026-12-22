package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveResourceRootFromEnvAcceptsFingerprintOnlyDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "finger.yaml"), []byte("custom: []\n"), 0o644); err != nil {
		t.Fatalf("write fingerprint file: %v", err)
	}
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", "")
	t.Setenv("HEPHAESTUS_CONFIG_DIR", dir)

	if got := resolveResourceRootFromEnv(); got != dir {
		t.Fatalf("resolveResourceRootFromEnv() = %q, want %q", got, dir)
	}
}
