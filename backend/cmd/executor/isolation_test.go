package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateIsolationRejectsControlPlaneEnvironment(t *testing.T) {
	root := t.TempDir()
	problems := validateIsolation(root, isolationEnvironment{env: []string{
		"HEPHAESTUS_EXECUTOR_TOKEN=executor",
		"HEPHAESTUS_PARSER_TOKEN=stale-parser",
		"HEPHAESTUS_EXECUTOR_SOCKET=/run/executor/executor.sock",
		"PATH=/usr/bin",
		"HEPHAESTUS_DB_PASSWORD=db",
		"HEPHAESTUS_JWT_SECRET=jwt",
		"HEPHAESTUS_CONFIG_DIR=/var/lib/hephaestus",
		"OPENAI_API_KEY=sk",
		"GITHUB_TOKEN=gh",
	}})
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"HEPHAESTUS_DB_PASSWORD", "HEPHAESTUS_JWT_SECRET", "HEPHAESTUS_CONFIG_DIR", "OPENAI_API_KEY", "GITHUB_TOKEN", "HEPHAESTUS_PARSER_TOKEN"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing problem for %s: %v", want, problems)
		}
	}
	for _, allowed := range []string{"HEPHAESTUS_EXECUTOR_TOKEN", "HEPHAESTUS_EXECUTOR_SOCKET"} {
		if strings.Contains(joined, allowed) {
			t.Errorf("own configuration rejected: %s: %v", allowed, problems)
		}
	}
}

func TestValidateIsolationAcceptsDedicatedWorkspace(t *testing.T) {
	root := t.TempDir()
	problems := validateIsolation(root, isolationEnvironment{
		env:          []string{"PATH=/usr/bin", "HEPHAESTUS_EXECUTOR_TOKEN=executor"},
		dockerSocket: filepath.Join(root, "no-docker.sock"),
		configDir:    filepath.Join(root, "no-config"),
	})
	if len(problems) != 0 {
		t.Fatalf("dedicated workspace rejected: %v", problems)
	}
}

func TestValidateIsolationRejectsContainerRoot(t *testing.T) {
	for _, root := range []string{"/", ".", ""} {
		if problems := validateIsolation(root, isolationEnvironment{}); len(problems) == 0 {
			t.Errorf("root %q accepted", root)
		}
	}
}

func TestValidateIsolationRejectsHostMounts(t *testing.T) {
	root := t.TempDir()
	socket := filepath.Join(root, "docker.sock")
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(root, "config")
	if err := os.Mkdir(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	problems := validateIsolation(root, isolationEnvironment{dockerSocket: socket, configDir: configDir, env: []string{"HEPHAESTUS_EXECUTOR_TOKEN=x"}})
	joined := strings.Join(problems, "\n")
	if !strings.Contains(joined, "docker socket") || !strings.Contains(joined, "config directory") {
		t.Fatalf("host mounts accepted: %v", problems)
	}
}

func TestListenUnixCreatesPrivateSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are not supported on Windows")
	}
	dir, err := os.MkdirTemp("", "heph")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	listener, err := listenUnix(path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket mode = %o, want 600", perm)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestIsHostRootBind(t *testing.T) {
	mountinfo := strings.Join([]string{
		"36 35 98:0 / /work rw,relatime - ext4 /dev/sdb rw",
		"37 35 98:1 /var/lib/docker/volumes/hephaestus-work/_data /data rw - ext4 /dev/sdb rw",
		"38 35 98:2 /tmp/heph-e2e/work /e2e rw - ext4 /dev/sdb rw",
		"39 35 98:3 / /work/sub rw - ext4 /dev/sdb rw",
	}, "\n")
	if !isHostRootBind([]byte(mountinfo), "/work") {
		t.Fatal("host root bind not detected")
	}
	for _, root := range []string{"/data", "/e2e", "/other"} {
		if isHostRootBind([]byte(mountinfo), root) {
			t.Errorf("false positive for %s", root)
		}
	}
}

