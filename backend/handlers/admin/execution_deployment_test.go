package admin

import "testing"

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
