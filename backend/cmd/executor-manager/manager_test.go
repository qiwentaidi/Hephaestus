package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"hephaestus-backend/pkg/socketauth"
)

type fakeDocker struct {
	mu            sync.Mutex
	mounts        []containerMount
	networks      []string
	imageErr      error
	runErr        error
	runs          [][]string
	removed       []string
	running       map[string]bool
	workerList    []string
	logs          string
	inspectCalled int
}

func (f *fakeDocker) InspectMounts(_ context.Context, _ string) ([]containerMount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectCalled++
	return append([]containerMount(nil), f.mounts...), nil
}
func (f *fakeDocker) NetworkNames(_ context.Context, _ string) ([]string, error) {
	return append([]string(nil), f.networks...), nil
}
func (f *fakeDocker) ImageID(_ context.Context, _ string) (string, error) {
	if f.imageErr != nil {
		return "", f.imageErr
	}
	return "sha256:image", nil
}
func (f *fakeDocker) Run(_ context.Context, args []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, append([]string(nil), args...))
	if f.runErr != nil {
		return "", f.runErr
	}
	return "container-id", nil
}
func (f *fakeDocker) Running(_ context.Context, container string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running[container], nil
}
func (f *fakeDocker) Remove(_ context.Context, container string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, container)
	delete(f.running, container)
	return nil
}
func (f *fakeDocker) ListWorkers(_ context.Context, _ string) ([]string, error) {
	return append([]string(nil), f.workerList...), nil
}
func (f *fakeDocker) Logs(_ context.Context, _ string) string { return f.logs }

func shortTempDir(t *testing.T, prefix string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir()
	}
	dir, err := os.MkdirTemp("/tmp", prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

func testConfig(t *testing.T) config {
	t.Helper()
	return config{
		socket:          filepath.Join(t.TempDir(), "executor.sock"),
		dockerSocket:    "/var/run/docker.sock",
		image:           "worker-image:test",
		workMount:       "/work",
		workerSocketDir: shortTempDir(t, "heph-workers-"),
		memoryMB:        512,
		cpuCores:        1,
		pids:            64,
		maxWorkers:      2,
		idleTimeout:     time.Hour,
		startTimeout:    5 * time.Second,
	}
}

func testDeployment() deployment {
	return deployment{
		image:       "worker-image:test",
		network:     "hephaestus-executor-egress",
		owner:       "owner-token",
		workMount:   containerMount{Type: "volume", Name: "heph-work", Destination: "/work"},
		socketMount: containerMount{Type: "volume", Name: "heph-worker-sock", Destination: "/run/workers"},
	}
}

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	values := map[string]string{
		"HEPHAESTUS_EXECUTOR_AUTH":   socketauth.Mode,
		"HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock",
	}
	cfg, err := loadConfig(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.image != defaultImage || cfg.memoryMB != 512 || cfg.cpuCores != 1 || cfg.pids != 64 ||
		cfg.maxWorkers != 16 || cfg.idleTimeout != 30*time.Minute || cfg.startTimeout != 20*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.workMount != "/work" || cfg.workerSocketDir != "/run/workers" {
		t.Fatalf("unexpected mount defaults: %+v", cfg)
	}
	if cfg.socketUID != -1 || cfg.socketGID != -1 {
		t.Fatalf("socket ownership must be opt-in: %+v", cfg)
	}

	for _, tc := range []map[string]string{
		{"HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock"}, // missing auth
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "relative.sock"},
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock", "HEPHAESTUS_EXECUTOR_WORK_MOUNT": "/"},
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock", "HEPHAESTUS_EXECUTOR_WORKER_SOCKET_DIR": "/work/workers"},
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock", "HEPHAESTUS_EXECUTOR_WORKER_MEMORY_MB": "-1"},
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock", "HEPHAESTUS_EXECUTOR_WORKER_MAX": "0"},
		{"HEPHAESTUS_EXECUTOR_AUTH": socketauth.Mode, "HEPHAESTUS_EXECUTOR_SOCKET": "/run/executor/executor.sock", "HEPHAESTUS_EXECUTOR_SOCKET_UID": "1000"},
	} {
		if _, err := loadConfig(func(key string) string { return tc[key] }); err == nil {
			t.Fatalf("accepted invalid config %v", tc)
		}
	}

	values["HEPHAESTUS_EXECUTOR_SOCKET_UID"] = "1000"
	values["HEPHAESTUS_EXECUTOR_SOCKET_GID"] = "1001"
	if cfg, err := loadConfig(func(key string) string { return values[key] }); err != nil {
		t.Fatal(err)
	} else if cfg.socketUID != 1000 || cfg.socketGID != 1001 {
		t.Fatalf("socket ownership was not loaded: %+v", cfg)
	}
}

func TestChownPublishedSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket ownership is not available on Windows")
	}
	dir := t.TempDir()
	socket := filepath.Join(dir, "executor.sock")
	session := socket + ".session"
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(session, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t)
	cfg.socket = socket
	cfg.socketUID = os.Getuid()
	cfg.socketGID = os.Getgid()
	if err := chownPublishedSocket(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.socketUID = -1
	if err := chownPublishedSocket(cfg); err != nil {
		t.Fatalf("unset owner should be a no-op: %v", err)
	}
}

func TestDiscoverDeploymentFindsMountsAndNetwork(t *testing.T) {
	cfg := testConfig(t)
	cfg.workerSocketDir = "/run/workers"
	cfg.selfID = "manager-container"
	docker := &fakeDocker{
		mounts: []containerMount{
			{Type: "bind", Destination: "/etc/hosts", Source: "/etc/hosts"},
			{Type: "volume", Name: "stack_work", Destination: "/work"},
			{Type: "volume", Name: "stack_worker_sock", Destination: "/run/workers"},
		},
		networks: []string{"stack_executor-egress"},
	}
	dep, err := discoverDeployment(context.Background(), cfg, docker)
	if err != nil {
		t.Fatal(err)
	}
	if dep.image != cfg.image || dep.network != "stack_executor-egress" {
		t.Fatalf("unexpected deployment: %+v", dep)
	}
	if dep.workMount.Name != "stack_work" || dep.socketMount.Name != "stack_worker_sock" {
		t.Fatalf("unexpected mounts: %+v", dep)
	}
	if dep.owner == "" {
		t.Fatal("missing owner token")
	}
	if dep.owner == deploymentOwner(
		containerMount{Type: "volume", Name: "other_work"},
		containerMount{Type: "volume", Name: "stack_worker_sock"},
	) {
		t.Fatal("owner token does not distinguish work volumes")
	}
	if docker.inspectCalled != 1 {
		t.Fatalf("inspect called %d times", docker.inspectCalled)
	}

	docker.networks = []string{"a", "b"}
	if _, err := discoverDeployment(context.Background(), cfg, docker); err == nil {
		t.Fatal("accepted ambiguous executor networks")
	}

	cfg.workVolume = "explicit_work"
	cfg.workerSocketVolume = "explicit_sock"
	cfg.network = "explicit_net"
	docker.inspectCalled = 0
	docker.networks = nil
	dep, err = discoverDeployment(context.Background(), cfg, docker)
	if err != nil {
		t.Fatal(err)
	}
	if docker.inspectCalled != 0 || dep.network != "explicit_net" || dep.workMount.Name != "explicit_work" {
		t.Fatalf("overrides not honored: inspect=%d dep=%+v", docker.inspectCalled, dep)
	}
}

func TestWorkerRunArgsEnforceWorkerBoundary(t *testing.T) {
	cfg := testConfig(t)
	workDir := shortTempDir(t, "heph-work-")
	scope := filepath.Join(workDir, "task")
	if err := os.MkdirAll(scope, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg.workMount = workDir
	dep := testDeployment()
	manager := newWorkerManager(cfg, dep, &fakeDocker{})
	key := strings.Repeat("a", 32)
	args, err := manager.workerRunArgs(key, "worker-name", scope)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, "\n")
	for _, want := range []string{
		"--read-only", "--cap-drop=ALL", "--cap-add=NET_RAW", "--security-opt=no-new-privileges:true",
		"--init", "--pids-limit", "64", "--memory", "512m", "--memory-swap", "512m", "--cpus", "1",
		"--network", dep.network,
		"type=volume,src=heph-work,dst=" + scope + ",volume-subpath=task",
		"type=volume,src=heph-worker-sock,dst=/run/executor,volume-subpath=" + key,
		"HEPHAESTUS_EXECUTOR_AUTH=" + socketauth.Mode,
		"HEPHAESTUS_EXECUTOR_SOCKET=/run/executor/executor.sock",
		"HEPHAESTUS_EXECUTOR_ROOT=" + scope,
		"HEPHAESTUS_EXECUTOR_SINGLE_SCOPE=1",
		"HEPHAESTUS_EXECUTOR_TASK_MEMORY_MB=0",
		"HEPHAESTUS_EXECUTOR_TASK_CPU_CORES=0",
		"HEPHAESTUS_EXECUTOR_TASK_PIDS=0",
		workerContainerLabel, workerOwnerLabel + dep.owner, workerScopeLabel + key,
		dep.image,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("worker arguments missing %q:\n%s", want, joined)
		}
	}
	for _, forbidden := range []string{"docker.sock", "/var/run", "HEPHAESTUS_DB_", "HEPHAESTUS_JWT", "HEPHAESTUS_CONFIG"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("worker arguments contain forbidden %q", forbidden)
		}
	}
	if args[len(args)-1] != dep.image {
		t.Fatalf("image is not the final argument: %q", args[len(args)-1])
	}
}

