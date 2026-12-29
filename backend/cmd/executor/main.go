// Command executor runs commands in a shared container. Filesystem confinement
// does not isolate processes or protect the service from container compromise.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"hephaestus-backend/pkg/safefile"
	"hephaestus-backend/pkg/socketauth"
	"hephaestus-backend/pkg/version"
	"hephaestus-backend/pkg/workspace"
)

const (
	defaultAddr       = ":9099"
	defaultRoot       = "/work"
	maxRequestBytes   = 1 << 20
	maxOutputBytes    = 4 << 20
	defaultTimeoutMS  = 120000
	maxTimeoutMS      = 600000
	executorExitError = -1
	quotaExitCode     = 125
)

// sandboxRequired is disabled only by in-package tests that exercise the
// executor plumbing on a machine without Landlock. Production always wraps
// commands with the per-task sandbox.
var sandboxRequired = true

// singleScopeMode is set for per-task worker containers. Their executor root is
// the mounted task/session scope itself, so the request scope must equal that
// root instead of being strictly below it. The shared executor keeps the
// stricter default and rejects the shared data root as a scope.
var singleScopeMode = false

type runRequest struct {
	RunID     string            `json:"run_id"`
	Command   string            `json:"command"`
	Workdir   string            `json:"workdir"`
	ScopeRoot string            `json:"scope_root,omitempty"`
	TimeoutMS int               `json:"timeout_ms"`
	Env       map[string]string `json:"env,omitempty"`
}

