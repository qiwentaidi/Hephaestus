package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRemoveRunTempOnlyDeletesPrivateRunDir(t *testing.T) {
	scope := t.TempDir()
	if err := os.MkdirAll(filepath.Join(scope, ".tmp", "run-recorded"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scope, ".tmp", "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scope, "evidence.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeRunTemp(scope, filepath.Join(scope, ".tmp", "run-recorded")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scope, ".tmp", "run-recorded")); !os.IsNotExist(err) {
		t.Fatalf("run temp directory retained: %v", err)
	}
	for _, name := range []string{".tmp/keep.txt", "evidence.txt"} {
		if _, err := os.Stat(filepath.Join(scope, name)); err != nil {
			t.Fatalf("%s was removed: %v", name, err)
		}
	}
	for _, bad := range []string{
		filepath.Join(scope, ".tmp", "keep.txt"),
		filepath.Join(scope, ".tmp", "..", "evidence.txt"),
		filepath.Join(t.TempDir(), ".tmp", "run-outside"),
	} {
		if err := removeRunTemp(scope, bad); err == nil {
			t.Fatalf("accepted unsafe temporary path %q", bad)
		}
	}
}

func TestRemoveRunTempRefusesSymlinkedPrivateDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks are privileged on Windows")
	}
	scope := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "run-outside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "run-outside", "data"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(scope, ".tmp")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := removeRunTemp(scope, filepath.Join(scope, ".tmp", "run-outside")); err == nil {
		t.Fatal("followed a symlinked .tmp directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "run-outside", "data")); err != nil {
		t.Fatalf("outside data removed: %v", err)
	}
}

func TestRecoverStaleRunsCleansOwnProcessesAndTempDirs(t *testing.T) {
	root := t.TempDir()
	scope := filepath.Join(root, "ai-pentest", "tasks", "A")
	session := filepath.Join(root, "ai-pentest", "sessions", "S")
	for _, dir := range []string{
		filepath.Join(scope, ".tmp", "run-recorded"),
		filepath.Join(scope, ".tmp", "run-untracked"),
		filepath.Join(scope, ".tmp", "keep"),
		filepath.Join(session, ".tmp", "run-session"),
		filepath.Join(root, "other", ".tmp", "run-outside"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(scope, "evidence.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	instance := executorInstanceToken(root, stateDir)
	token := "0123456789abcdef0123456789abcdef"
	recordPath := runRecordPath(stateDir, token)
	if err := writeRunRecord(recordPath, runRecordData{
		Token: token, Instance: instance, Scope: scope,
		TempDir: filepath.Join(scope, ".tmp", "run-recorded"), PGID: 4242,
	}); err != nil {
		t.Fatal(err)
	}
	sampler := &fakeProcessSampler{}
	sampler.Set(
		processSnapshot{PID: 4242, PGID: 4242, InstanceToken: instance, TaskToken: "task", RunToken: token},
		processSnapshot{PID: 9000, PGID: 9000, InstanceToken: "another-executor", TaskToken: "other"},
	)
	if err := recoverStaleRuns(root, stateDir, instance, sampler); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(recordPath); !os.IsNotExist(err) {
		t.Fatalf("run journal retained: %v", err)
	}
	for _, removed := range []string{
		filepath.Join(scope, ".tmp", "run-recorded"),
		filepath.Join(scope, ".tmp", "run-untracked"),
		filepath.Join(session, ".tmp", "run-session"),
	} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Fatalf("stale temporary directory retained: %s", removed)
		}
	}
	for _, kept := range []string{
		filepath.Join(scope, "evidence.txt"),
		filepath.Join(scope, ".tmp", "keep"),
		filepath.Join(root, "other", ".tmp", "run-outside"),
	} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("unrelated path removed: %s: %v", kept, err)
		}
	}
	killedSelf := false
	for _, signal := range sampler.Signals() {
		if signal.pid == 9000 {
			t.Fatal("killed a process from another executor instance")
		}
		if signal.pid == 4242 && signal.signal == processKill {
			killedSelf = true
		}
	}
	if !killedSelf {
		t.Fatal("leftover task process was not killed")
	}
	killedGroup := false
	for _, pgid := range sampler.groups {
		if pgid == 4242 {
			killedGroup = true
		}
	}
	if !killedGroup {
		t.Fatal("leftover task process group was not killed")
	}
}

func TestSweepStaleTaskTempsAlsoCleansWorkerRootScope(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".tmp", "run-worker"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".tmp", "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "evidence.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sweepStaleTaskTemps(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tmp", "run-worker")); !os.IsNotExist(err) {
		t.Fatalf("worker root run temp retained: %v", err)
	}
	for _, keep := range []string{filepath.Join(root, ".tmp", "keep"), filepath.Join(root, "evidence.txt")} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("unrelated path removed: %s: %v", keep, err)
		}
	}
}

func TestSweepStaleTaskTempsSkipsSymlinkedTaskTmp(t *testing.T) {
	root := t.TempDir()
	scope := filepath.Join(root, "ai-pentest", "tasks", "A")
	if err := os.MkdirAll(scope, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "run-outside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(scope, ".tmp")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := sweepStaleTaskTemps(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "run-outside")); err != nil {
		t.Fatalf("symlink target was modified: %v", err)
	}
}

func TestLoadRunRecordsDropsMalformedEntries(t *testing.T) {
	stateDir := t.TempDir()
	runs := filepath.Join(stateDir, "runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runs, "staged.json.tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	records, err := loadRunRecords(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("malformed record accepted: %+v", records)
	}
	entries, err := os.ReadDir(runs)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("malformed journal entry retained: %v", entries)
	}
}

func TestExecutorInstanceTokenIsStableAndDeploymentSpecific(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	first := executorInstanceToken(root, state)
	second := executorInstanceToken(root, state)
	if first == "" || first != second {
		t.Fatalf("instance token not stable: %q %q", first, second)
	}
	other := executorInstanceToken(root, filepath.Join(state, "other"))
	if other == first {
		t.Fatal("state directory did not distinguish executor instances")
	}
	if strings.Trim(first, "0123456789abcdef") != "" {
		t.Fatalf("instance token is not hex: %q", first)
	}
}
