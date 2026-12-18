package safefile

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := Open(root, "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "inside" {
		t.Fatalf("content = %q", data)
	}
}

func TestOpenRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"../outside.txt", "/etc/passwd", ".."} {
		if file, err := Open(root, name); err == nil {
			_ = file.Close()
			t.Errorf("opened %q", name)
		}
	}
}

func TestOpenRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "leak.png")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if file, err := Open(root, "leak.png"); err == nil {
		_ = file.Close()
		t.Fatal("followed a symlink out of the root")
	}
}

func TestOpenRejectsParentSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "sub")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if file, err := Open(root, "sub/file"); err == nil {
		_ = file.Close()
		t.Fatal("followed a parent symlink out of the root")
	}
}

func TestOpenWithinUsesRecordedPath(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "exports", "report.csv")
	if err := os.MkdirAll(filepath.Dir(inside), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, []byte("a,b"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := OpenWithin(root, inside)
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err := OpenWithin(root, filepath.Join(t.TempDir(), "outside.csv")); err == nil {
		t.Fatal("opened a path outside the root")
	}
}

func TestOpenSymlinkInsideRootIsAllowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "real.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(root, "alias.txt")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	file, err := Open(root, "alias.txt")
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
}

func TestWriteFileRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(outside, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "output.txt")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := WriteFile(root, filepath.Join(root, "output.txt"), []byte("pwned"), 0o600); err == nil {
		t.Fatal("write followed a symlink out of the root")
	}
	data, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("outside file was rewritten: %q", data)
	}
}

func TestReadFileRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink needs privileges on Windows")
	}
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "transcript.json")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if data, err := ReadFile(root, "transcript.json"); err == nil {
		t.Fatalf("read followed a symlink out of the root: %q", data)
	}
}

func TestWorkspaceHardLinkRejectedBeforeTruncation(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "task")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(base, "other")
	if err := os.WriteFile(original, []byte("preserved"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Link(original, alias); err != nil {
		t.Skip(err)
	}
	if _, err := ReadFile(root, "alias"); err == nil {
		t.Fatal("read hard link")
	}
	if err := WriteFile(root, alias, []byte("changed"), 0600); err == nil {
		t.Fatal("wrote hard link")
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != "preserved" {
		t.Fatalf("original changed: %q %v", data, err)
	}
}

func TestOverwriteRegularFile(t *testing.T) {
	root := t.TempDir()
	for _, s := range []string{"long initial contents", "ok"} {
		if err := WriteFile(root, filepath.Join(root, "report"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		data, err := ReadFile(root, "report")
		if err != nil || string(data) != s {
			t.Fatalf("got %q %v", data, err)
		}
	}
}

func TestWorkspaceRejectsRedirectedTaskRoot(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HEPHAESTUS_DATA_DIR", base)
	other := filepath.Join(base, "taskB")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "data"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for i, target := range []string{"taskB", other} {
		path := filepath.Join(base, []string{"relative", "absolute"}[i])
		if err := os.Symlink(target, path); err != nil {
			t.Skip(err)
		}
		if _, err := ReadFile(path, "data"); err == nil {
			t.Fatal("read other task")
		}
		if err := WriteFile(path, filepath.Join(path, "data"), []byte("changed"), 0600); err == nil {
			t.Fatal("wrote other task")
		}
		if dir, err := OpenWorkspace(filepath.Join(path, "extra"), true); err == nil {
			dir.Close()
			t.Fatal("created in redirected task")
		}
	}
	if _, err := os.Stat(filepath.Join(other, "extra")); !os.IsNotExist(err) {
		t.Fatal("created sibling directory")
	}
	if data, err := ReadFile(other, "data"); err != nil || string(data) != "original" {
		t.Fatal("sibling modified", err)
	}
}