type runResult struct {
	ExitCode      int    `json:"exit_code"`
	Stdout        string `json:"stdout"`
	Stderr        string `json:"stderr"`
	Truncated     bool   `json:"truncated"`
	TimedOut      bool   `json:"timed_out,omitempty"`
	QuotaExceeded string `json:"quota_exceeded,omitempty"`
	DurationMS    int64  `json:"duration_ms"`
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "sandbox-exec" {
		runSandboxExec(os.Args[2:])
		return
	}
	addr := envOr("HEPHAESTUS_EXECUTOR_ADDR", defaultAddr)
	socket := strings.TrimSpace(os.Getenv("HEPHAESTUS_EXECUTOR_SOCKET"))
	root := envOr("HEPHAESTUS_EXECUTOR_ROOT", defaultRoot)
	token := strings.TrimSpace(os.Getenv("HEPHAESTUS_EXECUTOR_TOKEN"))
	auth := os.Getenv("HEPHAESTUS_EXECUTOR_AUTH")
	switch auth {
	case socketauth.Mode:
		if token != "" || !filepath.IsAbs(socket) {
			log.Fatal("socket-session requires an absolute Unix socket and no static credential")
		}
	case "":
		if token == "" {
			log.Fatal("HEPHAESTUS_EXECUTOR_TOKEN is required")
		}
	default:
		log.Fatal("unknown executor authentication mode")
	}
	singleScopeMode = strings.TrimSpace(os.Getenv("HEPHAESTUS_EXECUTOR_SINGLE_SCOPE")) == "1"
	absRoot, err := filepath.Abs(root)
	if err != nil {
		log.Fatalf("invalid executor root: %v", err)
	}
	// The container is expected to be owned by target code eventually. Refuse to
	// start with a control-plane secret, the host filesystem or the docker socket
	// visible, so a compromised run cannot leak operator data.
	if problems := validateIsolation(absRoot, defaultIsolationEnvironment()); len(problems) > 0 {
		log.Fatalf("executor isolation check failed: %s", strings.Join(problems, "; "))
	}
	if sandboxRequired {
		if err := sandboxAvailable(); err != nil {
			log.Fatalf("executor per-task sandbox unavailable: %v", err)
		}
	}
	hardenProcess()
	if err := os.MkdirAll(absRoot, 0o777); err != nil {
		log.Fatalf("create executor root: %v", err)
	}
	home := filepath.Join(absRoot, ".home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		log.Fatalf("create executor home: %v", err)
	}
	limits, err := taskQuotaLimitsFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("invalid executor task quotas: %v", err)
	}
	stateDir := filepath.Clean(envOr("HEPHAESTUS_EXECUTOR_STATE_DIR", "/run/executor"))
	if !filepath.IsAbs(stateDir) {
		log.Fatal("executor state directory must be absolute")
	}
	if pathWithin(absRoot, stateDir) {
		log.Fatal("executor state directory must be outside the task workspace")
	}
	if err := os.MkdirAll(filepath.Join(stateDir, "runs"), 0o700); err != nil {
		log.Fatalf("create executor state directory: %v", err)
	}
	instance := executorInstanceToken(absRoot, stateDir)
	sampler := newProcessSampler()
	// Reclaim process groups and private temporary directories left by a
	// previous executor before accepting new commands.
	if err := recoverStaleRuns(absRoot, stateDir, instance, sampler); err != nil {
		log.Fatalf("executor startup cleanup failed: %v", err)
	}
	quotas := newQuotaManager(limits, sampler, stateDir, instance)
	log.Printf("executor task quotas: memory=%dMiB cpu=%.2f pids=%d",
		limits.memoryBytes>>20, limits.cpuCores, limits.pids)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	var active atomic.Int64
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, token) {
			http.Error(w, "unauthorized", 401)
			return
		}
		info := map[string]any{"version": version.Version, "mode": "shared", "arch": runtime.GOARCH, "active": active.Load()}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("POST /v1/runs", func(w http.ResponseWriter, r *http.Request) {
		active.Add(1)
		defer active.Add(-1)
		handleRun(w, r, absRoot, token, quotas)
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      maxTimeoutMS*time.Millisecond + 30*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	// The bundled Compose deployment exposes the executor only on a Unix socket
	// shared with the backend, so the executor has no L3 route back to the
	// control plane. TCP remains for a remote HTTPS deployment and for local E2E.
	if socket != "" {
		listener, err := listenUnix(socket)
		if err != nil {
			log.Fatalf("listen on executor socket: %v", err)
		}
		if auth == socketauth.Mode {
			token, err = socketauth.Publish(socket)
			if err != nil {
				listener.Close()
				log.Fatal(err)
			}
		}
		log.Printf("executor listening on %s (root=%s)", socket, absRoot)
		log.Fatal(server.Serve(listener))
	}
	log.Printf("executor listening on %s (root=%s)", addr, absRoot)
	log.Fatal(server.ListenAndServe())
}

// listenUnix binds an absolute socket path. A stale socket from a killed
// container is removed first; the socket itself is readable by the backend
// only.
func listenUnix(path string) (net.Listener, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("executor socket must be an absolute path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket entry")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func handleRun(w http.ResponseWriter, r *http.Request, root, token string, quotas ...*quotaManager) {
	var qm *quotaManager
	if len(quotas) > 0 {
		qm = quotas[0]
	}
	if !authorized(r, token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Command concurrency is intentionally unbounded. Task quotas and the
	// container's pids/memory limits remain the resource boundary.

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	var req runRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Command) == "" {
		http.Error(w, "command is required", http.StatusBadRequest)
		return
	}
	if req.TimeoutMS <= 0 {
		req.TimeoutMS = defaultTimeoutMS
	}
	if req.TimeoutMS > maxTimeoutMS {
		req.TimeoutMS = maxTimeoutMS
	}
	workdir, scope, err := resolveRunPaths(root, req.Workdir, req.ScopeRoot)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	result := executeWithQuota(r.Context(), workdir, scope, req, qm)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Print("cannot encode run response")
	}
}

func execute(parent context.Context, workdir, scope string, req runRequest) runResult {
	return executeWithQuota(parent, workdir, scope, req, nil)
}

func executeWithQuota(parent context.Context, workdir, scope string, req runRequest, quotas *quotaManager) runResult {
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	home, err := safefile.OpenDirectory(scope, ".home", true)
	if err != nil {
		return runResult{ExitCode: executorExitError, Stderr: "invalid task home directory"}
	}
	home.Close()
	tempRoot, err := safefile.OpenDirectory(scope, ".tmp", true)
	if err != nil {
		return runResult{ExitCode: executorExitError, Stderr: "invalid task temporary directory"}
	}
	defer tempRoot.Close()
	tempName := "run-" + rand.Text()
	if err := tempRoot.Mkdir(tempName, 0700); err != nil {
		return runResult{ExitCode: executorExitError, Stderr: "cannot create private temporary directory"}
	}
	tempDir := filepath.Join(scope, ".tmp", tempName)
	run := quotas.begin(scope, cancel)
	defer func() {
		if err := tempRoot.RemoveAll(tempName); err != nil {
			log.Print("executor: unable to remove run temporary directory")
			return
		}
		run.clearRecord()
	}()
	if run != nil {
		defer run.finish()
		if err := run.recordTemp(tempDir); err != nil {
			return runResult{ExitCode: executorExitError, Stderr: "cannot journal run state"}
		}
	}
	var cmd *exec.Cmd
	if sandboxRequired {
		cmd = exec.CommandContext(ctx, "/proc/self/exe",
			"sandbox-exec", "--scope", scope, "--workdir", workdir, "--",
			"/bin/bash", "-lc", req.Command,
		)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/bash", "-lc", req.Command)
	}
	// Kill the whole process group on timeout/cancel; the group is only
	// terminated when the run is over, never after a normal exit, so a
	// command that starts its own listener with & still works.
	configureProcessGroup(cmd)
	cmd.Dir = workdir
	env := runEnv(scope, filepath.Join(scope, ".tmp", tempName), req.Env)
	if run != nil {
		env = append(env, run.markers()...)
	}
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr limitedBuffer
	stdout.max, stderr.max = maxOutputBytes, maxOutputBytes
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	started := time.Now()
	runErr := cmd.Start()
	if runErr == nil {
		run.setPGID(cmd.Process.Pid)
		runErr = cmd.Wait()
	}
	result := runResult{
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		Truncated:  stdout.truncated || stderr.truncated,
		DurationMS: time.Since(started).Milliseconds(),
	}
	var exitErr *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		result.ExitCode = 124
		result.TimedOut = true
	case runErr == nil:
		result.ExitCode = 0
	case errors.As(runErr, &exitErr):
		result.ExitCode = exitErr.ExitCode()
	default:
		result.ExitCode = executorExitError
		result.Stderr = strings.TrimSpace(result.Stderr + "\n[executor: " + runErr.Error() + "]")
	}
	if reason := run.failure(); reason != "" {
		result.ExitCode = quotaExitCode
		result.QuotaExceeded = reason
		result.Stderr = strings.TrimSpace(result.Stderr + "\n[executor: " + reason + "]")
	}
	if result.Truncated {
		result.Stderr += "\n[executor: output truncated at " + strconv.Itoa(maxOutputBytes) + " bytes]"
	}
	log.Printf("run: exit=%d dur=%dms truncated=%t", result.ExitCode, result.DurationMS, result.Truncated)
	return result
}

