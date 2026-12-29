package admin

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/mod/semver"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/dockerupdate"
	"hephaestus-backend/pkg/execution"
	"hephaestus-backend/pkg/executordeploy"
	"hephaestus-backend/pkg/toolruntime"
	"hephaestus-backend/pkg/version"
)

type executorView struct {
	toolruntime.ExecutorInfo
	Configured   bool                `json:"configured"`
	Connected    bool                `json:"connected"`
	Managed      bool                `json:"managed"`
	Deployment   string              `json:"deployment"`
	Latest       string              `json:"latest"`
	PendingImage bool                `json:"pendingImage,omitempty"`
	Checked      int64               `json:"checked"`
	Available    bool                `json:"available"`
	Job          dockerupdate.Status `json:"job"`
}

var executorRegistry struct {
	sync.Mutex
	version string
	at      time.Time
}

func latestExecutor(ctx context.Context, force bool) (string, int64) {
	executorRegistry.Lock()
	defer executorRegistry.Unlock()
	ttl := 12 * time.Hour
	if semver.Compare(executorRegistry.version, version.Version) < 0 {
		ttl = time.Minute
	}
	if force || time.Since(executorRegistry.at) > ttl {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		release, _ := dockerupdate.ExecutorRelease(ctx)
		executorRegistry.version, executorRegistry.at = release.Version, time.Now()
	}
	return executorRegistry.version, executorRegistry.at.UnixMilli()
}

var projectName = regexp.MustCompile("^[a-z0-9][a-z0-9_-]*$")

func executorHost(s execution.Effective) (string, dockerupdate.ExecutorControl) {
	if s.ExecutorAuth == execution.AuthSocketSession {
		for dir, update := range map[string]string{executordeploy.DefaultSocketDir: executordeploy.UpdaterDir, executordeploy.WebSocketDir: executordeploy.WebUpdaterDir} {
			if s.ExecutorURL != executordeploy.ExecutorURL(dir) {
				continue
			}
			path := filepath.Join(update, "control.sock")
			if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
				return "installed", dockerupdate.SocketClient(path)
			}
			if dir == executordeploy.WebSocketDir {
				return "installed", nil
			}
		}
	}
	if s.ExecutorURL == executordeploy.ExecutorURL(executordeploy.DefaultSocketDir) && s.ExecutorAuth == execution.AuthSocketSession && !runningInContainer() {
		return "native", &dockerupdate.ExecutorHost{Dir: "/etc/hephaestus-executor", Project: "hephaestus-executor", Files: []string{"-f", "docker-compose.yml"}, Native: true}
	}
	if s.ExecutorURL == "unix:///run/executor/executor.sock" && s.ExecutorAuth == execution.AuthSocketSession {
		if client := dockerupdate.ConfiguredClient(); client != nil {
			return "compose", client
		}
		return "compose", nil
	}
	// A native Web or Desktop operator may explicitly bind one trusted project
	// to a local endpoint. A saved remote URL never selects local Docker.
	dir, project := os.Getenv("HEPHAESTUS_EXECUTOR_COMPOSE_DIR"), os.Getenv("HEPHAESTUS_EXECUTOR_COMPOSE_PROJECT")
	if !runningInContainer() && filepath.IsAbs(dir) && projectName.MatchString(project) && s.ExecutorURL == os.Getenv("HEPHAESTUS_EXECUTOR_URL") && (strings.HasPrefix(s.ExecutorURL, "unix://") || strings.HasPrefix(s.ExecutorURL, "http://127.0.0.1:")) {
		return "custom", &dockerupdate.ExecutorHost{Dir: dir, Project: project, Files: []string{"-f", "docker-compose.yml"}, Native: true}
	}
	return "remote", nil
}

func executorState(ctx context.Context, s execution.Effective, force bool) (executorView, dockerupdate.ExecutorControl) {
	var view executorView
	if s.ExecutorURL == "" {
		return view, nil
	}
	view.Configured = true
	kind, host := executorHost(s)
	view.Deployment = kind
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if client, err := toolruntime.NewExecutorFromConfig(s.ExecutorURL, s.ExecutorAuth, s.ExecutorToken); err == nil {
		info, err := client.Info(probe)
		if err == nil {
			view.Connected = true
			view.ExecutorInfo = info
			if !dockerupdate.ValidVersion(view.Version) {
				view.Version = ""
			}
		}
	}
	if view.Connected && host == nil && !runningInContainer() {
		if detected := dockerupdate.DiscoverExecutor(probe, s.ExecutorURL, s.ExecutorToken, s.ExecutorAuth == execution.AuthSocketSession); detected != nil {
			host = detected
			if kind != "native" {
				view.Deployment = "custom"
			}
		}
	}
	if host != nil {
		if t, err := host.Target(probe); err == nil && (t.Service == "executor" || t.Service == "executor-manager") {
			mode := "shared"
			if t.Service == "executor-manager" {
				mode = "worker"
			}
			if (view.Mode == "" || view.Mode == mode) && (view.Version == "" || t.Version == "" || t.Version == view.Version) {
				view.Managed = view.Connected
				view.Mode = mode
				if view.Version == "" {
					view.Version = t.Version
				}
			}
		}
	}
	view.Latest, view.Checked = latestExecutor(ctx, force)
	// Web/Desktop and the GHCR image are published by separate jobs. An
	// old release may still be latest when the upgraded application starts.
	view.PendingImage = semver.Compare(view.Latest, version.Version) < 0
	mismatch := view.WorkerMatches != nil && !*view.WorkerMatches
	if view.Version != "" {
		view.Available = semver.Compare(view.Latest, view.Version) > 0 || view.Latest == view.Version && mismatch
	} else {
		// v4.0.8 is the last release with only /healthz. A 404 alone does
		// not establish that the deployed image needs replacing.
		view.Available = view.Connected && view.Legacy && semver.Compare(view.Latest, "v4.0.8") > 0
	}
	return view, host
}

