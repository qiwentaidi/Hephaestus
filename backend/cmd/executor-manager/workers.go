package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"hephaestus-backend/pkg/socketauth"
	"hephaestus-backend/pkg/workspace"
)

var (
	errWorkerLimit      = errors.New("executor worker capacity exhausted")
	errManagerClose     = errors.New("executor manager is shutting down")
	errWorkerStart      = errors.New("executor worker failed to start")
	errWorkerCredential = errors.New("executor worker credential unavailable")
)

type deployment struct {
	image       string
	network     string
	owner       string
	workMount   containerMount
	socketMount containerMount
}

type workerManager struct {
	cfg    config
	dep    deployment
	docker dockerOps

	mu         sync.Mutex
	workers    map[string]*workerEntry
	keyLocks   map[string]*sync.Mutex
	pending    int
	closed     bool
	reaperStop context.CancelFunc
	reaperDone chan struct{}
}

type workerEntry struct {
	key       string
	scope     string
	container string
	socketDir string
	socket    string
	client    *http.Client
	transport *http.Transport
	active    int
	lastUsed  time.Time
}

func newWorkerManager(cfg config, dep deployment, docker dockerOps) *workerManager {
	return &workerManager{
		cfg:      cfg,
		dep:      dep,
		docker:   docker,
		workers:  map[string]*workerEntry{},
		keyLocks: map[string]*sync.Mutex{},
	}
}

func newWorkerKey(owner, scope string) string {
	sum := sha256.Sum256([]byte(owner + "\x00" + scope))
	return hex.EncodeToString(sum[:16])
}

func validWorkerKey(key string) bool {
	return len(key) == 32 && strings.Trim(key, "0123456789abcdef") == ""
}

func deploymentOwner(work, socket containerMount) string {
	identity := func(mount containerMount) string {
		if mount.Type == "volume" {
			return "volume:" + mount.Name
		}
		return "bind:" + mount.Source
	}
	sum := sha256.Sum256([]byte(identity(work) + "\x00" + identity(socket)))
	return hex.EncodeToString(sum[:8])
}

func newWorkerHTTPClient(socket string) (*http.Client, *http.Transport) {
	transport := &http.Transport{
		MaxResponseHeaderBytes: 64 << 10,
		IdleConnTimeout:        30 * time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, transport
}

// recover removes workers left by a previous manager instance before the new
// instance starts accepting commands. Worker containers carry the deployment
// owner label, so only this deployment's leftovers are touched.
func (m *workerManager) recover(ctx context.Context) error {
	containers, err := m.docker.ListWorkers(ctx, m.dep.owner)
	if err != nil {
		return err
	}
	var problems []error
	for _, container := range containers {
		if err := m.docker.Remove(ctx, container); err != nil {
			problems = append(problems, err)
		}
	}
	if err := os.MkdirAll(m.cfg.workerSocketDir, 0o700); err != nil {
		problems = append(problems, err)
	} else {
		entries, err := os.ReadDir(m.cfg.workerSocketDir)
		if err != nil {
			problems = append(problems, err)
		} else {
			for _, entry := range entries {
				if !validWorkerKey(entry.Name()) {
					continue
				}
				if err := os.RemoveAll(filepath.Join(m.cfg.workerSocketDir, entry.Name())); err != nil {
					problems = append(problems, err)
				}
			}
		}
	}
	return errors.Join(problems...)
}

func (m *workerManager) startReaper() {
	m.mu.Lock()
	if m.reaperStop != nil || m.closed {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.reaperStop = cancel
	m.reaperDone = make(chan struct{})
	m.mu.Unlock()
	go func() {
		defer close(m.reaperDone)
		interval := m.cfg.idleTimeout / 4
		if interval < time.Second {
			interval = time.Second
		}
		if interval > time.Minute {
			interval = time.Minute
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.reapIdle()
			}
		}
	}()
}

func (m *workerManager) reapIdle() {
	m.mu.Lock()
	keys := make([]string, 0, len(m.workers))
	for key := range m.workers {
		keys = append(keys, key)
	}
	m.mu.Unlock()
	for _, key := range keys {
		lock := m.keyLock(key)
		lock.Lock()
		m.mu.Lock()
		entry := m.workers[key]
		remove := entry != nil && entry.active == 0 && time.Since(entry.lastUsed) >= m.cfg.idleTimeout
		if remove {
			delete(m.workers, key)
		}
		m.mu.Unlock()
		if remove {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := m.destroyEntry(ctx, entry); err != nil {
				log.Printf("executor-manager: remove idle worker: %v", err)
			}
			cancel()
		}
		lock.Unlock()
	}
}

func (m *workerManager) keyLock(key string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock := m.keyLocks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		m.keyLocks[key] = lock
	}
	return lock
}

