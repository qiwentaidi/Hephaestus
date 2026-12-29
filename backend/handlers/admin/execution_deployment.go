package admin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/execution"
	"hephaestus-backend/pkg/executordeploy"
	"hephaestus-backend/pkg/toolruntime"
)

func deploymentDockerSocket() string {
	if value := strings.TrimSpace(os.Getenv("HEPHAESTUS_DOCKER_SOCKET")); value != "" {
		return value
	}
	if host := strings.TrimSpace(os.Getenv("DOCKER_HOST")); host != "" {
		if socket, ok := strings.CutPrefix(host, "unix://"); ok {
			return socket
		}
		// A TCP Docker endpoint is not a socket that the generated Compose
		// manager can bind into its container.
		return ""
	}
	return executordeploy.DefaultDockerSock
}

func runningInContainer() bool {
	for _, path := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return os.Getenv("container") != "" || os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}

type deploymentEvent struct {
	Phase string `json:"phase"`
	At    int64  `json:"at"`
}
type deploymentView struct {
	Events    []deploymentEvent `json:"events,omitempty"`
	Available bool              `json:"available"`
	Reason    string            `json:"reason,omitempty"`
	Container bool              `json:"container"`
	Command   string            `json:"command,omitempty"`
	Phase     string            `json:"phase,omitempty"`
	Expires   int64             `json:"expires,omitempty"`
}
type installSession struct {
	view                  deploymentView
	initial               execution.Effective
	host                  executordeploy.Host
	mode                  execution.Mode
	nonce, ticket, script string
	server                *http.Server
	deadline              time.Time
	release               func()
}

func (s *installSession) phase(next string) {
	if s.view.Phase == next {
		return
	}
	s.view.Phase = next
	s.view.Events = append(s.view.Events, deploymentEvent{Phase: next, At: time.Now().UnixMilli()})
}

var deploymentMu sync.Mutex
var installation *installSession

func deploymentActive() bool {
	return installation != nil && (installation.view.Phase == "installing" || installation.view.Phase == "verifying")
}
func hostForDeployment(s execution.Effective) (executordeploy.Host, string, string) {
	return hostForDeploymentFor(s, runtime.GOOS, os.Getuid(), os.Getgid(), runningInContainer())
}

func hostForDeploymentFor(s execution.Effective, goos string, uid, gid int, webContainer bool) (executordeploy.Host, string, string) {
	var h executordeploy.Host
	if s.EndpointSource == execution.SourceEnv || s.ModeSource == execution.SourceEnv && s.Mode == execution.ModeLocal {
		return h, "", "environment"
	}
	if goos != "linux" {
		return h, "", "not_linux"
	}
	h.WebContainer = webContainer
	h.DataDir = filepath.Clean(config.GetDataDir())
	h.SocketDir = executordeploy.DefaultSocketDir
	h.DockerSocket = deploymentDockerSocket()
	h.Image = strings.TrimSpace(os.Getenv("HEPHAESTUS_EXECUTOR_IMAGE"))
	if h.Image == "" {
		h.Image = executordeploy.DefaultExecutorImg
	}
	h.UID, h.GID = uid, gid
	container := ""
	if h.WebContainer {
		container, _ = os.Hostname()
		h.SocketDir = executordeploy.WebSocketDir
		h.DockerSocket = executordeploy.DefaultDockerSock
		if container == "" || h.DataDir != executordeploy.WebDataDir || config.GetConfigBaseDir() != "/var/lib/hephaestus" {
			return h, "", "container"
		}
	}
	if s.ExecutorURL != "" && (s.ExecutorURL != executordeploy.ExecutorURL(h.SocketDir) || s.ExecutorAuth != execution.AuthSocketSession) {
		return h, "", "external"
	}
	if h.DockerSocket == "" {
		return h, "", "docker_unavailable"
	}
	// Workers run as uid 0 without DAC_OVERRIDE, so they can only use task
	// workspaces created by a root backend. Fail before installing instead of
	// reporting a connection that breaks on the first command.
	if h.UID != 0 {
		return h, container, "permission"
	}
	return h, container, ""
}

func GetExecutionDeploymentPlanHandler(c *gin.Context) {
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	c.Header("Cache-Control", "no-store")
	h, _, reason := hostForDeployment(execution.EffectiveSettings())
	v := deploymentView{Available: reason == "", Reason: reason, Container: h.WebContainer}
	if installation != nil && (deploymentActive() || installation.view.Phase == "waiting" || c.Query("status") == "1") {
		v = installation.view
	}
	c.JSON(200, gin.H{"success": true, "data": v})
}