var upgrade struct {
	sync.Mutex
	running  bool
	endpoint string
	status   dockerupdate.Status
}

func GetExecutorUpdate(c *gin.Context) {
	s := execution.EffectiveSettings()
	v, _ := executorState(c.Request.Context(), s, c.Query("refresh") == "1")
	if v.Managed && v.Active == 0 {
		if busy, err := executorBusy(c.Request.Context()); err == nil && busy {
			v.Active = 1
		}
	}
	upgrade.Lock()
	if upgrade.endpoint == s.ExecutorURL {
		v.Job = upgrade.status
	}
	upgrade.Unlock()
	c.JSON(200, gin.H{"success": true, "data": v})
}

func StartExecutorUpdate(c *gin.Context) {
	var req struct {
		Version string `json:"version"`
	}
	if c.ShouldBindJSON(&req) != nil || !dockerupdate.ValidVersion(req.Version) {
		c.JSON(400, gin.H{"error": "invalid_version"})
		return
	}
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	if deploymentActive() {
		c.JSON(409, gin.H{"error": "busy"})
		return
	}
	s := execution.EffectiveSettings()
	view, host := executorState(c.Request.Context(), s, false)
	upgrade.Lock()
	defer upgrade.Unlock()
	if upgrade.running || !view.Managed || !view.Available || req.Version != view.Latest {
		c.JSON(http.StatusConflict, gin.H{"error": "unavailable"})
		return
	}
	upgrade.endpoint = s.ExecutorURL
	upgrade.running = true
	upgrade.status = dockerupdate.Status{Phase: "pulling", Version: req.Version}
	go runExecutorUpdate(s, host, req.Version)
	c.JSON(http.StatusAccepted, gin.H{"success": true})
}

func executorBusy(ctx context.Context) (bool, error) {
	db, err := database.GetDB()
	if err != nil {
		return false, err
	}
	for table, statuses := range map[string][]string{"pentest_conversations": {"running", "draining"}, "pentest_worker_turns": {"queued", "running", "waiting", "cancelling"}} {
		var n int64
		if err := db.WithContext(ctx).Table(table).Where("status IN ?", statuses).Count(&n).Error; err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

func runExecutorUpdate(s execution.Effective, host dockerupdate.ExecutorControl, v string) {
	phase := func(p string) { upgrade.Lock(); upgrade.status.Phase = p; upgrade.Unlock() }
	failure := "pull_failed"
	defer func() {
		upgrade.Lock()
		defer upgrade.Unlock()
		upgrade.running = false
		upgrade.status.Error = failure
		upgrade.status.Phase = "failed"
		if failure == "" {
			upgrade.status.Phase = "ready"
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	pull, done := context.WithTimeout(ctx, 13*time.Minute)
	err := host.Change(pull, "pull", v)
	done()
	if err != nil {
		return
	}
	phase("waiting")
	failure = "busy"
	for {
		if execution.EffectiveSettings() != s {
			return
		}
		busy, err := executorBusy(ctx)
		if err != nil {
			failure = "task_check"
			return
		}
		if !busy {
			if unlock, ok := toolruntime.TryExecutorMaintenance(); ok {
				view, _ := executorState(ctx, s, false)
				if !view.Managed || view.Latest != v || !view.Available {
					unlock()
					failure = "changed"
					return
				}
				if view.Active == 0 && execution.EffectiveSettings() == s {
					defer unlock()
					break
				}
				unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
	phase("restarting")
	failure = "apply_failed"
	apply, stop := context.WithTimeout(context.Background(), 6*time.Minute)
	defer stop()
	if err := host.Change(apply, "apply", v); err != nil {
		switch err.Error() {
		case "rolled_back", "rollback_failed":
			failure = err.Error()
		}
		return
	}
	phase("verifying")
	failure = "verify_failed"
	defer func() {
		if failure != "verify_failed" {
			return
		}
		recovery, finish := context.WithTimeout(context.Background(), 3*time.Minute)
		defer finish()
		if host.Change(recovery, "rollback", v) != nil {
			failure = "rollback_failed"
		} else {
			failure = "rolled_back"
		}
	}()
	client, err := toolruntime.NewExecutorFromConfig(s.ExecutorURL, s.ExecutorAuth, s.ExecutorToken)
	if err != nil {
		return
	}
	verify, end := context.WithTimeout(apply, 30*time.Second)
	defer end()
	for verify.Err() == nil {
		info, err := client.Info(verify)
		if err == nil && info.Version == v && (info.Mode == "shared" || info.Mode == "worker" && info.WorkerMatches != nil && *info.WorkerMatches) {
			failure = ""
			return
		}
		if err == nil && info.Version == "" {
			if t, e := host.Target(verify); e == nil && t.Version == v {
				failure = ""
				return
			}
		}
		time.Sleep(time.Second)
	}
}
