//go:build linux

package main

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestLandlockRulesKeepOnlyTheTaskScope(t *testing.T) {
	scope := "/data/ai-pentest/tasks/7"
	handled := landlockHandledFS(5)
	rules := landlockRules(scope, handled, 5)

	byPath := map[string]uint64{}
	for _, rule := range rules {
		byPath[rule.path] = rule.access & handled
	}
	if byPath[scope] != handled {
		t.Fatalf("scope rule = %#x, want %#x", byPath[scope], handled)
	}
	for _, denied := range []string{"/tmp", "/run", "/var", "/root", "/home", "/dev/shm", "/proc/1"} {
		if _, ok := byPath[denied]; ok {
			t.Fatalf("unexpected Landlock allow rule for %s", denied)
		}
	}
	if byPath["/usr"]&unix.LANDLOCK_ACCESS_FS_WRITE_FILE != 0 {
		t.Fatal("system directory must be read-only")
	}
	if byPath["/proc"]&unix.LANDLOCK_ACCESS_FS_WRITE_FILE != 0 {
		t.Fatal("/proc must be read-only")
	}
}

func TestLandlockUnsupportedFilesystems(t *testing.T) {
	for magic, want := range map[uint64]string{
		0x65735546: "FUSE",
		0x01021997: "9p",
		0x6a656a63: "virtiofs/fakeowner",
		0x794c7630: "OverlayFS",
		0xef53:     "",
	} {
		if got := unsupportedLandlockFS(magic); got != want {
			t.Errorf("unsupportedLandlockFS(%#x) = %q, want %q", magic, got, want)
		}
	}
}

func TestLandlockHandledFSByABI(t *testing.T) {
	if got := landlockHandledFS(1); got&unix.LANDLOCK_ACCESS_FS_REFER != 0 {
		t.Fatal("ABI 1 must not handle REFER")
	}
	if got := landlockHandledFS(2); got&unix.LANDLOCK_ACCESS_FS_REFER == 0 {
		t.Fatal("ABI 2 must handle REFER")
	}
	if got := landlockHandledFS(3); got&unix.LANDLOCK_ACCESS_FS_TRUNCATE == 0 {
		t.Fatal("ABI 3 must handle TRUNCATE")
	}
	if got := landlockHandledFS(5); got&unix.LANDLOCK_ACCESS_FS_IOCTL_DEV == 0 {
		t.Fatal("ABI 5 must handle IOCTL_DEV")
	}
}
