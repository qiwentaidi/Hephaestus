// Package executordeploy builds the self-contained command used by the
// Execution Environment settings page to deploy an isolated executor next to a
// native Linux Hephaestus server.
package executordeploy

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Keep apply_network.sh in sync with deploy/executor-network/apply.sh.
// It is embedded so the generated command works for a downloaded binary.
//
//go:embed apply_network.sh
var applyNetworkPolicy string

const (
	// DefaultSocketDir is the host directory shared with the executor manager.
	// It is deliberately outside the task workspace and outside /tmp.
	DefaultSocketDir   = "/run/hephaestus-executor"
	DefaultDockerSock  = "/var/run/docker.sock"
	DefaultExecutorImg = "ghcr.io/qiwentaidi/hephaestus-executor:latest"

	socketName      = "executor.sock"
	composeFile     = "/etc/hephaestus-executor/docker-compose.yml"
	policyFile      = "/etc/hephaestus-executor/apply-network.sh"
	deployDelimiter = "HEPHAESTUS_EXECUTOR_DEPLOY"
)

// Host describes the native Linux host that will run the executor. Paths are
// host paths. The executor manager mounts DataDir at the same absolute path so
// the backend's task workdirs and the worker containers agree.
type Host struct {
	DataDir      string
	WebContainer bool
	SocketDir    string
	Image        string
	DockerSocket string
	UID          int
	GID          int
}

// Plan is the generated deployment command and the matching connection
// settings the settings page should save.
type Plan struct {
	ExecutorURL string
	Command     string
}

// ExecutorURL returns the backend-facing Unix socket URL for a host directory.
func ExecutorURL(socketDir string) string {
	return "unix://" + filepath.Join(filepath.Clean(socketDir), socketName)
}

// Build validates host input and returns a command that can be copied into a
// root shell. The generated command is self-contained: it writes a Compose
// project and the host network policy, starts the manager, and applies the
// policy. Credentials are never embedded; socket-session files are generated
// and rotated by the running processes.
func Build(host Host) (Plan, error) {
	if err := validate(host); err != nil {
		return Plan{}, err
	}
	host.DataDir = filepath.Clean(host.DataDir)
	host.SocketDir = filepath.Clean(host.SocketDir)
	host.DockerSocket = filepath.Clean(host.DockerSocket)
	host.Image = strings.TrimSpace(host.Image)

	workMount := yamlString(host.DataDir)
	dataSource, socketSource := yamlString(host.DataDir), yamlString(host.SocketDir)
	if host.WebContainer {
		workMount = yamlString("/work")
		dataSource = `"${HEPH_WEB_ROOT:?}/data"`
		socketSource = `"${HEPH_WEB_ROOT:?}/executor-ipc"`
	}
	compose := fmt.Sprintf(composeTemplate,
		yamlString(host.Image),
		yamlString(host.Image),
		yamlString(host.Image),
		workMount,
		host.UID,
		host.GID,
		yamlString(host.DockerSocket),
		dataSource,
		workMount,
		socketSource,
	)
	// Only the manager needs to publish credentials into the backend user's
	// private IPC directory. Worker capabilities remain unchanged.
	if host.UID != 0 || host.GID != 0 {
		compose = strings.Replace(compose, "cap_drop: [ALL]", "cap_drop: [ALL]\n    cap_add: [CHOWN, DAC_OVERRIDE]", 1)
	}
	socketDir := shellQuote(host.SocketDir)
	if host.WebContainer {
		socketDir = `"$HEPH_WEB_ROOT/executor-ipc"`
	}
	script := fmt.Sprintf(scriptTemplate,
		socketDir,
		host.UID,
		host.GID,
		socketDir,
		shellQuote(composeFile),
		compose,
		policyFile,
		applyNetworkPolicy,
		policyFile,
		shellQuote(composeFile),
		shellQuote(policyFile),
	)
	command := "sudo bash <<'" + deployDelimiter + "'\n" + script + deployDelimiter + "\n"
	return Plan{ExecutorURL: ExecutorURL(host.SocketDir), Command: command}, nil
}

