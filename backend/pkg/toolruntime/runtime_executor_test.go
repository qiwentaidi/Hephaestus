package toolruntime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeRoutesBashToExecutor(t *testing.T) {
	var seenScope string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req RunRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Command != "touch should-not-exist" {
			http.Error(w, "unexpected command", http.StatusBadRequest)
			return
		}
		seenScope = req.ScopeRoot
		_ = json.NewEncoder(w).Encode(RunResult{ExitCode: 0, Stdout: "remote-ok"})
	}))
	defer server.Close()

	workdir := t.TempDir()
	exec, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewWithExecutor(workdir, nil, nil, exec)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	outcome, err := runtime.Call(context.Background(), "Bash", json.RawMessage(`{"command":"touch should-not-exist"}`))
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "completed" || outcome.Output != "remote-ok" {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	if outcome.ExitCode == nil || *outcome.ExitCode != 0 {
		t.Fatalf("missing exit code: %+v", outcome)
	}
	if _, err := os.Stat(filepath.Join(workdir, "should-not-exist")); !os.IsNotExist(err) {
		t.Fatal("command ran locally instead of in the executor")
	}
	realWorkdir, err := filepath.EvalSymlinks(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if seenScope != realWorkdir {
		t.Fatalf("executor scope = %q, want session root %q", seenScope, realWorkdir)
	}
}

func TestRuntimeRemoteFailureKeepsExitMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(RunResult{ExitCode: 7, Stdout: "boom"})
	}))
	defer server.Close()

	exec, err := NewExecutor(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := NewWithExecutor(t.TempDir(), nil, nil, exec)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	outcome, err := runtime.Call(context.Background(), "Bash", json.RawMessage(`{"command":"false"}`))
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "failed" || outcome.ExitCode == nil || *outcome.ExitCode != 7 {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
}

func TestRuntimeDeniesLocalCommandsEvenWithLegacyOverride(t *testing.T) {
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "")
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "isolated")
	t.Setenv("HEPHAESTUS_ALLOW_INSECURE_LOCAL", "1")
	t.Setenv("HEPHAESTUS_TEST_LOCAL_FIXTURE", "")
	r, err := New(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, name := range []string{"Bash", "Monitor", "shell_open", "shell_send", "shell_read", "shell_close", "shell_list"} {
		outcome, err := r.Call(t.Context(), name, json.RawMessage(`{"command":"echo fixture"}`))
		if err == nil || outcome.Status != "failed" || outcome.Error != IsolationRequired {
			t.Errorf("%s not blocked: %+v %v", name, outcome, err)
		}
	}
}

func TestRuntimeLocalCompatibilityRunsBashWithoutExecutor(t *testing.T) {
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_TOKEN", "")
	t.Setenv("HEPHAESTUS_EXECUTION_MODE", "local")
	r, err := New(t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	outcome, err := r.Call(t.Context(), "Bash", json.RawMessage(`{"command":"printf local-mode"}`))
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "completed" || !strings.Contains(outcome.Output, "local-mode") {
		t.Fatalf("local command did not run: %+v", outcome)
	}
}
