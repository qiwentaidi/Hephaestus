package dockerupdate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExecutorIndex(t *testing.T) {
	raw := []byte(`{"manifests":[{}],"annotations":{"org.opencontainers.image.version":"v4.0.10","org.opencontainers.image.created":"2026-12-01T12:00:00Z"}}`)
	r, err := executorIndex(raw)
	if err != nil || r.Version != "v4.0.10" || r.ReleaseDate != "2026-12-01" || r.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) {
		t.Fatal(r, err)
	}
	for _, s := range []string{`{}`, `{"manifests":[{}],"annotations":{"org.opencontainers.image.version":"latest"}}`, `{"annotations":{"org.opencontainers.image.version":"v4.0.9"}}`} {
		if _, err := executorIndex([]byte(s)); err == nil {
			t.Fatal(s)
		}
	}
}
func TestExecutorUpdaterClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing auth")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /executor":
			fmt.Fprint(w, `{"service":"executor-manager","version":"v4.0.7"}`)
		case "POST /executor/apply":
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"rolled_back"}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer srv.Close()
	c := Client{baseURL: srv.URL, http: srv.Client(), token: "test"}
	target, err := c.Target(context.Background())
	if err != nil || target.Version != "v4.0.7" || target.Service != "executor-manager" {
		t.Fatal(target, err)
	}
	if err = c.Change(context.Background(), "apply", "v4.0.8"); err == nil || err.Error() != "rolled_back" {
		t.Fatal(err)
	}
}