func TestValidateIsolationRejectsHostRootMount(t *testing.T) {
	root := t.TempDir()
	mountinfo := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(mountinfo, []byte("36 35 98:0 / "+root+" rw - ext4 /dev/sdb rw\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	problems := validateIsolation(root, isolationEnvironment{mountInfo: mountinfo, env: []string{"HEPHAESTUS_EXECUTOR_TOKEN=x"}})
	if !strings.Contains(strings.Join(problems, "\n"), "bind mount of the host root") {
		t.Fatalf("host root mount accepted: %v", problems)
	}
}

func TestIsolationRequiresKernelRestrictions(t *testing.T) {
	dir := t.TempDir()
	env := isolationEnvironment{mountInfo: filepath.Join(dir, "mountinfo"), status: filepath.Join(dir, "status")}
	mount := "36 35 98:0 / / ro,relatime - overlay overlay rw\n37 36 98:1 /docker/volumes/test/_data " + dir + " rw - ext4 /dev/sdb rw"
	const status = "CapInh: 0\nCapPrm: 0\nCapEff: 0\nCapBnd: 0\nCapAmb: 0\nNoNewPrivs: 1"
	if len(validateIsolation(dir, env)) != 2 {
		t.Fatal("missing proc files must fail closed")
	}
	for _, tc := range []struct {
		name, m, s string
		valid      bool
	}{
		{"restricted", mount, status, true},
		{"writable", strings.Replace(mount, "ro,", "rw,", 1), status, false},
		{"absent root", "", status, false},
		{"net admin", mount, strings.Replace(status, "CapEff: 0", "CapEff: 1000", 1), false},
		{"net raw", mount, strings.Replace(status, "CapBnd: 0", "CapBnd: 2000", 1), true},
		{"sys admin", mount, strings.Replace(status, "CapEff: 0", "CapEff: 200000", 1), false},
		{"privilege escalation", mount, strings.Replace(status, "Privs: 1", "Privs: 0", 1), false},
		{"incomplete", mount, "NoNewPrivs: 1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(env.mountInfo, []byte(tc.m), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(env.status, []byte(tc.s), 0600); err != nil {
				t.Fatal(err)
			}
			if issues := validateIsolation(dir, env); (len(issues) == 0) != tc.valid {
				t.Fatalf("unexpected result %v", issues)
			}
		})
	}
}

func TestIsolationNeverLogsSecretValues(t *testing.T) {
	for _, key := range []string{"SIGNING_KEY", "DATABASE_URL", "TOKEN", "CLOUD_CREDENTIALS"} {
		issues := validateIsolation(t.TempDir(), isolationEnvironment{env: []string{key + "=sensitive-value"}})
		if len(issues) != 1 || strings.Contains(issues[0], "sensitive-value") {
			t.Fatalf("unsafe handling for %s", key)
		}
	}
}

func TestDedicatedWorkspaceMount(t *testing.T) {
	const base = `37 36 98:1 /docker/volumes/test/_data /work\040dir rw master:1 - ext4 /dev/sdb rw`
	for _, tc := range []struct {
		name, extra string
		want        bool
	}{
		{"dedicated", "", true},
		{"sibling", `38 36 98:1 /other /work\040dir2 rw - ext4 /dev/sdb rw`, true},
		{"nested", `38 37 98:1 /private /work\040dir/task/data ro - ext4 /dev/sdb ro`, false},
		{"stacked", base, false},
		{"malformed", "bad record", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dedicatedWorkspaceMount([]byte(base+"\n"+tc.extra), "/work dir"); got != tc.want {
				t.Fatalf("accepted=%v", got)
			}
		})
	}
	if dedicatedWorkspaceMount([]byte(base), "/missing") {
		t.Fatal("missing mount accepted")
	}
}

func TestProtectedRuntimePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets")
	env := isolationEnvironment{protectedPaths: []string{path}}
	if issues := validateIsolation(dir, env); len(issues) != 0 {
		t.Fatal(issues)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if issues := validateIsolation(dir, env); len(issues) != 1 {
		t.Fatalf("unexpected issues: %v", issues)
	}
}

func TestSocketDoesNotRemoveUnrelatedEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix sockets only")
	}
	path := filepath.Join(t.TempDir(), "executor.sock")
	if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if l, err := listenUnix(path); err == nil {
		l.Close()
		t.Fatal("replaced non-socket")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "preserve" {
		t.Fatal("entry removed")
	}
}
