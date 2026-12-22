package webscan

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	fingerssdk "github.com/qiwentaidi/fingers/lib"
)

func writeFingerprintFixture(t *testing.T, path, name, marker string) []byte {
	t.Helper()
	data := []byte("custom:\n  - name: " + name + "\n    rule:\n      - body=\"" + marker + "\"\n")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write fingerprint fixture: %v", err)
	}
	return data
}

func TestLoadFingerprintsReadsExternalFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", dir)

	path := FingerprintFilePath()
	if path != filepath.Join(dir, FingerprintFileName) {
		t.Fatalf("FingerprintFilePath() = %q, want %q", path, filepath.Join(dir, FingerprintFileName))
	}
	expected := writeFingerprintFixture(t, path, "external-only", "external-only-marker")

	fingers, err := LoadFingerprints()
	if err != nil {
		t.Fatalf("LoadFingerprints() error = %v", err)
	}
	found := false
	for _, finger := range fingers {
		if finger.ProductName == "external-only" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("LoadFingerprints() did not load the external fingerprint file")
	}

	// Loading must never overwrite a user-maintained external file.
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read external fingerprint file: %v", err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatal("external fingerprint file was unexpectedly overwritten")
	}
}

func TestLoadFingerprintsSeedsMissingExternalFileFromBuiltin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", dir)

	path := FingerprintFilePath()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected missing external fingerprint file, stat error = %v", err)
	}

	fingers, err := LoadFingerprints()
	if err != nil {
		t.Fatalf("LoadFingerprints() error = %v", err)
	}
	if len(fingers) == 0 {
		t.Fatal("expected seeded fingerprints to be loaded")
	}
	expected, err := builtinFingerprintFS.ReadFile(builtinFingerprintName)
	if err != nil {
		t.Fatalf("read embedded fingerprint: %v", err)
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read seeded fingerprint file: %v", err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatal("seeded external fingerprint file does not match the embedded default")
	}

	replacement := []byte("custom:\n  - name: kept\n    rule:\n      - body=\"kept\"\n")
	if err := os.WriteFile(path, replacement, 0o644); err != nil {
		t.Fatalf("replace external fingerprint file: %v", err)
	}
	if _, err := EnsureFingerprintFile(); err != nil {
		t.Fatalf("EnsureFingerprintFile() error = %v", err)
	}
	actual, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read replaced fingerprint file: %v", err)
	}
	if !bytes.Equal(actual, replacement) {
		t.Fatal("EnsureFingerprintFile() overwrote an existing external fingerprint file")
	}
}

func TestFingerprintOptionReadsUpdatedExternalFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HEPHAESTUS_RESOURCE_DIR", dir)

	path := FingerprintFilePath()
	first := writeFingerprintFixture(t, path, "first", "first-marker")
	option, err := FingerprintOption()
	if err != nil {
		t.Fatalf("FingerprintOption() error = %v", err)
	}
	var firstOptions fingerssdk.Options
	if err := option(&firstOptions); err != nil {
		t.Fatalf("apply first fingerprint option: %v", err)
	}
	if !bytes.Equal(firstOptions.FingerprintData, first) {
		t.Fatal("FingerprintOption() did not use the external fingerprint file")
	}

	second := writeFingerprintFixture(t, path, "second", "second-marker")
	option, err = FingerprintOption()
	if err != nil {
		t.Fatalf("FingerprintOption() after update error = %v", err)
	}
	var secondOptions fingerssdk.Options
	if err := option(&secondOptions); err != nil {
		t.Fatalf("apply second fingerprint option: %v", err)
	}
	if !bytes.Equal(secondOptions.FingerprintData, second) {
		t.Fatal("FingerprintOption() did not pick up the updated external fingerprint file")
	}
}
