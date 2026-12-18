package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTaskMemoryMB = 512
	defaultTaskCPUCores = 1.0
	defaultTaskPIDs     = 64

	// The monitor samples process trees often enough to stop a runaway
	// allocation before it can take the whole container down, while keeping
	// /proc overhead small.
	quotaCheckInterval = 100 * time.Millisecond
	// CPU consumption is measured in 10ms /proc ticks. A small allowance above
	// the configured rate absorbs that granularity without turning the quota
	// into a hard scheduler.
	cpuSampleTolerance = 0.02
	maxCPUPause        = 2 * time.Second
)

// Task quotas are configured for the executor as a whole and shared by every
// command run for one task/session scope (scopeRoot). A value of zero disables
// that limit. Container-level pids/memory/cpu limits remain the hard ceiling.
type taskQuotaLimits struct {
	memoryBytes int64
	cpuCores    float64
	pids        int
}

func defaultTaskQuotaLimits() taskQuotaLimits {
	return taskQuotaLimits{
		memoryBytes: defaultTaskMemoryMB << 20,
		cpuCores:    defaultTaskCPUCores,
		pids:        defaultTaskPIDs,
	}
}

func taskQuotaLimitsFromEnv(getenv func(string) string) (taskQuotaLimits, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	limits := defaultTaskQuotaLimits()

	if raw := strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB")); raw != "" {
		mb, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || mb < 0 || mb > math.MaxInt64>>20 {
			return limits, fmt.Errorf("HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB must be a non-negative integer")
		}
		limits.memoryBytes = mb << 20
	}
	if raw := strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_TASK_CPU_CORES")); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1024 {
			return limits, fmt.Errorf("HEPHAESTUS_EXECUTOR_TASK_CPU_CORES must be between 0 and 1024")
		}
		limits.cpuCores = value
	}
	if raw := strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_TASK_PIDS")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > 1<<20 {
			return limits, fmt.Errorf("HEPHAESTUS_EXECUTOR_TASK_PIDS must be a non-negative integer")
		}
		limits.pids = value
	}
	return limits, nil
}

func (l taskQuotaLimits) enabled() bool {
	return l.memoryBytes > 0 || l.cpuCores > 0 || l.pids > 0
}

// processSignal is the small signal vocabulary the quota manager needs. The
// platform implementation maps it to SIGSTOP/SIGCONT/SIGKILL.
type processSignal int

const (
	processStop processSignal = iota
	processContinue
	processKill
)

type processSnapshot struct {
	PID           int
	PGID          int
	InstanceToken string
	TaskToken     string
	RunToken      string
	State         byte
	RSSBytes      int64
	CPUSeconds    float64
	Threads       int
}

type processSampler interface {
	Scan() ([]processSnapshot, error)
	Signal(pid int, signal processSignal) error
	KillGroup(pgid int) error
}

// quotaManager owns the per-task monitors. Task identity is the sandbox scope
// root, so concurrent workers for the same task share one CPU/memory/PID
// budget and separate tasks do not.
type quotaManager struct {
	limits   taskQuotaLimits
	sampler  processSampler
	stateDir string
	instance string
	interval time.Duration
	mu       sync.Mutex
	tasks    map[string]*taskQuota
	closed   bool
}

func newQuotaManager(limits taskQuotaLimits, sampler processSampler, stateDir, instance string) *quotaManager {
	if sampler == nil {
		sampler = newProcessSampler()
	}
	return &quotaManager{
		limits:   limits,
		sampler:  sampler,
		stateDir: stateDir,
		instance: instance,
		interval: quotaCheckInterval,
		tasks:    map[string]*taskQuota{},
	}
}

type taskQuota struct {
	manager *quotaManager
	scope   string
	token   string

	mu          sync.Mutex
	runs        map[*runQuota]struct{}
	stopping    bool
	stop        chan struct{}
	done        chan struct{}
	lastCPU     float64
	lastSample  time.Time
	stopped     bool
	resumeAt    time.Time
	stoppedPIDs map[int]struct{}
}

type runQuota struct {
	task     *taskQuota
	runToken string
	cancel   context.CancelFunc

	mu         sync.Mutex
	pgid       int
	reason     string
	finished   bool
	recordPath string
	record     runRecordData
}

func randomToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func (m *quotaManager) begin(scope string, cancel context.CancelFunc) *runQuota {
	if m == nil {
		return nil
	}
	if cancel == nil {
		cancel = func() {}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		cancel()
		return nil
	}
	runToken := randomToken()
	for {
		task := m.tasks[scope]
		if task == nil {
			monitor := m.limits.enabled()
			task = &taskQuota{
				manager: m,
				scope:   scope,
				token:   randomToken(),
				runs:    map[*runQuota]struct{}{},
				stop:    make(chan struct{}),
				done:    make(chan struct{}),
			}
			if !monitor {
				close(task.done)
			}
			m.tasks[scope] = task
			run := &runQuota{task: task, runToken: runToken, cancel: cancel}
			task.mu.Lock()
			task.runs[run] = struct{}{}
			task.mu.Unlock()
			if monitor {
				// Start only after the run is registered so the monitor never
				// observes a half-built task state.
				go task.monitor()
			}
			return run
		}
		task.mu.Lock()
		if task.stopping {
			// The last run is finishing; do not attach a new run to a task
			// whose monitor is shutting down.
			task.mu.Unlock()
			if m.tasks[scope] == task {
				delete(m.tasks, scope)
			}
			continue
		}
		run := &runQuota{task: task, runToken: runToken, cancel: cancel}
		task.runs[run] = struct{}{}
		task.mu.Unlock()
		return run
	}
}

func (m *quotaManager) close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	tasks := make([]*taskQuota, 0, len(m.tasks))
	for _, task := range m.tasks {
		tasks = append(tasks, task)
	}
	m.mu.Unlock()
	for _, task := range tasks {
		task.resumeStopped()
	}
}

func (m *quotaManager) removeTask(task *taskQuota) {
	m.mu.Lock()
	if current := m.tasks[task.scope]; current == task {
		delete(m.tasks, task.scope)
	}
	m.mu.Unlock()
}

// markers are attached to every command environment and are also written to
// the run journal so a restarted executor can identify leftover process trees.
func (r *runQuota) markers() []string {
	return []string{
		"HEPHAESTUS_EXECUTOR_INSTANCE=" + r.task.manager.instance,
		"HEPHAESTUS_EXECUTOR_TASK=" + r.task.token,
		"HEPHAESTUS_EXECUTOR_RUN=" + r.runToken,
	}
}

func (r *runQuota) recordTemp(tempDir string) error {
	if r == nil {
		return nil
	}
	m := r.task.manager
	if m.stateDir == "" {
		return nil
	}
	path := runRecordPath(m.stateDir, r.runToken)
	record := runRecordData{
		Token:    r.runToken,
		Instance: m.instance,
		Scope:    r.task.scope,
		TempDir:  tempDir,
	}
	if err := writeRunRecord(path, record); err != nil {
		return err
	}
	r.mu.Lock()
	r.recordPath = path
	r.record = record
	r.mu.Unlock()
	return nil
}

func (r *runQuota) setPGID(pid int) {
	if r == nil || pid <= 0 {
		return
	}
	r.mu.Lock()
	r.pgid = pid
	record := r.record
	path := r.recordPath
	r.mu.Unlock()
	if path == "" {
		return
	}
	record.PGID = pid
	if err := writeRunRecord(path, record); err != nil {
		log.Print("executor: unable to update run journal")
	}
}

func (r *runQuota) clearRecord() {
	if r == nil {
		return
	}
	r.mu.Lock()
	path := r.recordPath
	r.recordPath = ""
	r.mu.Unlock()
	if path == "" {
		return
	}
	if err := removeRunRecord(path); err != nil {
		log.Print("executor: unable to remove run journal entry")
	}
}

func (r *runQuota) fail(reason string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	if r.reason != "" {
		r.mu.Unlock()
		return false
	}
	r.reason = reason
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true
}

func (r *runQuota) failure() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reason
}

func (r *runQuota) finish() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.finished {
		r.mu.Unlock()
		return
	}
	r.finished = true
	r.mu.Unlock()
	r.task.removeRun(r)
}

func (t *taskQuota) removeRun(run *runQuota) {
	t.mu.Lock()
	if _, ok := t.runs[run]; !ok {
		t.mu.Unlock()
		return
	}
	delete(t.runs, run)
	last := len(t.runs) == 0
	if last && !t.stopping {
		t.stopping = true
		close(t.stop)
	}
	t.mu.Unlock()
	if last {
		<-t.done
		t.manager.removeTask(t)
	}
}

func (t *taskQuota) monitor() {
	defer close(t.done)
	ticker := time.NewTicker(t.manager.interval)
	defer ticker.Stop()
	for {
		select {
		case <-t.stop:
			t.resumeStopped()
			return
		case now := <-ticker.C:
			t.enforce(now)
		}
	}
}

