package toolruntime

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"hephaestus-backend/pkg/socketauth"
)

func TestNewExecutorValidatesEndpoint(t *testing.T) {
	if _, err := NewExecutor("ftp://example.test", "token"); err == nil {
		t.Fatal("non-http scheme accepted")
	}
	if _, err := NewExecutor("https://example.test", ""); err == nil {
		t.Fatal("empty token accepted")
	}
	if _, err := NewExecutor("https://example.test", "token"); err != nil {
		t.Fatalf("valid endpoint rejected: %v", err)
	}
	for _, raw := range []string{"unix://", "unix://executor.sock", "unix:///run/executor.sock?debug=1"} {
		if _, err := NewExecutor(raw, "token"); err == nil {
			t.Errorf("unsafe socket path accepted: %s", raw)
		}
	}
	if _, err := NewExecutor("unix:///run/executor.sock", ""); err == nil {
		t.Fatal("empty token accepted for unix socket")
	}
}

// shortSocketPath keeps the Unix socket path under the platform limit (about
// 104 bytes on macOS). t.TempDir() carries the test name and is too long there.
func shortSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "heph")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

func TestExecutorUnixSocketTransport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are not supported on Windows")
	}
	socket := shortSocketPath(t)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runs" || r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(RunResult{ExitCode: 0, Stdout: "socket-ok"})
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	exec, err := NewExecutor("unix://"+socket, "secret")
	if err != nil {
		t.Fatal(err)
	}
	result, err := exec.Run(t.Context(), RunRequest{RunID: "socket", Command: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stdout != "socket-ok" || result.ExitCode != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestExecutorRunSendsContract(t *testing.T) {
	var seen RunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runs" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(RunResult{ExitCode: 0, Stdout: "uid=0(root)", DurationMS: 12})
	}))
	defer server.Close()

	exec, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	result, err := exec.Run(context.Background(), RunRequest{
		RunID: "run-1", Command: "id", Workdir: "/work/tasks/1", TimeoutMS: 5000,
		Env: map[string]string{"HTTP_PROXY": "http://proxy:8080", "HEPHAESTUS_JWT_SECRET": "fixture", "SSL_CERT_FILE": "/tmp/ca.pem"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stdout != "uid=0(root)" || result.ExitCode != 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if seen.RunID != "run-1" || seen.Command != "id" || seen.Workdir != "/work/tasks/1" {
		t.Fatalf("unexpected request: %+v", seen)
	}
	if seen.ScopeRoot != "/work/tasks/1" {
		t.Fatalf("unexpected task scope: %+v", seen)
	}
	if len(seen.Env) != 1 || seen.Env["SSL_CERT_FILE"] != "/tmp/ca.pem" {
		t.Fatalf("unexpected serialized environment: %+v", seen.Env)
	}
}

func TestExecutorRunDefaultsWorkerScopeToTaskRoot(t *testing.T) {
	var seen RunRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(RunResult{ExitCode: 0})
	}))
	defer server.Close()

	exec, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.Run(context.Background(), RunRequest{
		RunID: "run-worker", Command: "id", Workdir: "/work/tasks/7/i3", TimeoutMS: 5000,
	}); err != nil {
		t.Fatal(err)
	}
	if seen.Workdir != "/work/tasks/7/i3" || seen.ScopeRoot != "/work/tasks/7" {
		t.Fatalf("unexpected request: %+v", seen)
	}
}

func TestExecutorEnvOnlyForwardsOperationalKeys(t *testing.T) {
	got := executorEnv([]string{
		"HTTP_PROXY=http://proxy:8080",
		"HTTPS_PROXY=http://proxy:8080",
		"SSL_CERT_FILE=/tmp/ca.pem",
		"OPENAI_API_KEY=sk-secret",
		"HEPHAESTUS_DB_PASSWORD=db-secret",
		"PATH=/usr/bin",
	})
	if got["SSL_CERT_FILE"] != "/tmp/ca.pem" {
		t.Fatalf("CA file missing: %+v", got)
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "OPENAI_API_KEY", "HEPHAESTUS_DB_PASSWORD", "PATH"} {
		if _, ok := got[key]; ok {
			t.Fatalf("unexpected key forwarded: %s", key)
		}
	}
}

func TestLocalExecutionModeControlsHostCommands(t *testing.T) {
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "")
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "auto")
	if !LocalExecutionAllowed() {
		t.Fatal("auto mode without an executor should use local execution")
	}
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "local")
	if !LocalExecutionAllowed() {
		t.Fatal("local mode should permit host commands")
	}
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "isolated")
	if LocalExecutionAllowed() {
		t.Fatal("isolated mode must not permit host commands")
	}
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "auto")
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "https://executor.example.test")
	if LocalExecutionAllowed() {
		t.Fatal("auto mode with an executor must not permit host commands")
	}
}

