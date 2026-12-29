package dockerupdate

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLocalEndpointBoundary(t *testing.T) {
	for _, raw := range []string{"https://remote.example", "http://127.0.0.1:9099/proxy", "unix://example/sock", "http://user@127.0.0.1:9099", "http://192.0.2.1:9099"} {
		if localEndpoint(raw) != nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	c := localContainer{}
	c.Config.Labels = map[string]string{composeLabel + "service": "executor"}
	c.Config.Env = []string{"HEPHAESTUS_EXECUTOR_TOKEN=fixture"}
	c.NetworkSettings.Ports = map[string][]publishedPort{"9099/tcp": {{"127.0.0.1", "17432"}}}
	local := localEndpoint("http://127.0.0.1:17432")
	if !c.matches(local, "fixture", false) {
		t.Fatal("expected a matching loopback port")
	}
	if c.matches(local, "other", false) || c.matches(localEndpoint("http://127.0.0.1:17433"), "fixture", false) || c.matches(local, "", true) {
		t.Fatal("accepted a different endpoint")
	}
	c.NetworkSettings.Ports["9099/tcp"][0].HostIP = "0.0.0.0"
	if c.matches(local, "fixture", false) {
		t.Fatal("unexpected wildcard binding")
	}
}
func TestLocalSocketDiscovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket")
	}
	dir, err := os.MkdirTemp("", "exsock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "e.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := localContainer{}
	c.Config.Env = []string{"HEPHAESTUS_EXECUTOR_AUTH=socket-session", "HEPHAESTUS_EXECUTOR_SOCKET=/run/executor/e.sock"}
	c.Mounts = []struct{ Type, Source, Destination string }{{"bind", dir, "/run/executor"}}
	if !c.matches(localEndpoint("unix://"+path), "", true) || c.matches(localEndpoint("unix://"+path+".other"), "", true) {
		t.Fatal("socket identity mismatch")
	}
}
func TestDiscoveryRejectsUntrustedComposePaths(t *testing.T) {
	dir := t.TempDir()
	c := localContainer{}
	c.Config.Labels = map[string]string{composeLabel + "project.working_dir": dir, composeLabel + "project": "qa", composeLabel + "service": "executor", composeLabel + "config-hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}
	for _, file := range []string{"-", "/other/compose.yaml", filepath.Join(dir, "other.yaml"), filepath.Join(dir, "missing", "compose.yml")} {
		c.Config.Labels[composeLabel+"project.config_files"] = file
		if c.composeHost(context.Background()) != nil {
			t.Fatal(file)
		}
	}
}
