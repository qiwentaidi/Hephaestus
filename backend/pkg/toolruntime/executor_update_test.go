package toolruntime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExecutorVersionAndLegacyHealth(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("missing token")
			}
			if r.URL.Path == "/healthz" {
				w.Write([]byte("ok"))
				return
			}
			if r.URL.Path != "/v1/version" {
				t.Error(r.URL.Path)
			}
			if legacy {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(`{"version":"v4.0.8","mode":"worker","workerMatches":false,"active":2}`))
		}))
		client, err := NewExecutor(srv.URL, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		info, err := client.Info(context.Background())
		srv.Close()
		if err != nil || info.Legacy != legacy || legacy && info.Version != "" || !legacy && (info.Active != 2 || info.WorkerMatches == nil || *info.WorkerMatches) {
			t.Fatal(info, err)
		}
	}
}
func TestMaintenanceExcludesRuns(t *testing.T) {
	executorRuns.RLock()
	if _, ok := TryExecutorMaintenance(); ok {
		t.Fatal("maintenance accepted during a run")
	}
	executorRuns.RUnlock()
	done, ok := TryExecutorMaintenance()
	if !ok {
		t.Fatal("cannot start idle maintenance")
	}
	defer done()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&Executor{}).Run(ctx, RunRequest{}); err != context.Canceled {
		t.Fatal(err)
	}
	if executorRuns.TryRLock() {
		t.Fatal("run accepted during maintenance")
	}
}