func (m *workerManager) acquire(ctx context.Context, scope string) (*workerEntry, error) {
	key := newWorkerKey(m.dep.owner, scope)
	lock := m.keyLock(key)
	lock.Lock()
	defer lock.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errManagerClose
	}
	if entry := m.workers[key]; entry != nil {
		m.mu.Unlock()
		return entry, nil
	}
	if len(m.workers)+m.pending >= m.cfg.maxWorkers {
		m.mu.Unlock()
		return nil, errWorkerLimit
	}
	m.pending++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.pending--
		m.mu.Unlock()
	}()

	entry, err := m.createWorker(ctx, key, scope)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", errWorkerStart, err)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = m.destroyEntry(cleanupCtx, entry)
		cancel()
		return nil, errManagerClose
	}
	m.workers[key] = entry
	m.mu.Unlock()
	return entry, nil
}

func (m *workerManager) createWorker(ctx context.Context, key, scope string) (*workerEntry, error) {
	startCtx, cancel := context.WithTimeout(ctx, m.cfg.startTimeout)
	defer cancel()
	socketDir := filepath.Join(m.cfg.workerSocketDir, key)
	if err := os.RemoveAll(socketDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(socketDir, 0o700); err != nil {
		return nil, err
	}
	container := "heph-exec-worker-" + key
	args, err := m.workerRunArgs(key, container, scope)
	if err != nil {
		_ = os.RemoveAll(socketDir)
		return nil, err
	}
	if _, err := m.docker.Run(startCtx, args); err != nil {
		_ = os.RemoveAll(socketDir)
		return nil, err
	}
	socket := filepath.Join(socketDir, "executor.sock")
	client, transport := newWorkerHTTPClient(socket)
	fail := func(startErr error) (*workerEntry, error) {
		if logs := m.docker.Logs(context.Background(), container); logs != "" {
			log.Printf("executor-manager: worker %s logs: %s", key, logs)
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		removeErr := m.docker.Remove(cleanupCtx, container)
		cleanupCancel()
		transport.CloseIdleConnections()
		dirErr := os.RemoveAll(socketDir)
		return nil, errors.Join(startErr, removeErr, dirErr)
	}
	if err := m.waitWorkerReady(startCtx, container, client); err != nil {
		return fail(err)
	}
	return &workerEntry{
		key:       key,
		scope:     scope,
		container: container,
		socketDir: socketDir,
		socket:    socket,
		client:    client,
		transport: transport,
		lastUsed:  time.Now(),
	}, nil
}

func (m *workerManager) waitWorkerReady(ctx context.Context, container string, client *http.Client) error {
	deadline := time.Now().Add(m.cfg.startTimeout)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	lastRunningCheck := time.Time{}
	for {
		if workerHealthy(ctx, client) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Since(lastRunningCheck) >= 500*time.Millisecond {
			lastRunningCheck = time.Now()
			running, err := m.docker.Running(ctx, container)
			if err != nil {
				return err
			}
			if !running {
				return fmt.Errorf("executor worker exited during startup")
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("executor worker did not become ready")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func workerHealthy(ctx context.Context, client *http.Client) bool {
	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://unix/healthz", nil)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func (m *workerManager) workSubpath(scope string) (string, error) {
	rel, err := filepath.Rel(filepath.Clean(m.cfg.workMount), filepath.Clean(scope))
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", fmt.Errorf("task scope is outside the work mount")
	}
	slash := filepath.ToSlash(rel)
	switch slash {
	case "ai-pentest", "ai-pentest/tasks", "ai-pentest/sessions":
		return "", fmt.Errorf("task scope must identify one task or session")
	}
	info, err := os.Stat(scope)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("task scope is unavailable")
	}
	resolved, err := filepath.EvalSymlinks(scope)
	if err != nil || resolved != filepath.Clean(scope) {
		return "", fmt.Errorf("task scope is redirected")
	}
	return slash, nil
}

func (m *workerManager) workerRunArgs(key, container, scope string) ([]string, error) {
	subpath, err := m.workSubpath(scope)
	if err != nil {
		return nil, err
	}
	// Mount only this task/session scope from the shared work volume, at the
	// same absolute path the backend uses. The worker container (including its
	// executor server process) then cannot see sibling tasks or the data root.
	workMount, err := m.dep.workMount.mountArg(scope, subpath)
	if err != nil {
		return nil, err
	}
	socketMount, err := m.dep.socketMount.mountArg("/run/executor", key)
	if err != nil {
		return nil, err
	}
	args := []string{
		"run", "-d", "--rm", "--pull=never",
		"--name", container,
		"--label", workerContainerLabel,
		"--label", workerOwnerLabel + m.dep.owner,
		"--label", workerScopeLabel + key,
		"--network", m.dep.network,
		"--read-only",
		"--cap-drop=ALL",
		"--cap-add=NET_RAW",
		"--security-opt=no-new-privileges:true",
		"--init",
		"--ulimit", "core=0",
		"--ulimit", "nofile=4096",
		"--shm-size", "256m",
		"--tmpfs", "/tmp:size=512m,nosuid,nodev",
		"--tmpfs", "/run:size=16m,noexec,nosuid,nodev",
		"--mount", workMount,
		"--mount", socketMount,
	}
	if m.cfg.memoryMB > 0 {
		limit := strconv.FormatInt(m.cfg.memoryMB, 10) + "m"
		args = append(args, "--memory", limit, "--memory-swap", limit)
	}
	if m.cfg.cpuCores > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(m.cfg.cpuCores, 'f', -1, 64))
	}
	if m.cfg.pids > 0 {
		args = append(args, "--pids-limit", strconv.Itoa(m.cfg.pids))
	}
	args = append(args,
		"--env", "HEPHAESTUS_EXECUTOR_AUTH="+socketauth.Mode,
		"--env", "HEPHAESTUS_EXECUTOR_SOCKET=/run/executor/executor.sock",
		"--env", "HEPHAESTUS_EXECUTOR_ROOT="+scope,
		"--env", "HEPHAESTUS_EXECUTOR_SINGLE_SCOPE=1",
		// The worker container's hard Docker limits are the task quota. The
		// shared executor's /proc monitor is disabled here to avoid double
		// accounting and CPU throttling on top of CFS limits.
		"--env", "HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB=0",
		"--env", "HEPHAESTUS_EXECUTOR_TASK_CPU_CORES=0",
		"--env", "HEPHAESTUS_EXECUTOR_TASK_PIDS=0",
		m.dep.image,
	)
	return args, nil
}

func (m *workerManager) destroyEntry(ctx context.Context, entry *workerEntry) error {
	if entry == nil {
		return nil
	}
	if entry.transport != nil {
		entry.transport.CloseIdleConnections()
	}
	var problems []error
	if err := m.docker.Remove(ctx, entry.container); err != nil {
		problems = append(problems, err)
	}
	if err := os.RemoveAll(entry.socketDir); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

func (m *workerManager) invalidate(ctx context.Context, entry *workerEntry) {
	lock := m.keyLock(entry.key)
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	if m.workers[entry.key] == entry {
		delete(m.workers, entry.key)
	}
	m.mu.Unlock()
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := m.destroyEntry(cleanupCtx, entry); err != nil {
		log.Printf("executor-manager: remove failed worker: %v", err)
	}
	cancel()
}

func (m *workerManager) forward(ctx context.Context, scope string, body []byte) (*http.Response, func(), error) {
	entry, err := m.acquire(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	entry.active++
	entry.lastUsed = time.Now()
	m.mu.Unlock()
	release := func() {
		m.mu.Lock()
		entry.active--
		entry.lastUsed = time.Now()
		m.mu.Unlock()
	}
	token, err := socketauth.Read(entry.socket)
	if err != nil {
		release()
		m.invalidate(ctx, entry)
		return nil, nil, fmt.Errorf("%w: %v", errWorkerCredential, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/v1/runs", bytes.NewReader(body))
	if err != nil {
		release()
		return nil, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := entry.client.Do(request)
	if err != nil {
		release()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		m.invalidate(ctx, entry)
		return nil, nil, fmt.Errorf("executor worker unavailable: %v", err)
	}
	return response, release, nil
}

func (m *workerManager) close(ctx context.Context) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	cancelReaper := m.reaperStop
	reaperDone := m.reaperDone
	m.mu.Unlock()
	if cancelReaper != nil {
		cancelReaper()
		<-reaperDone
	}
	m.mu.Lock()
	keys := make([]string, 0, len(m.workers))
	for key := range m.workers {
		keys = append(keys, key)
	}
	m.mu.Unlock()
	var problems []error
	for _, key := range keys {
		lock := m.keyLock(key)
		lock.Lock()
		m.mu.Lock()
		entry := m.workers[key]
		if entry != nil {
			delete(m.workers, key)
		}
		m.mu.Unlock()
		if entry != nil {
			if err := m.destroyEntry(ctx, entry); err != nil {
				problems = append(problems, err)
			}
		}
		lock.Unlock()
	}
	return errors.Join(problems...)
}

func requestScope(body []byte) (string, error) {
	var envelope struct {
		Workdir   string `json:"workdir"`
		ScopeRoot string `json:"scope_root"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", fmt.Errorf("invalid request")
	}
	scope := strings.TrimSpace(envelope.ScopeRoot)
	if scope == "" {
		scope = workspace.ScopeRoot(strings.TrimSpace(envelope.Workdir))
	}
	if scope == "" || !filepath.IsAbs(scope) {
		return "", fmt.Errorf("a task scope is required")
	}
	return filepath.Clean(scope), nil
}

func (m *workerManager) handleRuns(w http.ResponseWriter, r *http.Request, token string) {
	if !authorizedRequest(r, token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	scope, err := requestScope(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	response, release, err := m.forward(r.Context(), scope, body)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return
		}
		log.Printf("executor-manager: %v", err)
		writeWorkerFailure(w, err)
		return
	}
	defer release()
	defer response.Body.Close()
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

// writeWorkerFailure keeps the 503 body machine-readable so the control plane
// can distinguish capacity pressure from startup, credential or shutdown
// failures. The message is fixed per code; underlying Docker and socket errors
// stay in the manager log.
func writeWorkerFailure(w http.ResponseWriter, err error) {
	code, message := "worker_unavailable", "executor worker unavailable"
	switch {
	case errors.Is(err, errWorkerLimit):
		code, message = "worker_capacity", "executor worker capacity exhausted"
	case errors.Is(err, errManagerClose):
		code, message = "manager_shutting_down", "executor manager is shutting down"
	case errors.Is(err, errWorkerStart):
		code, message = "worker_start_failed", "executor worker failed to start"
	case errors.Is(err, errWorkerCredential):
		code, message = "worker_credential_unavailable", "executor worker credential unavailable"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}{Code: code, Message: message})
}

func authorizedRequest(r *http.Request, token string) bool {
	headers := r.Header.Values("Authorization")
	if token == "" || len(headers) != 1 {
		return false
	}
	got, ok := strings.CutPrefix(headers[0], "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}
