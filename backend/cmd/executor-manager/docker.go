package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	workerContainerLabel = "com.hephaestus.executor.worker=1"
	workerOwnerLabel     = "com.hephaestus.executor.owner="
	workerScopeLabel     = "com.hephaestus.executor.scope="
	executorNetworkLabel = "com.hephaestus.executor=true"
)

type containerMount struct {
	Type        string `json:"Type"`
	Name        string `json:"Name"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
}

func (m containerMount) mountArg(target, subpath string) (string, error) {
	switch m.Type {
	case "volume":
		if m.Name == "" || strings.ContainsAny(m.Name, ",=") {
			return "", fmt.Errorf("invalid worker volume mount")
		}
		arg := "type=volume,src=" + m.Name + ",dst=" + target
		if subpath != "" {
			clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(subpath)))
			if filepath.IsAbs(clean) || !filepath.IsLocal(filepath.FromSlash(clean)) ||
				strings.ContainsAny(clean, ",=\\") || clean == "." {
				return "", fmt.Errorf("invalid worker volume subpath")
			}
			arg += ",volume-subpath=" + clean
		}
		return arg, nil
	case "bind":
		if m.Source == "" || strings.Contains(m.Source, ",") {
			return "", fmt.Errorf("invalid worker bind mount")
		}
		source := m.Source
		if subpath != "" {
			source = filepath.Join(source, subpath)
		}
		if !filepath.IsAbs(source) || strings.Contains(source, ",") {
			return "", fmt.Errorf("invalid worker bind source")
		}
		return "type=bind,src=" + source + ",dst=" + target, nil
	default:
		return "", fmt.Errorf("unsupported worker mount type %q", m.Type)
	}
}

// dockerOps is the small subset of Docker operations the manager needs. The
// CLI implementation is used in production so the manager image needs no SDK
// dependency; tests substitute an in-memory implementation.
type dockerOps interface {
	InspectMounts(ctx context.Context, container string) ([]containerMount, error)
	NetworkNames(ctx context.Context, label string) ([]string, error)
	ImageID(ctx context.Context, image string) (string, error)
	Run(ctx context.Context, args []string) (string, error)
	Running(ctx context.Context, container string) (bool, error)
	Remove(ctx context.Context, container string) error
	ListWorkers(ctx context.Context, owner string) ([]string, error)
	Logs(ctx context.Context, container string) string
}

type dockerCLI struct {
	path string
	env  []string
}

func newDockerCLI(socket string) *dockerCLI {
	path := os.Getenv("PATH")
	if path == "" {
		path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	}
	return &dockerCLI{
		path: "docker",
		env: []string{
			"PATH=" + path,
			"HOME=/tmp",
			"TMPDIR=/tmp",
			"DOCKER_CONFIG=/tmp/.docker",
			"DOCKER_HOST=unix://" + socket,
		},
	}
}

func (d *dockerCLI) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, d.path, args...)
	cmd.Env = append([]string(nil), d.env...)
	return cmd
}

func (d *dockerCLI) run(ctx context.Context, args ...string) (string, error) {
	cmd := d.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if len(message) > 2000 {
			message = message[:2000]
		}
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, message)
	}
	return strings.TrimSpace(string(out)), nil
}

func (d *dockerCLI) InspectMounts(ctx context.Context, container string) ([]containerMount, error) {
	out, err := d.run(ctx, "inspect", "--format", "{{json .Mounts}}", container)
	if err != nil {
		return nil, err
	}
	var mounts []containerMount
	if err := json.Unmarshal([]byte(out), &mounts); err != nil {
		return nil, fmt.Errorf("decode manager mounts: %w", err)
	}
	return mounts, nil
}

func (d *dockerCLI) NetworkNames(ctx context.Context, label string) ([]string, error) {
	out, err := d.run(ctx, "network", "ls", "--filter", "label="+label, "--format", "{{.Name}}")
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(out), nil
}

func (d *dockerCLI) ImageID(ctx context.Context, image string) (string, error) {
	return d.run(ctx, "image", "inspect", "--format", "{{.Id}}", image)
}

func (d *dockerCLI) Run(ctx context.Context, args []string) (string, error) {
	return d.run(ctx, args...)
}

func (d *dockerCLI) Running(ctx context.Context, container string) (bool, error) {
	out, err := d.run(ctx, "inspect", "--format", "{{.State.Running}}", container)
	if err != nil {
		if noSuchContainer(err) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(out) == "true", nil
}

func (d *dockerCLI) Remove(ctx context.Context, container string) error {
	if _, err := d.run(ctx, "rm", "-f", container); err != nil && !noSuchContainer(err) {
		return err
	}
	return nil
}

func (d *dockerCLI) ListWorkers(ctx context.Context, owner string) ([]string, error) {
	out, err := d.run(ctx, "ps", "-aq",
		"--filter", "label="+workerContainerLabel,
		"--filter", "label="+workerOwnerLabel+owner)
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(out), nil
}

func (d *dockerCLI) Logs(ctx context.Context, container string) string {
	cmd := d.command(ctx, "logs", "--tail", "50", container)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	if len(out) > 4096 {
		out = out[len(out)-4096:]
	}
	return strings.TrimSpace(string(out))
}

func noSuchContainer(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "no such container") ||
		strings.Contains(message, "no such object") ||
		strings.Contains(message, "no such image")
}

func nonEmptyLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