func (t *taskQuota) enforce(now time.Time) {
	t.mu.Lock()
	if len(t.runs) == 0 || t.stopping {
		t.mu.Unlock()
		return
	}
	runs := make([]*runQuota, 0, len(t.runs))
	pgids := make(map[int]bool, len(t.runs))
	for run := range t.runs {
		runs = append(runs, run)
		run.mu.Lock()
		if run.pgid > 0 {
			pgids[run.pgid] = true
		}
		run.mu.Unlock()
	}
	token := t.token
	instance := t.manager.instance
	t.mu.Unlock()

	processes, err := t.manager.sampler.Scan()
	if err != nil {
		log.Print("executor: task quota process scan failed")
		return
	}
	matched := make([]processSnapshot, 0, len(processes))
	var rss int64
	var cpu float64
	var threads int
	for _, process := range processes {
		if process.PID <= 1 || process.State == 'Z' {
			continue
		}
		instanceMatch := process.InstanceToken == "" || process.InstanceToken == instance
		if !instanceMatch {
			continue
		}
		if process.TaskToken != token && (process.PGID <= 0 || !pgids[process.PGID]) {
			continue
		}
		matched = append(matched, process)
		rss += process.RSSBytes
		cpu += process.CPUSeconds
		threads += process.Threads
	}
	if len(matched) == 0 {
		return
	}
	limits := t.manager.limits
	if limits.memoryBytes > 0 && rss > limits.memoryBytes {
		t.failRuns(runs, matched, fmt.Sprintf("task memory quota exceeded (%d bytes)", limits.memoryBytes))
		return
	}
	if limits.pids > 0 && threads > limits.pids {
		t.failRuns(runs, matched, fmt.Sprintf("task process quota exceeded (%d threads)", limits.pids))
		return
	}
	if limits.cpuCores > 0 {
		t.enforceCPU(now, matched, cpu)
	}
}

func (t *taskQuota) failRuns(runs []*runQuota, processes []processSnapshot, reason string) {
	changed := false
	for _, run := range runs {
		if run.fail(reason) {
			changed = true
		}
	}
	pgids := map[int]bool{}
	for _, process := range processes {
		_ = t.manager.sampler.Signal(process.PID, processKill)
		if process.PGID > 1 {
			pgids[process.PGID] = true
		}
	}
	for pgid := range pgids {
		_ = t.manager.sampler.KillGroup(pgid)
	}
	if changed {
		log.Printf("executor: %s", reason)
	}
}

func (t *taskQuota) enforceCPU(now time.Time, processes []processSnapshot, cpu float64) {
	var signals []int
	t.mu.Lock()
	if t.stopping {
		t.mu.Unlock()
		return
	}
	if t.stopped {
		if t.stoppedPIDs == nil {
			t.stoppedPIDs = map[int]struct{}{}
		}
		for _, process := range processes {
			if _, ok := t.stoppedPIDs[process.PID]; !ok {
				t.stoppedPIDs[process.PID] = struct{}{}
				signals = append(signals, process.PID)
			}
		}
		if now.Before(t.resumeAt) {
			t.mu.Unlock()
			for _, pid := range signals {
				_ = t.manager.sampler.Signal(pid, processStop)
			}
			return
		}
		t.stopped = false
		t.stoppedPIDs = nil
		t.lastCPU = cpu
		t.lastSample = now
		resume := make([]int, 0, len(processes))
		for _, process := range processes {
			resume = append(resume, process.PID)
		}
		t.mu.Unlock()
		for _, pid := range resume {
			_ = t.manager.sampler.Signal(pid, processContinue)
		}
		return
	}
	if t.lastSample.IsZero() {
		t.lastCPU = cpu
		t.lastSample = now
		t.mu.Unlock()
		return
	}
	elapsed := now.Sub(t.lastSample).Seconds()
	if elapsed <= 0 {
		t.mu.Unlock()
		return
	}
	delta := cpu - t.lastCPU
	if delta < 0 {
		delta = 0
	}
	allowed := t.manager.limits.cpuCores*elapsed + cpuSampleTolerance
	if delta <= allowed {
		t.lastCPU = cpu
		t.lastSample = now
		t.mu.Unlock()
		return
	}
	over := delta - allowed
	pause := time.Duration(over / t.manager.limits.cpuCores * float64(time.Second))
	if pause > maxCPUPause {
		pause = maxCPUPause
	}
	if pause <= 0 {
		pause = t.manager.interval
	}
	t.stopped = true
	t.stoppedPIDs = make(map[int]struct{}, len(processes))
	for _, process := range processes {
		t.stoppedPIDs[process.PID] = struct{}{}
		signals = append(signals, process.PID)
	}
	t.resumeAt = now.Add(pause)
	// The baseline is deliberately set at the planned resume time: the pause
	// repays the CPU overage and the task resumes with a fresh budget.
	t.lastCPU = cpu
	t.lastSample = t.resumeAt
	t.mu.Unlock()
	for _, pid := range signals {
		_ = t.manager.sampler.Signal(pid, processStop)
	}
}

func (t *taskQuota) resumeStopped() {
	t.mu.Lock()
	if !t.stopped {
		t.mu.Unlock()
		return
	}
	pids := make([]int, 0, len(t.stoppedPIDs))
	for pid := range t.stoppedPIDs {
		pids = append(pids, pid)
	}
	t.stopped = false
	t.stoppedPIDs = nil
	t.mu.Unlock()
	for _, pid := range pids {
		_ = t.manager.sampler.Signal(pid, processContinue)
	}
}
