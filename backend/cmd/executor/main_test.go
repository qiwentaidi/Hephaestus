package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// Unit tests run the executor plumbing without the Linux Landlock helper;
	// the container smoke test exercises the real per-task sandbox.
	sandboxRequired = false
	os.Exit(m.Run())
}

func TestRunEnvDropsPlatformSecrets(t *testing.T) {
	t.Setenv("HEPHAESTUS_DB_PASSWORD", "db-secret")
	t.Setenv("HEPHAESTUS_JWT_SECRET", "jwt-secret")
	t.Setenv("OPENAI_API_KEY", "sk-secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")

	root := t.TempDir()
	entries := runEnv(root, filepath.Join(root, ".tmp"), map[string]string{
		"HTTP_PROXY":             "http://proxy:8080",
		"SSL_CERT_FILE":          "/tmp/ca.pem",
		"OPENAI_API_KEY":         "sk-from-caller",
		"HEPHAESTUS_DB_PASSWORD": "db-from-caller",
	})
	joined := strings.Join(entries, "\n")
	for _, secret := range []string{"db-secret", "jwt-secret", "sk-secret", "aws-secret", "db-from-caller"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("secret %q leaked into executor environment", secret)
		}
	}
	if strings.Contains(joined, "HTTP_PROXY") {
		t.Fatalf("proxy env must not be inherited by the command: %s", joined)
	}
	if !strings.Contains(joined, "SSL_CERT_FILE=/tmp/ca.pem") {
		t.Fatalf("operational CA env missing: %s", joined)
	}
}

func TestResolveWorkdirRejectsEscape(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "tasks", "1")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveWorkdir(root, inside); err != nil {
		t.Fatalf("inside workdir rejected: %v", err)
	}
	outside := t.TempDir()
	if _, err := resolveWorkdir(root, outside); err == nil {
		t.Fatal("outside workdir accepted")
	}
}

func TestResolveRunPathsKeepsTaskBoundary(t *testing.T) {
	root := t.TempDir()
	taskA := filepath.Join(root, "tasks", "A")
	taskB := filepath.Join(root, "tasks", "B")
	worker := filepath.Join(taskA, "i3")
	for _, dir := range []string{worker, taskB} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	workdir, scope, err := resolveRunPaths(root, worker, taskA)
	if err != nil {
		t.Fatalf("worker scope rejected: %v", err)
	}
	realWorker, _ := filepath.EvalSymlinks(worker)
	realTaskA, _ := filepath.EvalSymlinks(taskA)
	if workdir != realWorker || scope != realTaskA {
		t.Fatalf("unexpected resolution: workdir=%q scope=%q", workdir, scope)
	}

	workdir, scope, err = resolveRunPaths(root, worker, "")
	if err != nil || scope != realTaskA || workdir != realWorker {
		t.Fatalf("default task scope failed: workdir=%q scope=%q err=%v", workdir, scope, err)
	}

	if _, _, err := resolveRunPaths(root, worker, taskB); err == nil {
		t.Fatal("workdir outside the requested scope was accepted")
	}
	outside := t.TempDir()
	if _, _, err := resolveRunPaths(root, worker, outside); err == nil {
		t.Fatal("scope outside the executor root was accepted")
	}
}