func validate(host Host) error {
	if host.UID < 0 || host.GID < 0 {
		return fmt.Errorf("invalid socket owner")
	}
	if !filepath.IsAbs(host.DataDir) || filepath.Clean(host.DataDir) == "/" {
		return fmt.Errorf("data directory must be an absolute, dedicated path")
	}
	if !filepath.IsAbs(host.SocketDir) || filepath.Clean(host.SocketDir) == "/" {
		return fmt.Errorf("socket directory must be an absolute, dedicated path")
	}
	if !filepath.IsAbs(host.DockerSocket) {
		return fmt.Errorf("docker socket must be an absolute path")
	}
	if strings.TrimSpace(host.Image) == "" {
		return fmt.Errorf("executor image is required")
	}
	for _, value := range []string{host.DataDir, host.SocketDir, host.DockerSocket, host.Image} {
		if strings.ContainsAny(value, "\x00\r\n") {
			return fmt.Errorf("deployment path or image contains a line break or NUL")
		}
	}
	return nil
}

// yamlString renders a safe double-quoted YAML scalar. Compose also expands
// $VAR in scalar values, so dollar signs are escaped for Compose as $$.
func yamlString(value string) string {
	quoted := strconv.Quote(value)
	return strings.ReplaceAll(quoted, "$", "$$")
}

// shellQuote renders a single-quoted POSIX shell word.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

const scriptTemplate = `#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "This deployment command must run as root (use sudo)." >&2
  exit 1
fi
command -v docker >/dev/null 2>&1 || { echo "Docker is required." >&2; exit 1; }
docker compose version >/dev/null 2>&1 || { echo "Docker Compose V2 is required." >&2; exit 1; }

install -d -m 0755 /etc/hephaestus-executor
install -d -m 0700 %s
chown %d:%d %s

cat > %s <<'HEPH_EXECUTOR_COMPOSE'
%s
HEPH_EXECUTOR_COMPOSE

cat > %s <<'HEPH_EXECUTOR_NETWORK_POLICY'
%s
HEPH_EXECUTOR_NETWORK_POLICY
chmod 0755 %s

compose=%s
docker compose -f "$compose" up -d --no-deps --force-recreate executor-network-bootstrap
bash %s
compose_up=(docker compose -f "$compose" up -d --no-deps --force-recreate --wait)
compose_help=$(docker compose up --help 2>/dev/null || true)
if [[ "$compose_help" == *--wait-timeout* ]]; then
  compose_up+=(--wait-timeout 120)
elif command -v timeout >/dev/null 2>&1; then
  compose_up=(timeout 120 "${compose_up[@]}")
fi
"${compose_up[@]}" executor-manager

echo "Executor is starting. Return to Hephaestus and wait for the connection check."
`

const composeTemplate = `name: hephaestus-executor

services:
  executor-network-bootstrap:
    image: %s
    entrypoint: ["/bin/true"]
    networks:
      - executor-egress
    restart: "no"

  executor-manager:
    image: %s
    entrypoint: ["/usr/local/bin/executor-manager"]
    environment:
      HEPHAESTUS_EXECUTOR_AUTH: socket-session
      HEPHAESTUS_EXECUTOR_SOCKET: /run/executor/executor.sock
      HEPHAESTUS_EXECUTOR_WORKER_IMAGE: %s
      HEPHAESTUS_EXECUTOR_WORK_MOUNT: %s
      HEPHAESTUS_EXECUTOR_WORKER_SOCKET_DIR: /run/workers
      HEPHAESTUS_EXECUTOR_SOCKET_UID: "%d"
      HEPHAESTUS_EXECUTOR_SOCKET_GID: "%d"
    volumes:
      - type: bind
        source: %s
        target: /var/run/docker.sock
      - type: bind
        source: %s
        target: %s
        read_only: true
      - type: bind
        source: %s
        target: /run/executor
      - executor-worker-sock:/run/workers
    read_only: true
    tmpfs:
      - /tmp:size=64m,nosuid,nodev
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    init: true
    pids_limit: 128
    mem_limit: 256m
    cpus: 0.5
    restart: unless-stopped
    stop_grace_period: 30s
    healthcheck:
      test: ["CMD-SHELL", "test -S /run/executor/executor.sock && test -s /run/executor/executor.sock.session && curl -sf --unix-socket /run/executor/executor.sock http://unix/healthz >/dev/null"]
      interval: 15s
      timeout: 5s
      retries: 5
      start_period: 10s

networks:
  executor-egress:
    labels:
      com.hephaestus.executor: "true"
    driver_opts:
      com.docker.network.bridge.name: heph-exec-net
      com.docker.network.bridge.enable_icc: "false"

volumes:
  executor-worker-sock:
`
