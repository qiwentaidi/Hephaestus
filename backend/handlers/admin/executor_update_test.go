package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hephaestus-backend/pkg/execution"
)

func TestExecutorUpdateState(t *testing.T) {
	executorRegistry.Lock()
	previous, at := executorRegistry.version, executorRegistry.at
	executorRegistry.version, executorRegistry.at = "v4.0.10", time.Now()
	executorRegistry.Unlock()
	defer func() {
		executorRegistry.Lock()
		executorRegistry.version, executorRegistry.at = previous, at
		executorRegistry.Unlock()
	}()
	if v, _ := executorState(context.Background(), execution.Effective{}, false); v.Configured || v.Available {
		t.Fatal(v)
	}
	for _, tc := range []struct {
		version          string
		match, available bool
	}{
		{"v4.0.9", true, true}, {"v4.0.10", true, false}, {"v4.0.10", false, true}, {"v4.0.11", true, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"version":%q,"mode":"worker","workerMatches":%t}`, tc.version, tc.match)
		}))
		s := execution.Effective{ExecutorURL: srv.URL, ExecutorToken: "fixture"}
		view, host := executorState(context.Background(), s, false)
		srv.Close()
		if !view.Connected || view.Managed || host != nil || view.Available != tc.available {
			t.Fatal(tc, view)
		}
	}
}
func TestRemoteEndpointNeverSelectsHostDocker(t *testing.T) {
	const endpoint = "https://example.invalid"
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", endpoint)
	t.Setenv("HEPHAESTUS_EXECUTOR_COMPOSE_PROJECT", "test")
	t.Setenv("HEPHAESTUS_EXECUTOR_COMPOSE_DIR", t.TempDir())
	if _, host := executorHost(execution.Effective{ExecutorURL: endpoint}); host != nil {
		t.Fatal("remote endpoint selected local Docker")
	}
}

func TestLegacyExecutorUpdateNotification(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://example.invalid:2375")
	t.Setenv("DOCKER_CONTEXT", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			fmt.Fprint(w, "ok")
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	executorRegistry.Lock()
	previous, at := executorRegistry.version, executorRegistry.at
	executorRegistry.Unlock()
	defer func() {
		executorRegistry.Lock()
		executorRegistry.version, executorRegistry.at = previous, at
		executorRegistry.Unlock()
	}()
	for _, latest := range []string{"v4.0.8", "v4.0.9"} {
		executorRegistry.Lock()
		executorRegistry.version, executorRegistry.at = latest, time.Now()
		executorRegistry.Unlock()
		view, host := executorState(context.Background(), execution.Effective{ExecutorURL: srv.URL, ExecutorToken: "fixture"}, false)
		if !view.Connected || !view.Legacy || view.Version != "" || view.Managed || host != nil || view.Available != (latest == "v4.0.9") {
			t.Fatalf("%+v", view)
		}
	}
}
