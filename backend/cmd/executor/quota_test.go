package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedSignal struct {
	pid    int
	signal processSignal
}

type fakeProcessSampler struct {
	mu        sync.Mutex
	processes []processSnapshot
	signals   []recordedSignal
	groups    []int
}

func (f *fakeProcessSampler) Set(processes ...processSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processes = append([]processSnapshot(nil), processes...)
}

func (f *fakeProcessSampler) Scan() ([]processSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]processSnapshot(nil), f.processes...), nil
}

func (f *fakeProcessSampler) Signal(pid int, signal processSignal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signals = append(f.signals, recordedSignal{pid: pid, signal: signal})
	// A SIGKILL takes the process out of the fake table so recovery can
	// observe that the process exited.
	if signal == processKill {
		kept := f.processes[:0]
		for _, process := range f.processes {
			if process.PID != pid {
				kept = append(kept, process)
			}
		}
		f.processes = kept
	}
	return nil
}

func (f *fakeProcessSampler) KillGroup(pgid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.groups = append(f.groups, pgid)
	kept := f.processes[:0]
	for _, process := range f.processes {
		if process.PGID != pgid {
			kept = append(kept, process)
		}
	}
	f.processes = kept
	return nil
}

func (f *fakeProcessSampler) Signals() []recordedSignal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedSignal(nil), f.signals...)
}

func TestTaskQuotaLimitsFromEnv(t *testing.T) {
	limits, err := taskQuotaLimitsFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if limits.memoryBytes != defaultTaskMemoryMB<<20 || limits.cpuCores != defaultTaskCPUCores || limits.pids != defaultTaskPIDs {
		t.Fatalf("unexpected defaults: %+v", limits)
	}
	values := map[string]string{
		"HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB": "0",
		"HEPHAESTUS_EXECUTOR_TASK_CPU_CORES": "0.5",
		"HEPHAESTUS_EXECUTOR_TASK_PIDS":      "12",
	}
	limits, err = taskQuotaLimitsFromEnv(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	if limits.memoryBytes != 0 || limits.cpuCores != 0.5 || limits.pids != 12 {
		t.Fatalf("unexpected overrides: %+v", limits)
	}
	for key, value := range map[string]string{
		"HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB": "-1",
		"HEPHAESTUS_EXECUTOR_TASK_CPU_CORES": "NaN",
		"HEPHAESTUS_EXECUTOR_TASK_PIDS":      "many",
	} {
		values := map[string]string{key: value}
		if _, err := taskQuotaLimitsFromEnv(func(k string) string { return values[k] }); err == nil {
			t.Fatalf("invalid %s accepted", key)
		}
	}
}

func TestTaskQuotaMemoryLimitCancelsEveryRunForTask(t *testing.T) {
	sampler := &fakeProcessSampler{}
	manager := newQuotaManager(taskQuotaLimits{memoryBytes: 1000}, sampler, "", "instance")
	manager.interval = time.Hour
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	run1 := manager.begin("/work/tasks/A", cancel1)
	run2 := manager.begin("/work/tasks/A", cancel2)
	if run1 == nil || run2 == nil {
		t.Fatal("quota run not registered")
	}
	sampler.Set(processSnapshot{
		PID: 400, PGID: 400, InstanceToken: "instance", TaskToken: run1.task.token,
		RSSBytes: 2000, Threads: 1,
	})
	run1.task.enforce(time.Now())

	for i, ctx := range []context.Context{ctx1, ctx2} {
		select {
		case <-ctx.Done():
		default:
			t.Fatalf("run %d was not cancelled", i+1)
		}
	}
	for i, run := range []*runQuota{run1, run2} {
		if !strings.Contains(run.failure(), "memory quota") {
			t.Fatalf("run %d failure = %q", i+1, run.failure())
		}
	}
	seenStop := false
	for _, signal := range sampler.Signals() {
		if signal.pid == 400 && signal.signal == processKill {
			seenStop = true
		}
	}
	if !seenStop {
		t.Fatal("quota offender was not killed")
	}
	run1.finish()
	run2.finish()
	if len(manager.tasks) != 0 {
		t.Fatalf("task quota state retained after all runs: %d", len(manager.tasks))
	}
}

func TestTaskQuotaProcessLimitIsTaskScoped(t *testing.T) {
	sampler := &fakeProcessSampler{}
	manager := newQuotaManager(taskQuotaLimits{pids: 2}, sampler, "", "instance")
	manager.interval = time.Hour
	_, cancelA := context.WithCancel(context.Background())
	ctxB, cancelB := context.WithCancel(context.Background())
	runA := manager.begin("/work/tasks/A", cancelA)
	runB := manager.begin("/work/tasks/B", cancelB)
	sampler.Set(processSnapshot{
		PID: 501, PGID: 501, InstanceToken: "instance", TaskToken: runA.task.token,
		RSSBytes: 10, Threads: 3,
	})
	runA.task.enforce(time.Now())
	if runA.failure() == "" {
		t.Fatal("process quota did not fail run A")
	}
	if runB.failure() != "" {
		t.Fatal("task A quota affected task B")
	}
	select {
	case <-ctxB.Done():
		t.Fatal("task B was cancelled")
	default:
	}
	runA.finish()
	runB.finish()
}

func TestTaskQuotaCPUThrottlesAndResumes(t *testing.T) {
	sampler := &fakeProcessSampler{}
	manager := newQuotaManager(taskQuotaLimits{cpuCores: 1}, sampler, "", "instance")
	manager.interval = time.Hour
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := manager.begin("/work/tasks/A", cancel)
	process := processSnapshot{
		PID: 600, PGID: 600, InstanceToken: "instance", TaskToken: run.task.token,
		Threads: 1,
	}
	base := time.Unix(1000, 0)
	sampler.Set(process)
	run.task.enforce(base)

	process.CPUSeconds = 2.0
	sampler.Set(process)
	run.task.enforce(base.Add(time.Second))
	if got := sampler.Signals(); len(got) != 1 || got[0].pid != 600 || got[0].signal != processStop {
		t.Fatalf("unexpected throttle signals: %+v", got)
	}

	run.task.enforce(base.Add(1500 * time.Millisecond))
	if got := sampler.Signals(); len(got) != 1 {
		t.Fatalf("process resumed before budget repayment: %+v", got)
	}
	run.task.enforce(base.Add(2 * time.Second))
	if got := sampler.Signals(); len(got) != 2 || got[1].signal != processContinue {
		t.Fatalf("process was not resumed: %+v", got)
	}
	if run.failure() != "" {
		t.Fatalf("CPU throttle failed the run: %q", run.failure())
	}
	run.finish()
}

func TestRunJournalTracksPGIDAndCleansUp(t *testing.T) {
	stateDir := t.TempDir()
	manager := newQuotaManager(taskQuotaLimits{}, &fakeProcessSampler{}, stateDir, "instance")
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := manager.begin("/work/tasks/A", cancel)
	tempDir := "/work/tasks/A/.tmp/run-recorded"
	if err := run.recordTemp(tempDir); err != nil {
		t.Fatal(err)
	}
	path := runRecordPath(stateDir, run.runToken)
	record := readRecord(t, path)
	if record.Token != run.runToken || record.Instance != "instance" ||
		record.Scope != "/work/tasks/A" || record.TempDir != tempDir || record.PGID != 0 {
		t.Fatalf("unexpected record: %+v", record)
	}
	run.setPGID(4321)
	if record = readRecord(t, path); record.PGID != 4321 {
		t.Fatalf("pgid not journaled: %+v", record)
	}
	run.clearRecord()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("journal entry retained: %v", err)
	}
	run.finish()
}