func authorized(r *http.Request, token string) bool {
	headers := r.Header.Values("Authorization")
	if token == "" || len(headers) != 1 {
		return false
	}
	got, ok := strings.CutPrefix(headers[0], "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// resolveWorkdir confines every run to a real directory under root, following
// symlinks before the comparison so an escape cannot be hidden in a link.
func resolveWorkdir(root, raw string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve executor root: %w", err)
	}
	workdir := strings.TrimSpace(raw)
	if workdir == "" {
		return "", fmt.Errorf("a task working directory is required")
	}
	abs, err := filepath.Abs(workdir)
	if err != nil {
		return "", fmt.Errorf("resolve workdir: %w", err)
	}
	realWorkdir, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve workdir: %w", err)
	}
	rel, err := filepath.Rel(realRoot, realWorkdir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("workdir is outside the executor root")
	}
	return realWorkdir, nil
}

// resolveRunPaths validates both the requested working directory and the
// task/session root that the per-command filesystem sandbox will expose. The
// backend sends scope_root; older clients fall back to the same task-root rule
// used by the local file tools.
func resolveRunPaths(root, workdirRaw, scopeRaw string) (string, string, error) {
	workdir, err := resolveWorkdir(root, workdirRaw)
	if err != nil {
		return "", "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve executor root: %w", err)
	}
	scopeText := strings.TrimSpace(scopeRaw)
	if scopeText == "" {
		scopeText = workspace.ScopeRoot(strings.TrimSpace(workdirRaw))
	}
	absScope, err := filepath.Abs(scopeText)
	if err != nil {
		return "", "", fmt.Errorf("resolve scope root: %w", err)
	}
	realScope, err := filepath.EvalSymlinks(absScope)
	if err != nil {
		return "", "", fmt.Errorf("resolve scope root: %w", err)
	}
	if singleScopeMode {
		if realScope != realRoot {
			return "", "", fmt.Errorf("scope root must match the single-task executor root")
		}
	} else if realScope == realRoot || !pathWithin(realRoot, realScope) {
		return "", "", fmt.Errorf("scope root is outside the executor root")
	}
	// A caller may narrow a task scope, but never claim a container of tasks.
	rel, err := filepath.Rel(realRoot, realScope)
	if err != nil {
		return "", "", err
	}
	switch filepath.ToSlash(rel) {
	case "tasks", "sessions", "ai-pentest", "ai-pentest/tasks", "ai-pentest/sessions":
		return "", "", fmt.Errorf("scope must identify a single task or session")
	}
	// Never turn a symlink to a different task into the caller's authority.
	lexicalRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	requested, err := filepath.Rel(lexicalRoot, absScope)
	if err != nil || (requested != rel && absScope != realScope) {
		return "", "", fmt.Errorf("redirected task scope")
	}
	info, err := os.Stat(realScope)
	if err != nil {
		return "", "", fmt.Errorf("resolve scope root: %w", err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("scope root is not a directory")
	}
	if !pathWithin(realScope, workdir) {
		return "", "", fmt.Errorf("workdir is outside the task scope")
	}
	return workdir, realScope, nil
}

