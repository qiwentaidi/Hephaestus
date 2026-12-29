package admin

import (
	"hephaestus-backend/pkg/execution"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeploymentDockerSocket(t *testing.T) {
	t.Setenv("HEPHAESTUS_DOCKER_SOCKET", "")
	t.Setenv("DOCKER_HOST", "")
	if got := deploymentDockerSocket(); got != "/var/run/docker.sock" {
		t.Fatalf("default docker socket = %q", got)
	}
	t.Setenv("DOCKER_HOST", "unix:///srv/docker.sock")
	if got := deploymentDockerSocket(); got != "/srv/docker.sock" {
		t.Fatalf("unix DOCKER_HOST = %q", got)
	}
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:2375")
	if got := deploymentDockerSocket(); got != "" {
		t.Fatalf("tcp DOCKER_HOST should not yield a socket: %q", got)
	}
	t.Setenv("HEPHAESTUS_DOCKER_SOCKET", "/run/custom-docker.sock")
	if got := deploymentDockerSocket(); got != "/run/custom-docker.sock" {
		t.Fatalf("HEPHAESTUS_DOCKER_SOCKET should win, got %q", got)
	}
}

func TestHostForDeploymentRequiresRoot(t *testing.T) {
	t.Setenv("HEPHAESTUS_DOCKER_SOCKET", "")
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("HEPHAESTUS_EXECUTOR_IMAGE", "")
	s := execution.Effective{
		Mode:           execution.ModeAuto,
		ModeSource:     execution.SourceSettings,
		EndpointSource: execution.SourceNone,
		EffectiveMode:  execution.ModeLocal,
	}
	if _, _, reason := hostForDeploymentFor(s, "linux", 1000, 1000, false); reason != "permission" {
		t.Fatalf("non-root reason = %q, want permission", reason)
	}
	if _, _, reason := hostForDeploymentFor(s, "linux", 0, 0, false); reason != "" {
		t.Fatalf("root reason = %q, want available", reason)
	}
	if _, _, reason := hostForDeploymentFor(s, "darwin", 1000, 1000, false); reason != "not_linux" {
		t.Fatalf("non-linux reason = %q, want not_linux", reason)
	}
}

func TestInstallTicketLifecycle(t *testing.T) {
	t.Setenv("HEPHAESTUS_EXECUTOR_URL", "")
	previous := installation
	defer func() { installation = previous }()
	s := &installSession{initial: execution.EffectiveSettings(), ticket: secretID(), nonce: secretID(), script: "payload", deadline: time.Now().Add(time.Minute)}
	if s.initial.ExecutorURL != "" {
		t.Skip("existing endpoint")
	}
	installation = s
	s.phase("waiting")
	defer s.finish("failed")
	request := func(path string, code int) string {
		w := httptest.NewRecorder()
		s.download(w, httptest.NewRequest("GET", "/"+path, nil))
		if w.Code != code {
			t.Fatalf("got %d want %d", w.Code, code)
		}
		return w.Body.String()
	}
	request("invalid", 404)
	request(s.nonce+"/verifying", 404)
	if request(s.ticket, 200) != "payload" || s.script != "" || s.release == nil || s.tick() {
		t.Fatal("invalid installation state")
	}
	request(s.ticket, 404)
	request(s.ticket+"/failed", 404)
	request(s.nonce+"/verifying", 200)
	request(s.nonce+"/verifying", 404)
	s.deadline = time.Now().Add(-time.Minute)
	if !s.tick() || s.view.Phase != "timeout" || s.release != nil {
		t.Fatal("maintenance lock retained")
	}
	request(s.ticket, 404)
	s.phase("waiting")
	s.deadline = time.Now().Add(time.Minute)
	request(s.ticket, 200)
	request(s.nonce+"/failed", 200)
	if !s.tick() || s.release != nil || s.view.Phase != "failed" {
		t.Fatal("failed callback did not stop installation")
	}
}
