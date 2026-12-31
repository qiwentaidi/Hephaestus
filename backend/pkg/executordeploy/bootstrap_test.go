package executordeploy

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestBootstrap(t *testing.T) {
	for _, container := range []string{"", "web-123"} {
		h := testHost()
		if container != "" {
			h.WebContainer = true
			h.DataDir = WebDataDir
			h.SocketDir = WebSocketDir
		}
		script, err := Bootstrap(h, container, strings.Repeat("a", 64), 19001)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		bootstrap := strings.Index(script, "up -d --no-deps --force-recreate executor-network-bootstrap")
		policy := strings.Index(script, "bash '/etc/hephaestus-executor/apply-network.sh'")
		manager := strings.Index(script, `"${compose_up[@]}" executor-manager`)
		compat := strings.Index(script, `if [[ "$compose_help" == *--wait-timeout* ]]`)
		if bootstrap < 0 || policy <= bootstrap || manager <= policy || compat < 0 || compat > manager || strings.Index(script, "report verifying") <= manager || strings.Contains(script, "HEPHAESTUS_EXECUTOR_TOKEN") {
			t.Fatal("unsafe installation order or credentials")
		}
		if !strings.Contains(script, "up -d --no-deps --force-recreate --wait") {
			t.Fatal("manager start must not reuse a container bound to a removed network")
		}
		compose := between(script, "HEPH_EXECUTOR_COMPOSE")
		if _, err := exec.LookPath("docker"); err == nil && exec.Command("docker", "compose", "version").Run() == nil {
			check := exec.Command("docker", "compose", "-f", "-", "config", "--quiet")
			check.Stdin = strings.NewReader(compose)
			check.Env = append(check.Environ(), "HEPH_WEB_ROOT=/srv/hephaestus")
			if output, err := check.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, output)
			}
		}
		if container != "" {
			if !strings.Contains(compose, "${HEPH_WEB_ROOT:?}/data") || strings.Contains(compose, "executor-update") || !strings.Contains(compose, `target: "/work"`) {
				t.Fatal(compose)
			}
			if _, err := Bootstrap(h, "web;exit", strings.Repeat("b", 64), 19001); err == nil {
				t.Fatal("invalid container name accepted")
			}
		}
	}
}

func TestInstallCommandVerifiesBeforeRunning(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool)
		}
	}
	script := "echo verified-install"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(script)) }))
	defer server.Close()
	for _, expected := range []string{script, "unrelated"} {
		command := InstallCommand(expected, "", server.Listener.Addr().(*net.TCPAddr).Port, "test")
		if strings.Contains(command, "\n") {
			t.Fatal("command must be one line")
		}
		out, err := exec.Command("bash", "-c", strings.TrimPrefix(command, "sudo ")).CombinedOutput()
		if (err == nil) != (expected == script) || strings.Contains(string(out), "verified-install") != (expected == script) {
			t.Fatalf("%v: %s", err, out)
		}
	}
}