func pathWithin(root, child string) bool {
	return workspace.Within(root, child)
}

// runEnv builds a deliberately small environment. Only proxy/CA keys supplied
// per run are accepted; everything else from the caller is dropped. The
// executor process itself is started without platform secrets, so inheriting
// its environment cannot leak a database password or provider key.
func runEnv(scopeRoot, tmp string, extra map[string]string) []string {
	out := make([]string, 0, 16)
	kept := map[string]bool{}
	add := func(key, value string) {
		if value == "" || kept[key] {
			return
		}
		kept[key] = true
		out = append(out, key+"="+value)
	}
	for _, key := range []string{
		"PATH", "LANG", "LC_ALL", "TZ",
		"SSL_CERT_FILE", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE",
		"GIT_SSL_CAINFO", "NODE_EXTRA_CA_CERTS",
		"PIP_BREAK_SYSTEM_PACKAGES", "PIP_NO_INPUT", "PIP_DISABLE_PIP_VERSION_CHECK",
		"PYTHONUNBUFFERED", "PYTHONDONTWRITEBYTECODE",
	} {
		add(key, os.Getenv(key))
	}
	if !kept["PATH"] {
		add("PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	for key, value := range extra {
		if executorEnvAllowed(key) {
			add(key, value)
		}
	}
	add("PIP_BREAK_SYSTEM_PACKAGES", "1")
	add("PIP_NO_INPUT", "1")
	add("PYTHONDONTWRITEBYTECODE", "1")
	home := filepath.Join(scopeRoot, ".home")

	add("HOME", home)
	add("TMPDIR", tmp)
	return out
}

func executorEnvAllowed(key string) bool {
	switch key {
	case "SSL_CERT_FILE", "CURL_CA_BUNDLE", "REQUESTS_CA_BUNDLE",
		"GIT_SSL_CAINFO", "NODE_EXTRA_CA_CERTS":
		return true
	}
	return false
}

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.max <= 0 || b.buf.Len() >= b.max {
		b.truncated = b.truncated || len(p) > 0
		return len(p), nil
	}
	room := b.max - b.buf.Len()
	if len(p) > room {
		_, _ = b.buf.Write(p[:room])
		b.truncated = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string { return b.buf.String() }

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