func TestSingleScopeWorkerAcceptsOnlyItsOwnRoot(t *testing.T) {
	previous := singleScopeMode
	singleScopeMode = true
	t.Cleanup(func() { singleScopeMode = previous })
	root := t.TempDir()
	worker := filepath.Join(root, "i3")
	if err := os.MkdirAll(worker, 0o755); err != nil {
		t.Fatal(err)
	}
	workdir, scope, err := resolveRunPaths(root, worker, root)
	if err != nil {
		t.Fatalf("worker scope rejected: %v", err)
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	realWorker, _ := filepath.EvalSymlinks(worker)
	if scope != realRoot || workdir != realWorker {
		t.Fatalf("unexpected resolution: workdir=%q scope=%q", workdir, scope)
	}
	if _, _, err := resolveRunPaths(root, worker, worker); err == nil {
		t.Fatal("accepted a narrower scope in single-task mode")
	}
	outside := filepath.Join(t.TempDir(), "i3")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveRunPaths(root, outside, root); err == nil {
		t.Fatal("accepted a workdir outside the single-task root")
	}
}

func TestHandleRunRejectsScopeOutsideRoot(t *testing.T) {
	root := t.TempDir()
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"command":"id","scope_root":"/tmp"}`))
	request.Header.Set("Authorization", "Bearer token")
	response := httptest.NewRecorder()
	handleRun(response, request, root, "token", make(chan struct{}, 1))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("scope escape got %d", response.Code)
	}
}

func TestHandleRunExecutesAndReturnsMetadata(t *testing.T) {
	root := t.TempDir()
	workdir := filepath.Join(root, "tasks", "A")
	if err := os.MkdirAll(workdir, 0700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(runRequest{Workdir: workdir, RunID: "r1", Command: "printf executor-ok", TimeoutMS: 5000})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer token")
	response := httptest.NewRecorder()

	handleRun(response, request, root, "token", make(chan struct{}, 1))

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var result runResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.Stdout != "executor-ok" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestHandleRunRejectsBadAuthAndEscape(t *testing.T) {
	root := t.TempDir()
	unauthorized := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"command":"id"}`))
	response := httptest.NewRecorder()
	handleRun(response, unauthorized, root, "token", make(chan struct{}, 1))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized request got %d", response.Code)
	}

	escape := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(`{"command":"id","workdir":"/"}`))
	escape.Header.Set("Authorization", "Bearer token")
	response = httptest.NewRecorder()
	handleRun(response, escape, root, "token", make(chan struct{}, 1))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("escape request got %d", response.Code)
	}
}

func TestHandleRunRejectsWhenBusy(t *testing.T) {
	root := t.TempDir()
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	workdir := filepath.Join(root, "tasks", "A")
	if err := os.MkdirAll(workdir, 0700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(runRequest{Workdir: workdir, RunID: "r1", Command: "printf executor-ok", TimeoutMS: 5000})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/runs", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer token")
	response := httptest.NewRecorder()
	handleRun(response, request, root, "token", sem)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("busy executor got %d, want 503", response.Code)
	}
}

func TestRequireSingleBearerCredential(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	for _, value := range []string{"", "fixture", "Bearerfixture", "Bearer another"} {
		req.Header.Set("Authorization", value)
		if authorized(req, "fixture") {
			t.Fatalf("accepted %q", value)
		}
	}
	req.Header.Set("Authorization", "Bearer fixture")
	if authorized(req, "") || !authorized(req, "fixture") {
		t.Fatal("incorrect token validation")
	}
	req.Header.Add("Authorization", "Bearer fixture")
	if authorized(req, "fixture") {
		t.Fatal("ambiguous headers accepted")
	}
}

func TestRejectSharedAndRedirectedScopes(t *testing.T) {
	root := t.TempDir()
	group := filepath.Join(root, "ai-pentest", "tasks")
	task := filepath.Join(group, "b")
	if err := os.MkdirAll(task, 0700); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"", ""}, {root, ""}, {task, root}, {task, group}, {group, ""}} {
		if _, _, err := resolveRunPaths(root, pair[0], pair[1]); err == nil {
			t.Fatalf("accepted shared scope %v", pair)
		}
	}
	alias := filepath.Join(group, "a")
	if err := os.Symlink(task, alias); err != nil {
		t.Skip(err)
	}
	for _, scope := range []string{"", alias} {
		if _, _, err := resolveRunPaths(root, alias, scope); err == nil {
			t.Fatal("accepted redirected task")
		}
	}
}

type forbiddenBody struct{ t *testing.T }

func (b forbiddenBody) Read([]byte) (int, error) {
	b.t.Fatal("read request despite full capacity")
	return 0, nil
}

func TestBusyDoesNotReadBody(t *testing.T) {
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	req := httptest.NewRequest(http.MethodPost, "/v1/runs", forbiddenBody{t})
	req.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handleRun(response, req, t.TempDir(), "fixture", sem)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatal(response.Code)
	}
}
