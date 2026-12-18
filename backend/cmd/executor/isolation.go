package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The executor is expected to be compromised by target code: a honeypot payload
// that reaches this container gets root here, and that is acceptable. What is
// not acceptable is the container being able to read operator data. These
// checks fail the process at startup instead of trusting the deployment to get
// the mounts and environment right.
type isolationEnvironment struct {
	env            []string
	dockerSocket   string
	protectedPaths []string
	configDir      string
	mountInfo      string
	status         string
}

func defaultIsolationEnvironment() isolationEnvironment {
	return isolationEnvironment{
		env:          os.Environ(),
		dockerSocket: "/var/run/docker.sock",
		protectedPaths: []string{
			"/run/docker.sock", "/run/containerd/containerd.sock", "/run/podman/podman.sock",
			"/run/crio/crio.sock", "/run/secrets", "/var/run/secrets/kubernetes.io/serviceaccount",
		},
		configDir: "/var/lib/hephaestus",
		mountInfo: "/proc/self/mountinfo",
		status:    "/proc/self/status",
	}
}

// These checks detect deployment mistakes. They cannot establish volume provenance.
func validateIsolation(root string, lookup isolationEnvironment) []string {
	var problems []string
	root = filepath.Clean(strings.TrimSpace(root))
	if !filepath.IsAbs(root) || root == string(filepath.Separator) {
		problems = append(problems, "executor root must be a dedicated directory, not the container root")
	}

	for _, entry := range lookup.env {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		upper := strings.ToUpper(name)
		switch {
		case upper == "HEPHAESTUS_EXECUTOR_TOKEN",
			upper == "HEPHAESTUS_EXECUTOR_SOCKET",
			upper == "HEPHAESTUS_EXECUTOR_ROOT", upper == "HEPHAESTUS_EXECUTOR_ADDR":
			continue
		case strings.HasPrefix(upper, "HEPHAESTUS_DB_"),
			strings.HasPrefix(upper, "HEPHAESTUS_JWT"),
			strings.HasPrefix(upper, "HEPHAESTUS_CONFIG"),
			upper == "HEPHAESTUS_DATA_DIR",
			strings.Contains(upper, "PASSWORD"),
			strings.Contains(upper, "SECRET"),
			strings.HasSuffix(upper, "_KEY"),
			upper == "TOKEN", upper == "DATABASE_URL", upper == "AWS_SESSION_TOKEN",
			strings.HasSuffix(upper, "_CREDENTIALS"),
			strings.Contains(upper, "API_KEY"),
			strings.Contains(upper, "PRIVATE_KEY"),
			strings.Contains(upper, "ACCESS_KEY"),
			strings.Contains(upper, "_TOKEN"):
			problems = append(problems, name+" looks like a control-plane secret")
		}
	}

	// A bind mount of the host root looks like a workspace from inside the
	// container but is the whole filesystem. The mountinfo root field for such a
	// bind is "/" while a volume has /var/lib/docker/volumes/... and a normal
	// host directory bind has its own path.
	if lookup.mountInfo != "" {
		data, err := os.ReadFile(lookup.mountInfo)
		if err != nil || !readOnlyRoot(data) {
			problems = append(problems, "cannot verify read-only root filesystem")
		}
		if err == nil && !dedicatedWorkspaceMount(data, root) {
			problems = append(problems, "require a dedicated workspace mount without nested mounts")
		}
		if isHostRootBind(data, root) {
			problems = append(problems, "executor root is a bind mount of the host root")
		}
	}
	if lookup.status != "" {
		data, err := os.ReadFile(lookup.status)
		if err != nil || !restrictedProcess(data) {
			problems = append(problems, "require no-new-privileges and no Linux capabilities except CAP_NET_RAW")
		}
	}
	if lookup.dockerSocket != "" {
		if _, err := os.Lstat(lookup.dockerSocket); !os.IsNotExist(err) {
			problems = append(problems, "docker socket is visible to the executor")
		}
	}
	for _, path := range lookup.protectedPaths {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			problems = append(problems, "protected runtime socket or secret path is visible: "+path)
		}
	}
	if lookup.configDir != "" {
		if _, err := os.Lstat(lookup.configDir); !os.IsNotExist(err) {
			problems = append(problems, "platform config directory is visible to the executor")
		}
	}
	return problems
}

// isHostRootBind reports whether mountinfo contains root as a mount point whose
// filesystem root is "/", i.e. a bind mount of the host root filesystem.
func isHostRootBind(mountinfo []byte, root string) bool {
	root = filepath.Clean(root)
	for _, line := range strings.Split(string(mountinfo), "\n") {
		fields := strings.Fields(line)
		// id parent major:minor root mountpoint options [optional...] - fstype source superopts
		if len(fields) < 7 {
			continue
		}
		if filepath.Clean(mountUnescape.Replace(fields[4])) != root {
			continue
		}
		if fields[3] == "/" {
			return true
		}
	}
	return false
}

// Use per-mount flags, since the backing filesystem can still be writable.
func readOnlyRoot(data []byte) bool {
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[4] != "/" {
			continue
		}
		flags := strings.Split(f[5], ",")
		if !slices.Contains(flags, "ro") || slices.Contains(flags, "rw") {
			return false
		}
		found = true
	}
	return found
}

func restrictedProcess(data []byte) bool {
	// CAP_NET_RAW is required for SYN/UDP/ICMP testing. No other capability
	// (notably not CAP_NET_ADMIN, CAP_SYS_ADMIN, CAP_SYS_PTRACE or CAP_SYS_MODULE)
	// may remain.
	const capNetRaw = uint64(1) << 13
	required := map[string]bool{"CapInh": true, "CapPrm": true, "CapEff": true, "CapBnd": true, "CapAmb": true, "NoNewPrivs": true}
	for _, line := range strings.Split(string(data), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok || !required[key] {
			continue
		}
		val = strings.TrimSpace(val)
		if key == "NoNewPrivs" {
			if val != "1" {
				return false
			}
		} else if bits, err := strconv.ParseUint(val, 16, 64); err != nil || bits&^capNetRaw != 0 {
			return false
		}
		delete(required, key)
	}
	return len(required) == 0
}

// Linux mountinfo escapes whitespace and backslashes in path fields.
var mountUnescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")

// An extra mount under a task directory could expose files from another
// filesystem even when every path component stays beneath the workspace.
func dedicatedWorkspaceMount(data []byte, root string) bool {
	found := false
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || !slices.Contains(fields[6:len(fields)-3], "-") {
			return false
		}
		target := filepath.Clean(mountUnescape.Replace(fields[4]))
		if target == root {
			if found {
				return false
			}
			found = true
		} else if strings.HasPrefix(target, root+string(filepath.Separator)) {
			return false
		}
	}
	return found
}
