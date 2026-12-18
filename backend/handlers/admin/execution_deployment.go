package admin

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/executordeploy"
)

const (
	deploymentUnavailableDesktop   = "desktop"
	deploymentUnavailableNotLinux  = "not_linux"
	deploymentUnavailableContainer = "container"
	deploymentUnavailableDocker    = "docker_unavailable"
	deploymentUnavailableDataDir   = "invalid_data_dir"
)

// executionDeploymentView describes whether the settings page can offer the
// native-Linux one-click deployment. The command is only generated when the
// backend itself runs on the Docker host: a container deployment already has
// the Compose overlays, and desktop has no Linux executor host.
type executionDeploymentView struct {
	Available    bool   `json:"available"`
	Reason       string `json:"reason,omitempty"`
	ExecutorURL  string `json:"executorUrl,omitempty"`
	ExecutorAuth string `json:"executorAuth,omitempty"`
	Image        string `json:"image,omitempty"`
	Command      string `json:"command,omitempty"`
}

func unavailableDeployment(reason string) executionDeploymentView {
	return executionDeploymentView{Available: false, Reason: reason}
}

func executionDeploymentPlan() executionDeploymentView {
	if config.GetRuntimeMode() == config.RuntimeModeDesktop {
		return unavailableDeployment(deploymentUnavailableDesktop)
	}
	if runtime.GOOS != "linux" {
		return unavailableDeployment(deploymentUnavailableNotLinux)
	}
	if runningInContainer() {
		return unavailableDeployment(deploymentUnavailableContainer)
	}
	dockerSocket := deploymentDockerSocket()
	if dockerSocket == "" {
		return unavailableDeployment(deploymentUnavailableDocker)
	}
	if info, err := os.Stat(dockerSocket); err != nil || info.Mode()&os.ModeSocket == 0 {
		return unavailableDeployment(deploymentUnavailableDocker)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return unavailableDeployment(deploymentUnavailableDocker)
	}
	dataDir, err := filepath.Abs(config.GetDataDir())
	if err != nil {
		return unavailableDeployment(deploymentUnavailableDataDir)
	}
	image := strings.TrimSpace(os.Getenv("HEPHAESTUS_EXECUTOR_IMAGE"))
	if image == "" {
		image = executordeploy.DefaultExecutorImg
	}
	plan, err := executordeploy.Build(executordeploy.Host{
		DataDir:      dataDir,
		SocketDir:    executordeploy.DefaultSocketDir,
		Image:        image,
		DockerSocket: dockerSocket,
		UID:          os.Getuid(),
		GID:          os.Getgid(),
	})
	if err != nil {
		return unavailableDeployment(deploymentUnavailableDataDir)
	}
	return executionDeploymentView{
		Available:    true,
		ExecutorURL:  plan.ExecutorURL,
		ExecutorAuth: "socket-session",
		Image:        image,
		Command:      plan.Command,
	}
}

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

// runningInContainer prevents offering the host-native Compose deployment
// from inside the Web image, where Docker is intentionally unavailable. A
// missing marker is not proof of a bare host, so this is a best-effort guard
// matching the two common container runtimes.
func runningInContainer() bool {
	for _, path := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return os.Getenv("container") != "" || os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}

// GetExecutionDeploymentPlanHandler returns the one-click executor deployment
// command for a native Linux backend. Availability reasons are stable codes
// translated by the settings page.
func GetExecutionDeploymentPlanHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": executionDeploymentPlan()})
}
