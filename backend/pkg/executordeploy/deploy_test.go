package executordeploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func testHost() Host {
	return Host{
		DataDir:      "/srv/hephaestus/data",
		SocketDir:    DefaultSocketDir,
		Image:        "ghcr.io/qiwentaidi/hephaestus-executor:v4.0.4",
		DockerSocket: DefaultDockerSock,
		UID:          1001,
		GID:          1002,
	}
}

func TestBuildProducesSelfContainedCommand(t *testing.T) {
	plan, err := Build(testHost())
	if err != nil {
		t.Fatal(err)
	}
	if plan.ExecutorURL != "unix:///run/hephaestus-executor/executor.sock" {
		t.Fatalf("unexpected executor URL: %q", plan.ExecutorURL)
	}
	for _, want := range []string{
		"sudo bash <<'HEPHAESTUS_EXECUTOR_DEPLOY'",
		"HEPHAESTUS_EXECUTOR_AUTH: socket-session",
		"HEPHAESTUS_EXECUTOR_WORK_MOUNT: \"/srv/hephaestus/data\"",
		`HEPHAESTUS_EXECUTOR_SOCKET_UID: "1001"`,
		`HEPHAESTUS_EXECUTOR_SOCKET_GID: "1002"`,
		"ghcr.io/qiwentaidi/hephaestus-executor:v4.0.4",
		"bash '/etc/hephaestus-executor/apply-network.sh'",
		"HEPH_EXECUTOR_NETWORK_POLICY",
	} {
		if !strings.Contains(plan.Command, want) {
			t.Errorf("generated command is missing %q", want)
		}
	}
	if strings.Contains(plan.Command, "HEPHAESTUS_EXECUTOR_TOKEN") {
		t.Fatal("generated command must not embed a static token")
	}

	compose := between(plan.Command, "HEPH_EXECUTOR_COMPOSE")
	var parsed struct {
		Services map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(compose), &parsed); err != nil {
		t.Fatalf("generated compose is not valid YAML: %v", err)
	}
	if parsed.Services["executor-manager"] == nil {
		t.Fatal("generated compose has no executor-manager service")
	}
}

func TestBuildEscapesDollarSignsInCompose(t *testing.T) {
	host := testHost()
	host.DataDir = "/srv/hep $project/data"
	plan, err := Build(host)
	if err != nil {
		t.Fatal(err)
	}
	want := `HEPHAESTUS_EXECUTOR_WORK_MOUNT: "/srv/hep $$project/data"`
	if !strings.Contains(plan.Command, want) {
		t.Fatalf("compose interpolation was not escaped: %q", plan.Command)
	}
}

func TestBuildValidatesHost(t *testing.T) {
	for name, mutate := range map[string]func(*Host){
		"relative data dir":    func(h *Host) { h.DataDir = "relative/data" },
		"root data dir":        func(h *Host) { h.DataDir = "/" },
		"relative socket dir":  func(h *Host) { h.SocketDir = "relative/run" },
		"missing image":        func(h *Host) { h.Image = " " },
		"relative docker sock": func(h *Host) { h.DockerSocket = "docker.sock" },
		"newline in data path": func(h *Host) { h.DataDir = "/srv/heph\n/data" },
		"negative uid":         func(h *Host) { h.UID = -1 },
	} {
		host := testHost()
		mutate(&host)
		if _, err := Build(host); err == nil {
			t.Errorf("%s: Build accepted invalid host", name)
		}
	}
}

func TestGeneratedScriptsHaveValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}
	plan, err := Build(testHost())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(plan.Command)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated command is not valid bash: %v\n%s", err, out)
	}
	cmd = exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(applyNetworkPolicy)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("embedded network policy is not valid bash: %v\n%s", err, out)
	}
}

func TestEmbeddedNetworkPolicyMatchesDeployScript(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "executor-network", "apply.sh"))
	if os.IsNotExist(err) {
		t.Skip("repository deploy script is not available in this checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != applyNetworkPolicy {
		t.Fatal("backend/pkg/executordeploy/apply_network.sh is out of sync with deploy/executor-network/apply.sh")
	}
}

func between(command, marker string) string {
	start := strings.Index(command, "<<'"+marker+"'\n")
	if start < 0 {
		return ""
	}
	start += len("<<'" + marker + "'\n")
	end := strings.Index(command[start:], "\n"+marker)
	if end < 0 {
		return ""
	}
	return command[start : start+end]
}
