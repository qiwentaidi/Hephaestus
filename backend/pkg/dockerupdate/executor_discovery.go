package dockerupdate

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Use the local daemon only. A loopback endpoint cannot identify a service on
// a remote Docker context. Desktop apps may not inherit the shell's PATH.
func dockerCommand(ctx context.Context, args ...string) *exec.Cmd {
	bin := "docker"
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath(bin); err != nil {
			bin = "/Applications/Docker.app/Contents/Resources/bin/docker"
		}
	}
	return exec.CommandContext(ctx, bin, args...)
}

// ComposeSupportsWaitTimeout reports whether the installed Docker Compose
// accepts "up --wait-timeout". Older Compose v2 releases reject the flag even
// though they support --wait, so callers need a bounded fallback.
func ComposeSupportsWaitTimeout(ctx context.Context) bool {
	out, err := dockerCommand(ctx, "compose", "up", "--help").Output()
	return err == nil && bytes.Contains(out, []byte("--wait-timeout"))
}

const composeLabel = "com.docker.compose."

var composeProject = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
var composeFileName = regexp.MustCompile(`^(docker-)?compose([.-][a-zA-Z0-9_-]+)*\.ya?ml$`)
var officialDigest = regexp.MustCompile("^" + regexp.QuoteMeta(ExecutorRepository) + `@sha256:[0-9a-f]{64}$`)

type publishedPort struct{ HostIP, HostPort string }
type localContainer struct {
	ID, Image string
	Config    struct {
		Image  string
		Labels map[string]string
		Env    []string
	}
	Mounts          []struct{ Type, Source, Destination string }
	NetworkSettings struct{ Ports map[string][]publishedPort }
}

func localEndpoint(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil
	}
	if u.Scheme == "unix" && u.Host == "" && filepath.IsAbs(u.Path) {
		return u
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || !ip.IsLoopback() || u.Scheme != "http" || u.Port() == "" || strings.Trim(u.Path, "/") != "" {
		return nil
	}
	return u
}

func (c *localContainer) matches(endpoint *url.URL, token string, session bool) bool {
	env := map[string]string{}
	for _, kv := range c.Config.Env {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if session {
		if env["HEPHAESTUS_EXECUTOR_AUTH"] != "socket-session" || endpoint.Scheme != "unix" {
			return false
		}
	} else if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(env["HEPHAESTUS_EXECUTOR_TOKEN"])) != 1 {
		return false
	}
	socket := env["HEPHAESTUS_EXECUTOR_SOCKET"]
	if endpoint.Scheme == "unix" {
		if !filepath.IsAbs(socket) {
			return false
		}
		for _, m := range c.Mounts {
			if m.Type != "bind" || m.Destination != filepath.Dir(socket) {
				continue
			}
			host, err := os.Stat(filepath.Join(m.Source, filepath.Base(socket)))
			configured, e := os.Stat(endpoint.Path)
			if err == nil && e == nil && host.Mode()&os.ModeSocket != 0 && os.SameFile(host, configured) {
				return true
			}
		}
		return false
	}
	if socket != "" || c.Config.Labels[composeLabel+"service"] != "executor" {
		return false
	}
	addr := env["HEPHAESTUS_EXECUTOR_ADDR"]
	if addr == "" {
		addr = ":9099"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	for _, binding := range c.NetworkSettings.Ports[port+"/tcp"] {
		if binding.HostIP == endpoint.Hostname() && binding.HostPort == endpoint.Port() {
			return true
		}
	}
	return false
}

// Only replay an existing Compose project. Never accept paths from the
// executor's HTTP response or an update request. Recompute the service hash
// so changed files and missing deployment-time environment fail closed.
func (c *localContainer) composeHost(ctx context.Context) *ExecutorHost {
	l := c.Config.Labels
	dir, project, service := l[composeLabel+"project.working_dir"], l[composeLabel+"project"], l[composeLabel+"service"]
	if !filepath.IsAbs(dir) || !composeProject.MatchString(project) || !containerID.MatchString(l[composeLabel+"config-hash"]) {
		return nil
	}
	h := &ExecutorHost{Dir: dir, Project: project, Native: true}
	files := strings.Split(l[composeLabel+"project.config_files"], ",")
	override := files[len(files)-1] == "-"
	if override {
		files = files[:len(files)-1]
	}
	if len(files) == 0 {
		return nil
	}
	for _, file := range files {
		if filepath.Dir(file) != dir || !composeFileName.MatchString(filepath.Base(file)) {
			return nil
		}
		stat, err := os.Lstat(file)
		if err != nil || !stat.Mode().IsRegular() || stat.Mode().Perm()&0002 != 0 {
			return nil
		}
		h.Files = append(h.Files, "-f", filepath.Base(file))
	}
	raw, err := h.docker(ctx, "image", "inspect", "--format", "{{json .RepoDigests}}", c.Image)
	var digests []string
	if err != nil || json.Unmarshal([]byte(raw), &digests) != nil || !slices.ContainsFunc(digests, officialDigest.MatchString) {
		return nil
	}
	args := append([]string{"compose", "-p", project}, h.Files...)
	if override {
		if !officialDigest.MatchString(c.Config.Image) || !slices.Contains(digests, c.Config.Image) {
			return nil
		}
		args = append(args, "-f", "-")
	}
	cmd := dockerCommand(ctx, append(args, "config", "--hash", service)...)
	cmd.Dir = dir
	if override {
		cmd.Stdin = strings.NewReader(imageOverride(service, c.Config.Image))
	}
	hash, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(hash)) != service+" "+l[composeLabel+"config-hash"] {
		return nil
	}
	h.discoveredID = c.ID
	return h
}

func DiscoverExecutor(ctx context.Context, raw, token string, session bool) *ExecutorHost {
	endpoint := localEndpoint(raw)
	if endpoint == nil {
		return nil
	}
	probe := &ExecutorHost{}
	daemon := os.Getenv("DOCKER_HOST")
	if daemon == "" || os.Getenv("DOCKER_CONTEXT") != "" {
		var err error
		daemon, err = probe.docker(ctx, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return nil
		}
	}
	if !strings.HasPrefix(daemon, "unix:///") && !strings.HasPrefix(daemon, "npipe://") {
		return nil
	}
	ids, err := probe.docker(ctx, "ps", "--no-trunc", "--filter", "label=com.docker.compose.service", "--format", `{{.ID}} {{.Label "com.docker.compose.service"}}`)
	if err != nil {
		return nil
	}
	var found *localContainer
	for _, line := range strings.Split(ids, "\n") {
		id, service, _ := strings.Cut(line, " ")
		if !containerID.MatchString(id) || (service != "executor" && service != "executor-manager") {
			continue
		}
		raw, err := probe.docker(ctx, "inspect", "--format", "{{json .}}", id)
		var c localContainer
		if err != nil || json.Unmarshal([]byte(raw), &c) != nil || c.ID != id || c.Config.Labels[composeLabel+"service"] != service {
			return nil
		}
		if !c.matches(endpoint, token, session) {
			continue
		}
		if found != nil {
			return nil
		}
		found = &c
	}
	if found == nil {
		return nil
	}
	return found.composeHost(ctx)
}
