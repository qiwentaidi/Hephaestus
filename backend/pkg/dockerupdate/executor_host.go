package dockerupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

// All paths and service names come from the host, never from an API request.
type ExecutorHost struct {
	Dir, Project string
	Files        []string
	Native       bool
	discoveredID string
	// Change is serialized by the owner. A rollback is valid only for the
	// deployment just replaced by this instance.
	staged   ExecutorTarget
	release  Release
	rollback string
	applied  string
}
type ExecutorTarget struct {
	Service string `json:"service"`
	Version string `json:"version"`
	ID      string `json:"-"`
	Image   string `json:"-"`
}
type ExecutorControl interface {
	Target(context.Context) (ExecutorTarget, error)
	Change(context.Context, string, string) error
}

func (c *Client) Target(ctx context.Context) (ExecutorTarget, error) {
	var t ExecutorTarget
	err := c.call(ctx, "GET", "/executor", "", &t)
	return t, err
}

func (c *Client) Change(ctx context.Context, op, v string) error {
	long := *c
	client := *c.http
	client.Timeout = 16 * time.Minute
	long.http = &client
	return long.call(ctx, "POST", "/executor/"+op, v, &Status{})
}

func (h *ExecutorHost) docker(ctx context.Context, args ...string) (string, error) {
	cmd := dockerCommand(ctx, args...)
	cmd.Dir = h.Dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

var containerID = regexp.MustCompile("^[a-f0-9]{64}$")

func (h *ExecutorHost) Target(ctx context.Context) (ExecutorTarget, error) {
	var t ExecutorTarget
	for _, svc := range []string{"executor-manager", "executor"} {
		if !h.Native {
			if _, err := os.Stat(filepath.Join(h.Dir, ExecutorOverlay(svc))); err != nil {
				continue
			}
		} else if h.discoveredID == "" {
			if _, err := os.Stat(filepath.Join(h.Dir, "docker-compose.yml")); err != nil {
				return t, err
			}
		}
		id, err := h.docker(ctx, "ps", "--no-trunc", "-q", "--filter", "label=com.docker.compose.project="+h.Project, "--filter", "label=com.docker.compose.service="+svc)
		if err != nil {
			return t, err
		}
		if id == "" {
			continue
		}
		if !containerID.MatchString(id) || t.ID != "" {
			return t, errors.New("ambiguous executor deployment")
		}
		dir, err := h.docker(ctx, "inspect", "--format", `{{index .Config.Labels "com.docker.compose.project.working_dir"}}`, id)
		original, dirErr := os.Stat(dir)
		configured, hostErr := os.Stat(h.Dir)
		if err != nil || dirErr != nil || hostErr != nil || !os.SameFile(original, configured) {
			return t, errors.New("executor project directory mismatch")
		}
		image, err := h.docker(ctx, "inspect", "--format", "{{.Image}}", id)
		if err != nil || !containerID.MatchString(strings.TrimPrefix(image, "sha256:")) {
			return t, errors.New("unknown running image")
		}
		v, _ := h.docker(ctx, "image", "inspect", "--format", `{{index .Config.Labels "org.opencontainers.image.version"}}`, image)
		if !ValidVersion(v) {
			v = ""
		}
		t = ExecutorTarget{Service: svc, ID: id, Image: image, Version: v}
	}
	if t.ID == "" {
		return t, errors.New("no managed executor")
	}
	return t, nil
}

func ExecutorOverlay(svc string) string {
	if svc == "executor-manager" {
		return "docker-compose.executor-workers.yml"
	}
	return "docker-compose.executor.yml"
}

func imageOverride(svc, image string) string {
	override := "services:\n  " + svc + ":\n    image: " + image + "\n"
	if svc == "executor-manager" {
		override += "    environment:\n      HEPHAESTUS_EXECUTOR_WORKER_IMAGE: " + image + "\n"
	}
	return override
}

// A fixed, service-only override keeps all mounts, limits and networks from
// the operator's Compose project. Never change the Web service or dependencies.
func (h *ExecutorHost) replace(ctx context.Context, svc, image string) error {
	args := append([]string{"compose", "-p", h.Project}, h.Files...)
	if !h.Native {
		args = append(args, "-f", ExecutorOverlay(svc))
	}
	args = append(args, "-f", "-", "up", "-d", "--no-deps", "--no-build", "--pull", "never", "--force-recreate", "--wait")
	runCtx := ctx
	if ComposeSupportsWaitTimeout(ctx) {
		args = append(args, "--wait-timeout", "90")
	} else {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
	}
	args = append(args, svc)
	cmd := dockerCommand(runCtx, args...)
	cmd.Dir = h.Dir
	cmd.Stdin = strings.NewReader(imageOverride(svc, image))
	if err := cmd.Run(); err != nil {
		return err
	}
	t, err := h.Target(ctx)
	expected, e := h.docker(ctx, "image", "inspect", "--format", "{{.Id}}", image)
	if err != nil || e != nil || t.Image != expected || t.Service != svc {
		return errors.New("executor image verification failed")
	}
	return nil
}

func (h *ExecutorHost) Change(ctx context.Context, op, v string) error {
	if !ValidVersion(v) {
		return errors.New("invalid release")
	}
	t, err := h.Target(ctx)
	if err != nil {
		return err
	}
	if op != "rollback" && h.discoveredID != "" && t.ID != h.discoveredID {
		return errors.New("executor container changed")
	}
	if op == "rollback" {
		if h.rollback == "" || t.ID != h.applied || v != h.release.Version || t.Service != h.staged.Service {
			return errors.New("no matching rollback")
		}
		return h.restore(t.Service)
	}
	if op != "pull" && op != "apply" {
		return errors.New("invalid operation")
	}
	release := h.release
	if op == "pull" {
		h.staged = ExecutorTarget{}
		h.rollback, h.applied = "", ""
		lookup, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		release, err = ExecutorRelease(lookup)
		if err != nil || release.Version != v || semver.Compare(t.Version, v) > 0 {
			return errors.New("executor release changed")
		}
	} else if release.Version != v || t != h.staged || h.applied != "" {
		return errors.New("executor deployment changed")
	}
	image := ExecutorRepository + "@" + release.Digest
	if op == "pull" {
		if _, err = h.docker(ctx, "pull", image); err != nil {
			return err
		}
	}
	label, err := h.docker(ctx, "image", "inspect", "--format", `{{index .Config.Labels "org.opencontainers.image.version"}}`, image)
	if err != nil || label != v {
		return errors.New("invalid executor image label")
	}
	if op == "pull" {
		h.staged, h.release = t, release
		return nil
	}
	// Keep the original registry digest for a future rediscovery of the
	// rolled-back deployment. Local builds may only have an image ID.
	old := ""
	var refs []string
	raw, err := h.docker(ctx, "image", "inspect", "--format", "{{json .RepoDigests}}", t.Image)
	if err != nil || json.Unmarshal([]byte(raw), &refs) != nil {
		return errors.New("cannot verify previous image")
	}
	for _, ref := range refs {
		if officialDigest.MatchString(ref) {
			old = ref
			break
		}
	}
	if old == "" {
		old = "hephaestus-executor-rollback:" + t.ID[:16]
		if _, err = h.docker(ctx, "tag", t.Image, old); err != nil {
			return err
		}
	}
	h.rollback = old
	if err = h.replace(ctx, t.Service, image); err == nil {
		if current, e := h.Target(ctx); e == nil && current.Version == v {
			h.applied = current.ID
			return nil
		}
	}
	if err := h.restore(t.Service); err != nil {
		return err
	}
	return errors.New("rolled_back")
}

func (h *ExecutorHost) restore(service string) error {
	recovery, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := h.replace(recovery, service, h.rollback); err != nil {
		return errors.New("rollback_failed")
	}
	h.rollback, h.applied = "", ""
	return nil
}