func TestLocalModeIgnoresConfiguredExecutor(t *testing.T) {
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "local")
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "https://executor.example.test")
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "configured")
	if ExecutorConfigured() || !LocalExecutionAllowed() {
		t.Fatal("local mode should win over an executor endpoint")
	}
	exec, err := ExecutorFromEnv()
	if err != nil || exec != nil {
		t.Fatalf("local mode built an executor client: %v %v", exec, err)
	}
}

func TestExecutorRefusesRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/runs" {
			t.Error("redirect followed")
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Run(t.Context(), RunRequest{}); err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestExecutorRejectsEmbeddedCredentialsWithoutEcho(t *testing.T) {
	for _, raw := range []string{"https://user:fixture-secret@example.test", "https://example.test?token=fixture-secret", "https://example.test/#fixture-secret", "https://example.test/%xxfixture-secret"} {
		_, err := NewExecutor(raw, "token")
		if err == nil || strings.Contains(err.Error(), "fixture-secret") {
			t.Errorf("unsafe endpoint diagnostic: %v", err)
		}
	}
}

func TestExecutorDoesNotReflectUpstreamErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, r.Header.Get("Authorization"), http.StatusForbidden)
	}))
	defer server.Close()
	client, err := NewExecutor(server.URL, "fixture-secret")
	if err != nil {
		t.Fatal(err)
	}
	_, runErr := client.Run(t.Context(), RunRequest{})
	if runErr == nil || strings.Contains(runErr.Error(), "fixture-secret") || !strings.Contains(runErr.Error(), "403") {
		t.Errorf("unsafe upstream diagnostic: %v", runErr)
	}
}

func TestExecutorReportsCoded503Detail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"worker_capacity","message":"anything else"}`))
	}))
	defer server.Close()
	client, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	_, runErr := client.Run(t.Context(), RunRequest{})
	if runErr == nil || !strings.Contains(runErr.Error(), "503") || !strings.Contains(runErr.Error(), "worker_capacity") || !strings.Contains(runErr.Error(), "capacity exhausted") {
		t.Fatalf("coded 503 detail missing: %v", runErr)
	}
}

func TestExecutorDoesNotReflectUnknown503Body(t *testing.T) {
	for _, body := range []string{
		`<html>proxy fixture-secret</html>`,
		`{"code":"fixture-secret","message":"fixture-secret"}`,
		`{"code":"worker_capacity","message":"fixture-secret"}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(body))
		}))
		client, err := NewExecutor(server.URL, "fixture-secret")
		if err != nil {
			t.Fatal(err)
		}
		_, runErr := client.Run(t.Context(), RunRequest{})
		server.Close()
		if runErr == nil || !strings.Contains(runErr.Error(), "503") {
			t.Fatalf("503 status missing for %q: %v", body, runErr)
		}
		if strings.Contains(runErr.Error(), "fixture-secret") {
			t.Fatalf("upstream 503 body reflected for %q: %v", body, runErr)
		}
	}
}

func TestExecutorTransportPolicy(t *testing.T) {
	for _, endpoint := range []string{"http://example.test", "http://192.0.2.1:9099", "http://executor:9099", "http://[2001:db8::1]:9099", "http://127.0.0.1.example.test"} {
		if _, err := NewExecutor(endpoint, "fixture"); err == nil {
			t.Errorf("accepted plaintext URL %q", endpoint)
		}
	}
	for _, endpoint := range []string{"https://example.test", "http://127.0.0.1:9099", "http://[::1]:9099", "unix:///run/executor/executor.sock"} {
		if _, err := NewExecutor(endpoint, "fixture"); err != nil {
			t.Errorf("rejected %q: %v", endpoint, err)
		}
	}
	for _, token := range []string{"token with spaces", "token\nheader", "token\x00"} {
		if _, err := NewExecutor("https://example.test", token); err == nil {
			t.Error("accepted invalid token")
		}
	}
}

func TestSessionClientRotation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket volume")
	}
	path := shortSocketPath(t)
	t.Setenv("HEPHAESTUS_EXECUTOR_AUTH", socketauth.Mode)
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "unix://"+path)
	client, err := ExecutorFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	auth := make(chan string, 2)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"exit_code":0}`))
	})}
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(func() { _ = srv.Close() })
	if _, err := client.Run(t.Context(), RunRequest{}); err == nil {
		t.Fatal("missing credential accepted")
	}
	for range 2 {
		key, err := socketauth.Publish(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Run(t.Context(), RunRequest{}); err != nil {
			t.Fatal(err)
		}
		if got := <-auth; got != "Bearer "+key {
			t.Fatal("credential was cached")
		}
	}
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "conflict")
	if _, err := ExecutorFromEnv(); err == nil {
		t.Fatal("ambiguous credentials")
	}
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "https://example.test")
	if _, err := ExecutorFromEnv(); err == nil {
		t.Fatal("session allowed over TCP")
	}
}
