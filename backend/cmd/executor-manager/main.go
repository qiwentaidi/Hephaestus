// Command executor-manager runs one executor container per task/session scope.
// It is a trusted host-side component: it needs the Docker API to create
// workers, but never executes target commands itself and holds no platform
// secret. Workers receive the task workspace and their own socket volume only;
// they never receive the Docker socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"hephaestus-backend/pkg/socketauth"
	"hephaestus-backend/pkg/version"
	"hephaestus-backend/pkg/workspace"
)

const (
	maxRequestBytes   = 1 << 20
	maxTimeoutMS      = 600000
	defaultImage      = "hephaestus-executor:local"
	defaultDockerSock = "/var/run/docker.sock"
)

type config struct {
	socket             string
	dockerSocket       string
	image              string
	network            string
	workMount          string
	workerSocketDir    string
	workVolume         string
	workerSocketVolume string
	socketUID          int
	socketGID          int
	memoryMB           int64
	cpuCores           float64
	pids               int
	maxWorkers         int
	idleTimeout        time.Duration
	startTimeout       time.Duration
	selfID             string
}

func envOr(getenv func(string) string, key, fallback string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return fallback
}

func loadConfig(getenv func(string) string) (config, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	cfg := config{
		socket:             strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_SOCKET")),
		dockerSocket:       envOr(getenv, "HEPHAESTUS_DOCKER_SOCKET", defaultDockerSock),
		image:              envOr(getenv, "HEPHAESTUS_EXECUTOR_WORKER_IMAGE", defaultImage),
		network:            strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_WORKER_NETWORK")),
		workMount:          filepath.Clean(envOr(getenv, "HEPHAESTUS_EXECUTOR_WORK_MOUNT", "/work")),
		workerSocketDir:    filepath.Clean(envOr(getenv, "HEPHAESTUS_EXECUTOR_WORKER_SOCKET_DIR", "/run/workers")),
		workVolume:         strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_WORK_VOLUME")),
		workerSocketVolume: strings.TrimSpace(getenv("HEPHAESTUS_EXECUTOR_WORKER_SOCKET_VOLUME")),
		selfID:             envOr(getenv, "HEPHAESTUS_DOCKER_CONTAINER_ID", hostname()),
		socketUID:          -1,
		socketGID:          -1,
	}
	if getenv("HEPHAESTUS_EXECUTOR_AUTH") != socketauth.Mode {
		return cfg, fmt.Errorf("executor-manager requires HEPHAESTUS_EXECUTOR_AUTH=%s", socketauth.Mode)
	}
	if cfg.socket == "" || !filepath.IsAbs(cfg.socket) {
		return cfg, fmt.Errorf("executor manager socket must be an absolute path")
	}
	if cfg.dockerSocket == "" || !filepath.IsAbs(cfg.dockerSocket) {
		return cfg, fmt.Errorf("docker socket must be an absolute path")
	}
	if cfg.image == "" {
		return cfg, fmt.Errorf("worker image is required")
	}
	if cfg.workMount == "" || !filepath.IsAbs(cfg.workMount) || cfg.workMount == string(filepath.Separator) {
		return cfg, fmt.Errorf("work mount must be a dedicated absolute directory")
	}
	if cfg.workerSocketDir == "" || !filepath.IsAbs(cfg.workerSocketDir) || cfg.workerSocketDir == string(filepath.Separator) {
		return cfg, fmt.Errorf("worker socket directory must be a dedicated absolute directory")
	}
	if workspace.Within(cfg.workMount, cfg.workerSocketDir) || workspace.Within(cfg.workerSocketDir, cfg.workMount) {
		return cfg, fmt.Errorf("worker socket directory and work mount must not overlap")
	}

	var err error
	if cfg.memoryMB, err = intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_MEMORY_MB", 512, 0, math.MaxInt64>>20); err != nil {
		return cfg, err
	}
	if cfg.cpuCores, err = floatFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_CPU_CORES", 1, 0, 1024); err != nil {
		return cfg, err
	}
	socketUID, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_SOCKET_UID", -1, 0, math.MaxInt32)
	if err != nil {
		return cfg, err
	}
	socketGID, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_SOCKET_GID", -1, 0, math.MaxInt32)
	if err != nil {
		return cfg, err
	}
	cfg.socketUID, cfg.socketGID = int(socketUID), int(socketGID)
	if (cfg.socketUID < 0) != (cfg.socketGID < 0) {
		return cfg, fmt.Errorf("HEPHAESTUS_EXECUTOR_SOCKET_UID and HEPHAESTUS_EXECUTOR_SOCKET_GID must be set together")
	}
	pids, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_PIDS", 64, 0, 1<<20)
	if err != nil {
		return cfg, err
	}
	cfg.pids = int(pids)
	maxWorkers, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_MAX", 16, 1, 4096)
	if err != nil {
		return cfg, err
	}
	cfg.maxWorkers = int(maxWorkers)
	idleSeconds, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_IDLE_SECONDS", 1800, 1, 7*24*3600)
	if err != nil {
		return cfg, err
	}
	cfg.idleTimeout = time.Duration(idleSeconds) * time.Second
	startSeconds, err := intFromEnv(getenv, "HEPHAESTUS_EXECUTOR_WORKER_START_SECONDS", 20, 1, 600)
	if err != nil {
		return cfg, err
	}
	cfg.startTimeout = time.Duration(startSeconds) * time.Second
	return cfg, nil
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

