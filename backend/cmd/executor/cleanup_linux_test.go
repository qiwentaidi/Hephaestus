//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRecoverStaleRunsKillsMarkedProcess(t *testing.T) {
	instance := "instance-" + randomToken()
	command := exec.Command("sleep", "30")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Env = append(os.Environ(),
		"HEPHAESTUS_EXECUTOR_INSTANCE="+instance,
		"HEPHAESTUS_EXECUTOR_TASK="+randomToken(),
	)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	root := t.TempDir()
	stateDir := t.TempDir()
	// Give the child a moment to publish its environment before recovery scans
	// /proc.
	deadline := time.Now().Add(2 * time.Second)
	for {
		processes, err := newProcessSampler().Scan()
		if err == nil {
			found := false
			for _, process := range processes {
				if process.PID == command.Process.Pid && process.InstanceToken == instance {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if time.Now().After(deadline) {
			_ = command.Process.Kill()
			t.Fatal("test process markers were not visible")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := recoverStaleRuns(root, stateDir, instance, newProcessSampler()); err != nil {
		_ = command.Process.Kill()
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("marked process exited successfully instead of being killed")
		}
	case <-time.After(5 * time.Second):
		_ = command.Process.Kill()
		t.Fatal("marked process survived executor recovery")
	}
}

func TestExecuteWithQuotaKillsMemoryOffender(t *testing.T) {
	scope := t.TempDir()
	stateDir := t.TempDir()
	manager := newQuotaManager(taskQuotaLimits{memoryBytes: 1}, newProcessSampler(), stateDir, "instance-"+randomToken())
	manager.interval = 20 * time.Millisecond
	result := executeWithQuota(context.Background(), scope, scope, runRequest{
		Command:   "sleep 5",
		Workdir:   scope,
		TimeoutMS: 10000,
	}, manager)
	if result.ExitCode != quotaExitCode || result.QuotaExceeded == "" {
		t.Fatalf("offending command was not stopped by the task quota: %+v", result)
	}
	if !strings.Contains(result.QuotaExceeded, "memory") {
		t.Fatalf("unexpected quota failure: %q", result.QuotaExceeded)
	}
	if entries, err := os.ReadDir(filepath.Join(scope, ".tmp")); err != nil || len(entries) != 0 {
		t.Fatalf("private temporary directory retained: %v %v", entries, err)
	}
	if records, err := loadRunRecords(stateDir); err != nil || len(records) != 0 {
		t.Fatalf("run journal retained: %v %v", records, err)
	}
}
