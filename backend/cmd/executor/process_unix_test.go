//go:build unix

package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExecuteKillsProcessGroupOnTimeout(t *testing.T) {
	root := t.TempDir()
	workdir := filepath.Join(root, "task")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	result := execute(context.Background(), workdir, workdir, runRequest{
		Command:   "sleep 30 & echo $! > child.pid; wait",
		Workdir:   workdir,
		TimeoutMS: 1000,
	})
	if !result.TimedOut {
		t.Fatalf("command did not time out: %+v", result)
	}
	raw, err := os.ReadFile(filepath.Join(workdir, "child.pid"))
	if err != nil {
		t.Fatalf("child pid was not recorded: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("invalid child pid %q: %v", raw, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := syscall.Kill(pid, 0); err == nil {
			if time.Now().After(deadline) {
				t.Fatalf("child process %d survived the timeout", pid)
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return
	}
}

func TestRunTemporaryDirectoryLifecycle(t *testing.T) {
	scope := t.TempDir()
	temp := filepath.Join(scope, ".tmp")
	if err := os.Mkdir(temp, 0700); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(temp, "other")
	if err := os.WriteFile(sibling, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := make(chan string, 3)
	t.Run("concurrent", func(t *testing.T) {
		for _, cmd := range []string{"exit 0", "exit 1", "sleep 4"} {
			t.Run(cmd, func(t *testing.T) {
				t.Parallel()
				result := execute(context.Background(), scope, scope, runRequest{Command: `printf '%s' "$TMPDIR"; mkdir "$TMPDIR/sub"; echo data > "$TMPDIR/sub/data"; ` + cmd, TimeoutMS: 750})
				if filepath.Dir(result.Stdout) != temp {
					t.Fatalf("unexpected temp path %+v", result)
				}
				if cmd == "sleep 4" && !result.TimedOut {
					t.Fatal("expected timeout")
				}
				if _, err := os.Stat(result.Stdout); !os.IsNotExist(err) {
					t.Fatal("temporary directory retained")
				}
				paths <- result.Stdout
			})
		}
	})
	close(paths)
	seen := map[string]bool{}
	for p := range paths {
		if seen[p] {
			t.Fatal("reused temporary directory")
		}
		seen[p] = true
	}
	if data, err := os.ReadFile(sibling); err != nil || string(data) != "keep" {
		t.Fatal("removed unrelated file")
	}
}

func TestRunRejectsRedirectedPrivateDirectories(t *testing.T) {
	for _, name := range []string{".home", ".tmp"} {
		scope := t.TempDir()
		other := t.TempDir()
		if err := os.Symlink(other, filepath.Join(scope, name)); err != nil {
			t.Skip(err)
		}
		result := execute(context.Background(), scope, scope, runRequest{Command: "exit 0", TimeoutMS: 1000})
		if result.ExitCode != executorExitError {
			t.Fatalf("accepted redirected %s", name)
		}
		if entries, err := os.ReadDir(other); err != nil || len(entries) != 0 {
			t.Fatal("modified unrelated directory")
		}
	}
}