func intFromEnv(getenv func(string) string, key string, fallback, min, max int64) (int64, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < min || value > max {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", key, min, max)
	}
	return value, nil
}

func floatFromEnv(getenv func(string) string, key string, fallback, min, max float64) (float64, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < min || value > max {
		return 0, fmt.Errorf("%s must be a number between %v and %v", key, min, max)
	}
	return value, nil
}

func findMount(mounts []containerMount, destination string) (containerMount, error) {
	want := filepath.Clean(destination)
	for _, mount := range mounts {
		if filepath.Clean(mount.Destination) != want {
			continue
		}
		switch mount.Type {
		case "volume":
			if mount.Name == "" {
				return containerMount{}, fmt.Errorf("mount %s has no volume name", destination)
			}
		case "bind":
			if mount.Source == "" {
				return containerMount{}, fmt.Errorf("mount %s has no bind source", destination)
			}
		default:
			return containerMount{}, fmt.Errorf("mount %s has unsupported type %q", destination, mount.Type)
		}
		mount.Destination = want
		return mount, nil
	}
	return containerMount{}, fmt.Errorf("manager container does not mount %s", destination)
}

func discoverDeployment(ctx context.Context, cfg config, docker dockerOps) (deployment, error) {
	var mounts []containerMount
	var err error
	if cfg.workVolume == "" || cfg.workerSocketVolume == "" {
		if cfg.selfID == "" {
			return deployment{}, fmt.Errorf("manager container id is unavailable")
		}
		mounts, err = docker.InspectMounts(ctx, cfg.selfID)
		if err != nil {
			return deployment{}, fmt.Errorf("inspect manager mounts: %w", err)
		}
	}
	work := containerMount{Type: "volume", Name: cfg.workVolume, Destination: cfg.workMount}
	if work.Name == "" {
		if work, err = findMount(mounts, cfg.workMount); err != nil {
			return deployment{}, err
		}
	}
	socket := containerMount{Type: "volume", Name: cfg.workerSocketVolume, Destination: cfg.workerSocketDir}
	if socket.Name == "" {
		if socket, err = findMount(mounts, cfg.workerSocketDir); err != nil {
			return deployment{}, err
		}
	}
	network := cfg.network
	if network == "" {
		names, err := docker.NetworkNames(ctx, executorNetworkLabel)
		if err != nil {
			return deployment{}, err
		}
		if len(names) != 1 {
			return deployment{}, fmt.Errorf("expected exactly one executor network labelled %s, found %d; set HEPHAESTUS_EXECUTOR_WORKER_NETWORK", executorNetworkLabel, len(names))
		}
		network = names[0]
	}
	if _, err := docker.ImageID(ctx, cfg.image); err != nil {
		return deployment{}, fmt.Errorf("worker image %q is unavailable: %w", cfg.image, err)
	}
	return deployment{
		image:       cfg.image,
		network:     network,
		owner:       deploymentOwner(work, socket),
		workMount:   work,
		socketMount: socket,
	}, nil
}

