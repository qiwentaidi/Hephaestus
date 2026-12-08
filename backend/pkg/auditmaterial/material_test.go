package auditmaterial

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func zipMaterial(t *testing.T, name string, entries map[string]string) *File {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for name, content := range entries {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprint(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := Receive(t.Context(), &data, name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestSourceArchiveIsReadOnlyAndRejectsTraversal(t *testing.T) {
	m := zipMaterial(t, "source.zip", map[string]string{"src/app.go": "package app"})
	dir := t.TempDir()
	if err := m.UnpackSource(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "src", "app.go")
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "package app" {
		t.Fatalf("unexpected extracted content: %q, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o222 != 0 {
		t.Fatalf("expected a read-only file, got %v, %v", info, err)
	}

	for _, name := range []string{"../outside.txt", "/outside.txt", "a/../outside.txt", "a\\outside.txt"} {
		t.Run(name, func(t *testing.T) {
			bad := zipMaterial(t, "bad.zip", map[string]string{name: "bad"})
			if err := bad.UnpackSource(t.Context(), t.TempDir()); err == nil {
				t.Fatal("expected invalid path to be rejected")
			}
		})
	}
}

func TestAPKManifestReport(t *testing.T) {
	m := zipMaterial(t, "app.apk", map[string]string{
		"AndroidManifest.xml": `<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="test.demo" android:versionName="2">
          <uses-permission android:name="android.permission.INTERNET"/>
          <application android:debuggable="false"><activity android:name=".Main" android:exported="false"/></application>
        </manifest>`,
	})
	report, err := m.InspectAPK()
	if err != nil {
		t.Fatal(err)
	}
	if report.Package != "test.demo" || report.Version != "2" || report.SHA256 != m.SHA256 ||
		len(report.Permissions) != 1 || len(report.Components) != 1 ||
		report.Components[0].Exported != "false" || report.Configuration[0].Value != "false" {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestDownloadRejectsNonPublicAddresses(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.1.1.1", "169.254.169.254", "100.64.0.1", "::ffff:192.168.0.1", "fc00::1", "2002::1"} {
		if publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("accepted non-public address %s", raw)
		}
	}
	for _, raw := range []string{"http://example.com/a.apk", "https://example.com:8443/a.apk", "https://user@example.com/a.apk"} {
		if _, err := Receive(context.Background(), nil, "", raw); err == nil {
			t.Errorf("accepted unsupported URL %s", raw)
		}
	}
}

func TestRealMobilePackage(t *testing.T) {
	path := os.Getenv("HEPHAESTUS_REAL_PACKAGE")
	if path == "" {
		t.Skip("HEPHAESTUS_REAL_PACKAGE not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := Receive(t.Context(), f, filepath.Base(path), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	kind, app := m.MobilePackageKind()
	t.Logf("kind=%s app=%s size=%d", kind, app, m.Size)
	dir := t.TempDir()
	if err := m.UnpackPackage(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	files := 0
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files++
		}
		return nil
	})
	t.Logf("unpacked %d files", files)
	if app != "" {
		if _, err := os.Stat(filepath.Join(dir, "Payload", app+".app", "Info.plist")); err != nil {
			t.Fatalf("Info.plist missing: %v", err)
		}
	}
}