func TestWorkSubpathRejectsSharedAndRedirectedScopes(t *testing.T) {
	cfg := testConfig(t)
	workDir := shortTempDir(t, "heph-work-")
	cfg.workMount = workDir
	manager := newWorkerManager(cfg, testDeployment(), &fakeDocker{})
	task := filepath.Join(workDir, "ai-pentest", "tasks", "7")
	if err := os.MkdirAll(task, 0o700); err != nil {
		t.Fatal(err)
	}
	subpath, err := manager.workSubpath(task)
	if err != nil || subpath != "ai-pentest/tasks/7" {
		t.Fatalf("task subpath = %q, %v", subpath, err)
	}
	for _, shared := range []string{workDir, filepath.Join(workDir, "ai-pentest"), filepath.Join(workDir, "ai-pentest", "tasks")} {
		if _, err := manager.workSubpath(shared); err == nil {
			t.Fatalf("accepted shared scope %s", shared)
		}
	}
	outside := shortTempDir(t, "heph-outside-")
	if _, err := manager.workSubpath(outside); err == nil {
		t.Fatal("accepted scope outside work mount")
	}
	alias := filepath.Join(workDir, "ai-pentest", "tasks", "alias")
	if err := os.Symlink(task, alias); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if _, err := manager.workSubpath(alias); err == nil {
		t.Fatal("accepted redirected task scope")
	}
	if _, err := manager.workSubpath(filepath.Join(workDir, "missing")); err == nil {
		t.Fatal("accepted missing task scope")
	}
}

func TestContainerMountArguments(t *testing.T) {
	volume := containerMount{Type: "volume", Name: "vol"}
	arg, err := volume.mountArg("/run/executor", "abc")
	if err != nil || arg != "type=volume,src=vol,dst=/run/executor,volume-subpath=abc" {
		t.Fatalf("volume arg = %q, %v", arg, err)
	}
	arg, err = volume.mountArg("/work/ai-pentest/tasks/1", "ai-pentest/tasks/1")
	if err != nil || arg != "type=volume,src=vol,dst=/work/ai-pentest/tasks/1,volume-subpath=ai-pentest/tasks/1" {
		t.Fatalf("nested volume arg = %q, %v", arg, err)
	}
	for _, bad := range []string{"../outside", "/absolute", "a,b"} {
		if _, err := volume.mountArg("/x", bad); err == nil {
			t.Fatalf("accepted invalid volume subpath %q", bad)
		}
	}
	bind := containerMount{Type: "bind", Source: "/host/workers"}
	arg, err = bind.mountArg("/run/executor", "abc")
	if err != nil || arg != "type=bind,src=/host/workers/abc,dst=/run/executor" {
		t.Fatalf("bind arg = %q, %v", arg, err)
	}
	for _, bad := range []containerMount{{Type: "tmpfs"}, {Type: "volume"}, {Type: "bind"}, {Type: "volume", Name: "a,b"}} {
		if _, err := bad.mountArg("/x", "sub"); err == nil {
			t.Fatalf("accepted invalid mount %+v", bad)
		}
	}
}

func TestRequestScope(t *testing.T) {
	scope, err := requestScope([]byte(`{"workdir":"/work/ai-pentest/tasks/7/i3","scope_root":"/work/ai-pentest/tasks/7"}`))
	if err != nil || scope != "/work/ai-pentest/tasks/7" {
		t.Fatalf("scope = %q, %v", scope, err)
	}
	scope, err = requestScope([]byte(`{"workdir":"/work/ai-pentest/tasks/7/i3"}`))
	if err != nil || scope != "/work/ai-pentest/tasks/7" {
		t.Fatalf("fallback scope = %q, %v", scope, err)
	}
	for _, body := range []string{`{`, `{"workdir":"relative"}`, `{"workdir":""}`, `{"scope_root":"relative"}`} {
		if _, err := requestScope([]byte(body)); err == nil {
			t.Fatalf("accepted invalid request %s", body)
		}
	}
}