func secretID() string { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func BeginExecutionDeployment(c *gin.Context) {
	var request struct {
		Mode execution.Mode `json:"mode"`
	}
	if c.ShouldBindJSON(&request) != nil || (request.Mode != execution.ModeAuto && request.Mode != execution.ModeIsolated) {
		c.JSON(400, gin.H{"error": "invalid_mode"})
		return
	}
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	c.Header("Cache-Control", "no-store")
	s := execution.EffectiveSettings()
	h, container, reason := hostForDeployment(s)
	if reason != "" {
		c.JSON(409, gin.H{"error": reason})
		return
	}
	if deploymentActive() {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	if updatingExecutor() {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	if s.ExecutorURL != "" {
		if busy, err := executorBusy(c.Request.Context()); err != nil || busy {
			c.JSON(409, gin.H{"error": "busy"})
			return
		}
	}
	session := &installSession{initial: s, host: h, mode: request.Mode, nonce: secretID(), ticket: secretID()}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		c.JSON(500, gin.H{"error": "listener"})
		return
	}
	script, err := executordeploy.Bootstrap(h, container, session.nonce, ln.Addr().(*net.TCPAddr).Port)
	if err != nil {
		ln.Close()
		c.JSON(400, gin.H{"error": "invalid_host"})
		return
	}
	session.script = script
	if installation != nil {
		installation.server.Close()
	}
	installation = session
	session.deadline = time.Now().Add(15 * time.Minute)
	session.view = deploymentView{Available: true, Container: h.WebContainer, Expires: session.deadline.UnixMilli(), Command: executordeploy.InstallCommand(script, container, ln.Addr().(*net.TCPAddr).Port, session.ticket)}
	session.phase("waiting")
	session.server = &http.Server{Handler: http.HandlerFunc(session.download), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 3 * time.Second}
	go session.server.Serve(ln)
	go session.watch()
	c.JSON(200, gin.H{"success": true, "data": session.view})
}

func updatingExecutor() bool { upgrade.Lock(); defer upgrade.Unlock(); return upgrade.running }

func (s *installSession) download(w http.ResponseWriter, r *http.Request) {
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	if installation == s && r.Method == "GET" && s.view.Phase == "installing" && time.Now().Before(s.deadline) {
		switch r.URL.Path {
		case "/" + s.nonce + "/failed":
			s.finish("failed")
			w.WriteHeader(200)
			return
		case "/" + s.nonce + "/verifying":
			s.phase("verifying")
			s.deadline = time.Now().Add(90 * time.Second)
			w.WriteHeader(200)
			return
		}
	}
	if installation != s || r.Method != "GET" || r.URL.Path != "/"+s.ticket || s.view.Phase != "waiting" || !time.Now().Before(s.deadline) || execution.EffectiveSettings() != s.initial {
		http.NotFound(w, r)
		return
	}
	if updatingExecutor() {
		http.Error(w, "update active", 409)
		return
	}
	if s.initial.ExecutorURL != "" {
		if busy, err := executorBusy(r.Context()); busy || err != nil {
			http.Error(w, "tasks active", 409)
			return
		}
	}
	done, ok := toolruntime.TryExecutorMaintenance()
	if !ok {
		http.Error(w, "executor busy", 409)
		return
	}
	s.release = done
	s.phase("installing")
	s.view.Command = ""
	s.deadline = time.Now().Add(15 * time.Minute)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(s.script))
	s.script = ""
}

func (s *installSession) watch() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	defer s.server.Close()
	for range ticker.C {
		deploymentMu.Lock()
		finished := s.tick()
		deploymentMu.Unlock()
		if finished {
			return
		}
	}
}
func (s *installSession) finish(phase string) bool {
	s.phase(phase)
	s.view.Command = ""
	s.script = ""
	if s.release != nil {
		s.release()
		s.release = nil
	}
	return true
}

func (s *installSession) tick() bool {
	if installation != s {
		return true
	}
	if s.view.Phase == "failed" {
		return true
	}
	if time.Now().After(s.deadline) {
		return s.finish("timeout")
	}
	if execution.EffectiveSettings() != s.initial {
		return s.finish("changed")
	}
	if s.view.Phase != "verifying" {
		return false
	}
	url := executordeploy.ExecutorURL(s.host.SocketDir)
	client, err := toolruntime.NewExecutorFromConfig(url, execution.AuthSocketSession, "")
	if err != nil {
		return s.finish("failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	info, err := client.Info(ctx)
	if err != nil {
		return false
	}
	if info.Legacy || info.Mode != "worker" || info.WorkerMatches == nil || !*info.WorkerMatches {
		return false
	}
	next := execution.Stored()
	next.ExecutorURL, next.ExecutorToken, next.ExecutorAuth = url, "", execution.AuthSocketSession
	if s.initial.ModeSource != execution.SourceEnv {
		next.Mode = s.mode
	}
	if err := persistExecution(next); err != nil {
		return s.finish("failed")
	}

	return s.finish("connected")
}

func UnbindExecution(c *gin.Context) {
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	s := execution.EffectiveSettings()
	if s.EndpointSource == execution.SourceEnv || (s.ModeSource == execution.SourceEnv && s.Mode == execution.ModeAuto) || deploymentActive() || updatingExecutor() {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	if busy, err := executorBusy(c.Request.Context()); err != nil || busy {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	release, ok := toolruntime.TryExecutorMaintenance()
	if !ok {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	defer release()
	if installation != nil {
		installation.server.Close()
		installation = nil
	}
	// Unbinding must never turn an isolated task into an unsandboxed run.
	next := execution.Stored()
	next.ExecutorURL, next.ExecutorToken, next.ExecutorAuth = "", "", execution.AuthToken
	if next.Mode == execution.ModeAuto {
		next.Mode = execution.ModeIsolated
	}
	if err := persistExecution(next); err != nil {
		c.JSON(500, gin.H{"error": "save_failed"})
		return
	}
	c.JSON(200, gin.H{"success": true, "data": executionConfigView()})
}