func readRecord(t *testing.T, path string) runRecordData {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record runRecordData
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestExecuteJournalsAndCleansRun(t *testing.T) {
	root := t.TempDir()
	scope := root + "/tasks/A"
	if err := os.MkdirAll(scope, 0o700); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	manager := newQuotaManager(taskQuotaLimits{}, &fakeProcessSampler{}, stateDir, "instance")
	result := executeWithQuota(context.Background(), scope, scope, runRequest{
		Command:   `printf '%s|%s' "$HEPHAESTUS_EXECUTOR_INSTANCE" "$HEPHAESTUS_EXECUTOR_TASK"; printf ok > evidence.txt`,
		Workdir:   scope,
		TimeoutMS: 5000,
		Env:       map[string]string{"HEPHAESTUS_EXECUTOR_TASK": "spoofed"},
	}, manager)
	if result.ExitCode != 0 {
		t.Fatalf("command failed: %+v", result)
	}
	parts := strings.Split(result.Stdout, "|")
	if len(parts) != 2 || parts[0] != "instance" || parts[1] == "" || parts[1] == "spoofed" {
		t.Fatalf("unexpected marker environment: %q", result.Stdout)
	}
	entries, err := os.ReadDir(scope + "/.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("private run directory retained: %+v", entries)
	}
	records, err := loadRunRecords(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("run journal retained after completion: %+v", records)
	}
	if data, err := os.ReadFile(scope + "/evidence.txt"); err != nil || string(data) != "ok" {
		t.Fatalf("task evidence was not preserved: %v %q", err, data)
	}
}
