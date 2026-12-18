package socketauth

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSessionRotationAfterCrash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket volume")
	}
	socket := filepath.Join(t.TempDir(), "executor.sock")
	old, err := Publish(socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(socket+".session.pending", []byte("interrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := Publish(socket)
	if err != nil || old == next {
		t.Fatal("failed to rotate")
	}
	if got, err := Read(socket); err != nil || got != next {
		t.Fatal("wrong session")
	}
	if _, err := os.Stat(socket + ".session.pending"); !os.IsNotExist(err) {
		t.Fatal("left staging file")
	}
}

func TestReadRejectsUnsafeCredential(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket volume")
	}
	for _, tc := range []struct {
		name, data string
		mode       os.FileMode
	}{
		{"world readable", strings.Repeat("a", 64), 0644},
		{"oversize", strings.Repeat("a", 65), 0600},
		{"truncated", "partial", 0600},
		{"malformed", strings.Repeat("z", 64), 0600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := filepath.Join(t.TempDir(), "executor.sock")
			if err := os.WriteFile(socket+".session", []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(socket+".session", tc.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(socket); err == nil || strings.Contains(err.Error(), tc.data) {
				t.Fatal("accepted or exposed invalid credential")
			}
		})
	}
	socket := filepath.Join(t.TempDir(), "executor.sock")
	if _, err := Publish(socket); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("executor.sock.session", socket+"2.session"); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(socket + "2"); err == nil {
		t.Fatal("accepted symlink")
	}
}