func listenUnix(path string) (net.Listener, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("executor manager socket must be an absolute path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket entry")
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func main() {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("executor-manager configuration: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	docker := newDockerCLI(cfg.dockerSocket)
	dep, err := discoverDeployment(ctx, cfg, docker)
	if err != nil {
		log.Fatalf("executor-manager discovery: %v", err)
	}
	manager := newWorkerManager(cfg, dep, docker)
	startupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = manager.recover(startupCtx)
	cancel()
	if err != nil {
		log.Fatalf("executor-manager startup cleanup: %v", err)
	}
	manager.startReaper()

	listener, err := listenUnix(cfg.socket)
	if err != nil {
		log.Fatalf("listen on executor manager socket: %v", err)
	}
	token, err := socketauth.Publish(cfg.socket)
	if err != nil {
		listener.Close()
		log.Fatal(err)
	}
	if err := chownPublishedSocket(cfg); err != nil {
		listener.Close()
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	var active atomic.Int64
	mux.HandleFunc("GET /v1/version", func(w http.ResponseWriter, r *http.Request) {
		if !authorizedRequest(r, token) {
			http.Error(w, "unauthorized", 401)
			return
		}
		info := map[string]any{"version": version.Version, "mode": "worker", "arch": runtime.GOARCH, "active": active.Load()}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		self, e1 := docker.run(ctx, "inspect", "--format", "{{.Image}}", cfg.selfID)
		worker, e2 := docker.ImageID(ctx, cfg.image)
		info["workerMatches"] = e1 == nil && e2 == nil && self != "" && self == worker

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("POST /v1/runs", func(w http.ResponseWriter, r *http.Request) {
		active.Add(1)
		defer active.Add(-1)
		manager.handleRuns(w, r, token)
	})
	server := &http.Server{
		Addr:              "unix",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      maxTimeoutMS*time.Millisecond + 30*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	log.Printf("executor-manager listening on %s (workers=%s network=%s owner=%s memory=%dMiB cpu=%.2f pids=%d max=%d idle=%s)",
		cfg.socket, dep.image, dep.network, dep.owner, cfg.memoryMB, cfg.cpuCores, cfg.pids, cfg.maxWorkers, cfg.idleTimeout)

	var runErr error
	select {
	case <-ctx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 20*time.Second)
		_ = server.Shutdown(shutdownCtx)
		shutdownCancel()
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = err
			log.Printf("executor-manager server: %v", err)
		}
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
	if err := manager.close(cleanupCtx); err != nil {
		log.Printf("executor-manager worker cleanup: %v", err)
		if runErr == nil {
			runErr = err
		}
	}
	cleanupCancel()
	if runErr != nil {
		os.Exit(1)
	}
}

// chownPublishedSocket lets a native backend running as a non-root user read
// the manager's 0600 socket and session files. It is opt-in: compose-managed
// deployments leave both variables unset. Workers and the manager itself keep
// running as root so worker NET_RAW access for authorized target scanning is
// unchanged.
func chownPublishedSocket(cfg config) error {
	if cfg.socketUID < 0 {
		return nil
	}
	for _, path := range []string{cfg.socket, cfg.socket + ".session"} {
		if err := os.Chown(path, cfg.socketUID, cfg.socketGID); err != nil {
			return fmt.Errorf("chown executor-manager socket file %s: %w", path, err)
		}
	}
	return nil
}