func startTestWorker(t *testing.T, socket string, responseJSON string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	token, err := socketauth.Publish(socket)
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /v1/runs", func(w http.ResponseWriter, r *http.Request) {
		if !authorizedRequest(r, token) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"scope_root":"/work/tasks/A"`) {
			http.Error(w, "unexpected body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseJSON)
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})
	return token
}

func TestProxyForwardsRequestToTaskWorker(t *testing.T) {
	cfg := testConfig(t)
	dep := testDeployment()
	scope := "/work/tasks/A"
	key := newWorkerKey(dep.owner, scope)
	socketDir := filepath.Join(cfg.workerSocketDir, key)
	socket := filepath.Join(socketDir, "executor.sock")
	startTestWorker(t, socket, `{"exit_code":0,"stdout":"worker-ok","stderr":""}`)
	client, transport := newWorkerHTTPClient(socket)
	manager := newWorkerManager(cfg, dep, &fakeDocker{})
	manager.workers[key] = &workerEntry{
		key: key, scope: scope, container: "worker", socketDir: socketDir,
		socket: socket, client: client, transport: transport, lastUsed: time.Now(),
	}
	body := `{"command":"id","workdir":"/work/tasks/A","scope_root":"/work/tasks/A","timeout_ms":1000}`
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer backend-token")
	response := httptest.NewRecorder()
	manager.handleRuns(response, request, "backend-token")
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var result struct {
		ExitCode int    `json:"exit_code"`
		Stdout   string `json:"stdout"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.Stdout != "worker-ok" {
		t.Fatalf("unexpected result: %+v", result)
	}
	manager.mu.Lock()
	entry := manager.workers[key]
	manager.mu.Unlock()
	if entry.active != 0 {
		t.Fatalf("active requests = %d", entry.active)
	}
}

func TestProxyRejectsUnauthorizedAndInvalidScope(t *testing.T) {
	cfg := testConfig(t)
	manager := newWorkerManager(cfg, testDeployment(), &fakeDocker{})
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"workdir":"/work/tasks/A"}`))
	response := httptest.NewRecorder()
	manager.handleRuns(response, request, "backend-token")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status %d", response.Code)
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"workdir":"relative"}`))
	request.Header.Set("Authorization", "Bearer backend-token")
	response = httptest.NewRecorder()
	manager.handleRuns(response, request, "backend-token")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid scope status %d", response.Code)
	}
}

func TestAcquireRespectsWorkerCapacity(t *testing.T) {
	cfg := testConfig(t)
	cfg.maxWorkers = 1
	dep := testDeployment()
	manager := newWorkerManager(cfg, dep, &fakeDocker{})
	manager.workers[newWorkerKey(dep.owner, "/work/tasks/A")] = &workerEntry{key: "existing"}
	if _, err := manager.acquire(context.Background(), "/work/tasks/B"); !errorsIs(err, errWorkerLimit) {
		t.Fatalf("capacity error = %v", err)
	}
}

func TestProxyReturnsCoded503ForWorkerCapacity(t *testing.T) {
	cfg := testConfig(t)
	cfg.maxWorkers = 1
	dep := testDeployment()
	manager := newWorkerManager(cfg, dep, &fakeDocker{})
	manager.workers[newWorkerKey(dep.owner, "/work/tasks/A")] = &workerEntry{key: "existing"}
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"command":"id","workdir":"/work/tasks/B","scope_root":"/work/tasks/B"}`))
	request.Header.Set("Authorization", "Bearer backend-token")
	response := httptest.NewRecorder()
	manager.handleRuns(response, request, "backend-token")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", response.Code)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("503 body is not JSON: %v: %s", err, response.Body.String())
	}
	if body.Code != "worker_capacity" || !strings.Contains(body.Message, "capacity") {
		t.Fatalf("unexpected 503 body: %+v", body)
	}
}

func TestProxyReturnsCoded503WhileShuttingDown(t *testing.T) {
	cfg := testConfig(t)
	dep := testDeployment()
	manager := newWorkerManager(cfg, dep, &fakeDocker{})
	manager.closed = true
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"command":"id","workdir":"/work/tasks/B","scope_root":"/work/tasks/B"}`))
	request.Header.Set("Authorization", "Bearer backend-token")
	response := httptest.NewRecorder()
	manager.handleRuns(response, request, "backend-token")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", response.Code)
	}
	if !strings.Contains(response.Body.String(), `"manager_shutting_down"`) {
		t.Fatalf("unexpected 503 body: %s", response.Body.String())
	}
}

func TestWorkerFailureClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{name: "capacity", err: errWorkerLimit, code: "worker_capacity"},
		{name: "shutdown", err: errManagerClose, code: "manager_shutting_down"},
		{name: "start", err: errors.Join(errWorkerStart, errors.New("docker unavailable")), code: "worker_start_failed"},
		{name: "credential", err: errors.Join(errWorkerCredential, errors.New("permission denied")), code: "worker_credential_unavailable"},
		{name: "unknown", err: errors.New("private implementation detail"), code: "worker_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			writeWorkerFailure(response, tc.err)
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf("status %d, want 503", response.Code)
			}
			var body struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("body is not JSON: %v: %s", err, response.Body.String())
			}
			if body.Code != tc.code || body.Message == "" {
				t.Fatalf("unexpected 503 body: %+v", body)
			}
			if strings.Contains(response.Body.String(), "docker unavailable") || strings.Contains(response.Body.String(), "permission denied") || strings.Contains(response.Body.String(), "private implementation detail") {
				t.Fatalf("503 body leaked internal error: %s", response.Body.String())
			}
		})
	}
}

func errorsIs(err, target error) bool {
	return err != nil && strings.Contains(err.Error(), target.Error())
}

func TestRecoverRemovesOwnedContainersAndSocketDirs(t *testing.T) {
	cfg := testConfig(t)
	dep := testDeployment()
	workers := []string{"heph-exec-worker-a", "heph-exec-worker-b"}
	docker := &fakeDocker{workerList: workers}
	manager := newWorkerManager(cfg, dep, docker)
	key := newWorkerKey(dep.owner, "/work/tasks/A")
	if err := os.MkdirAll(filepath.Join(cfg.workerSocketDir, key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.workerSocketDir, "keep-not-a-key"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := manager.recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(docker.removed) != 2 || docker.removed[0] != workers[0] || docker.removed[1] != workers[1] {
		t.Fatalf("removed = %v", docker.removed)
	}
	if _, err := os.Stat(filepath.Join(cfg.workerSocketDir, key)); !os.IsNotExist(err) {
		t.Fatalf("worker socket directory retained: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.workerSocketDir, "keep-not-a-key")); err != nil {
		t.Fatalf("unrelated entry removed: %v", err)
	}
}

func TestReapIdleRemovesOnlyInactiveWorkers(t *testing.T) {
	cfg := testConfig(t)
	cfg.idleTimeout = time.Minute
	dep := testDeployment()
	docker := &fakeDocker{}
	manager := newWorkerManager(cfg, dep, docker)
	activeKey := newWorkerKey(dep.owner, "/work/tasks/A")
	idleKey := newWorkerKey(dep.owner, "/work/tasks/B")
	for _, key := range []string{activeKey, idleKey} {
		if err := os.MkdirAll(filepath.Join(cfg.workerSocketDir, key), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	manager.workers[activeKey] = &workerEntry{
		key: activeKey, container: "active", socketDir: filepath.Join(cfg.workerSocketDir, activeKey),
		active: 1, lastUsed: time.Now().Add(-time.Hour),
	}
	manager.workers[idleKey] = &workerEntry{
		key: idleKey, container: "idle", socketDir: filepath.Join(cfg.workerSocketDir, idleKey),
		active: 0, lastUsed: time.Now().Add(-time.Hour),
	}
	manager.reapIdle()
	manager.mu.Lock()
	_, activeExists := manager.workers[activeKey]
	_, idleExists := manager.workers[idleKey]
	manager.mu.Unlock()
	if !activeExists {
		t.Fatal("removed an active worker")
	}
	if idleExists {
		t.Fatal("idle worker retained")
	}
	if len(docker.removed) != 1 || docker.removed[0] != "idle" {
		t.Fatalf("removed = %v", docker.removed)
	}
	if _, err := os.Stat(filepath.Join(cfg.workerSocketDir, idleKey)); !os.IsNotExist(err) {
		t.Fatalf("idle socket directory retained: %v", err)
	}
}

func TestCreateWorkerCleansUpSocketDirOnRunFailure(t *testing.T) {
	cfg := testConfig(t)
	workDir := shortTempDir(t, "heph-work-")
	scope := filepath.Join(workDir, "task")
	if err := os.MkdirAll(scope, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg.workMount = workDir
	dep := testDeployment()
	docker := &fakeDocker{runErr: os.ErrPermission}
	manager := newWorkerManager(cfg, dep, docker)
	key := newWorkerKey(dep.owner, scope)
	if err := os.MkdirAll(cfg.workerSocketDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.createWorker(context.Background(), key, scope); err == nil {
		t.Fatal("worker creation succeeded despite docker error")
	}
	if _, err := os.Stat(filepath.Join(cfg.workerSocketDir, key)); !os.IsNotExist(err) {
		t.Fatalf("socket directory retained: %v", err)
	}
}
