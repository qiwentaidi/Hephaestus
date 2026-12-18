//go:build linux || darwin

package safefile

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFORejectedWithoutPeer(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		_, readErr := ReadFile(root, "fifo")
		writeErr := WriteFile(root, path, []byte("data"), 0600)
		done <- readErr != nil && writeErr != nil
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("accepted FIFO")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked on FIFO")
	}
}
