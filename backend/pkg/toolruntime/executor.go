package toolruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hephaestus-backend/pkg/execution"
	"hephaestus-backend/pkg/executordeploy"
	"hephaestus-backend/pkg/socketauth"
	"hephaestus-backend/pkg/workspace"
)

// Executor is the control-plane client for the isolated execution service.
// The service runs commands in a container that has no platform secrets, so a
// command that executes target-supplied code cannot read them.
type Executor struct {
	baseURL       string
	token         string
	sessionSocket string
	client        *http.Client
}

const IsolationRequired = "AI 命令执行需要配置隔离执行服务，已拒绝在应用进程内执行"

// LocalExecutionAllowed reports whether commands may run in the application
// process. This is the operator-selected local compatibility mode, which has
// no sandbox; the legacy test fixture remains available to unit tests.
func LocalExecutionAllowed() bool {
	return execution.EffectiveSettings().Local()
}

// A nil client still permits static tools. It does not authorize local commands.
func ExecutorFromEnv() (*Executor, error) {
	effective := execution.EffectiveSettings()
	if effective.Local() || effective.ExecutorURL == "" {
		return nil, nil
	}
	return NewExecutorFromConfig(effective.ExecutorURL, effective.ExecutorAuth, effective.ExecutorToken)
}

// NewExecutorFromConfig builds a client from an explicit execution config.
// "token" and the empty auth value use a static bearer token; the socket-session
// mode reads the rotating credential beside the Unix socket.
func NewExecutorFromConfig(rawURL, auth, token string) (*Executor, error) {
	rawURL = strings.TrimSpace(rawURL)
	auth = strings.TrimSpace(auth)
	token = strings.TrimSpace(token)
	switch auth {
	case execution.AuthSocketSession:
		socket, ok := strings.CutPrefix(rawURL, "unix://")
		if !ok || token != "" {
			return nil, fmt.Errorf("socket-session requires Unix transport without a static token")
		}
		return newUnixSocketExecutor(socket, "", true)
	case execution.AuthToken, "":
		if token == "" {
			return nil, fmt.Errorf("executor token is required")
		}
		return NewExecutor(rawURL, token)
	default:
		return nil, fmt.Errorf("unknown executor authentication mode")
	}
}

// ExecutorConfigured reports whether the isolated executor is configured,
// without validating the token. Callers use it to hide tools that would
// otherwise fall back to the control plane's own process.
func ExecutorConfigured() bool {
	return execution.EffectiveSettings().ExecutorConfigured()
}

// NewExecutor validates the endpoint shape before the agent starts, so a typo
// is a startup error rather than a failure discovered mid-task. A unix:// URL
// is the bundled Compose deployment: the executor has no network route back to
// the control plane, so only the shared socket is reachable.
func NewExecutor(rawURL, token string) (*Executor, error) {
	rawURL = strings.TrimSpace(rawURL)
	if socket, ok := strings.CutPrefix(rawURL, "unix://"); ok {
		return newUnixSocketExecutor(socket, token, false)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid executor URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("executor URL must be http or https")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, fmt.Errorf("executor URL cannot contain credentials, query parameters or a fragment")
	}
	if parsed.Hostname() == "" {
		return nil, fmt.Errorf("executor URL has no host")
	}
	if parsed.Scheme == "http" {
		// A plaintext endpoint is only trusted on loopback. Never send a bearer
		// credential to a remote HTTP endpoint.
		addr, err := netip.ParseAddr(parsed.Hostname())
		loopback := err == nil && addr.IsLoopback() && addr.Zone() == ""
		if !loopback {
			return nil, fmt.Errorf("remote executor requires HTTPS")
		}
		if proxy, err := http.ProxyFromEnvironment(&http.Request{URL: parsed}); err != nil || proxy != nil {
			return nil, fmt.Errorf("refusing to send executor credentials through a plaintext proxy connection")
		}
	}
	if err := validateExecutorToken(token); err != nil {
		return nil, err
	}
	return &Executor{
		baseURL: strings.TrimRight(parsed.String(), "/"),
		token:   token,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

// newUnixSocketExecutor talks to an executor over an absolute Unix socket path.
// Requests still carry the bearer token; the socket is the transport boundary.
func newUnixSocketExecutor(socket, token string, session bool) (*Executor, error) {
	socket = strings.TrimSpace(socket)
	if socket == "" || !filepath.IsAbs(socket) {
		return nil, fmt.Errorf("executor socket must be an absolute path")
	}
	if strings.ContainsAny(socket, "?#") {
		return nil, fmt.Errorf("invalid executor socket path")
	}
	var sessionSocket string
	if session {
		sessionSocket = socket
	} else if err := validateExecutorToken(token); err != nil {
		return nil, err
	}
	transport := &http.Transport{
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	return &Executor{
		baseURL:       "http://unix",
		sessionSocket: sessionSocket,
		token:         token,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func validateExecutorToken(token string) error {
	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("executor token is required")
	}
	if strings.IndexFunc(token, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return fmt.Errorf("invalid executor token")
	}
	return nil
}

// Ping checks that the configured executor/manager endpoint is reachable. The
// executor health endpoints are intentionally lightweight and do not authorize
// a run; the caller still validates the bearer credential on the first command.
func (e *Executor) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.baseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	token, err := e.requestToken()
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("executor health request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("executor health returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func (e *Executor) requestToken() (string, error) {
	if e.sessionSocket != "" {
		return socketauth.Read(e.sessionSocket)
	}
	return e.token, nil
}

type RunRequest struct {
	RunID     string            `json:"run_id"`
	Command   string            `json:"command"`
	Workdir   string            `json:"workdir"`
	ScopeRoot string            `json:"scope_root,omitempty"`
	TimeoutMS int               `json:"timeout_ms"`
	Env       map[string]string `json:"env,omitempty"`
}

type RunResult struct {
	ExitCode      int    `json:"exit_code"`
	Stdout        string `json:"stdout"`
	Stderr        string `json:"stderr"`
	Truncated     bool   `json:"truncated"`
	TimedOut      bool   `json:"timed_out,omitempty"`
	QuotaExceeded string `json:"quota_exceeded,omitempty"`
	DurationMS    int64  `json:"duration_ms"`
}

type ExecutorInfo struct {
	Legacy        bool   `json:"legacy,omitempty"`
	Version       string `json:"version"`
	Mode          string `json:"mode"`
	Arch          string `json:"arch"`
	Active        int    `json:"active"`
	WorkerMatches *bool  `json:"workerMatches,omitempty"`
}

func (e *Executor) Info(ctx context.Context) (ExecutorInfo, error) {
	var info ExecutorInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.baseURL+"/v1/version", nil)
	if err != nil {
		return info, err
	}
	token, err := e.requestToken()
	if err != nil {
		return info, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := e.client.Do(req)
	if err != nil {
		return info, err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		info.Legacy = true
		return info, e.Ping(ctx)
	}
	if res.StatusCode != 200 {
		return info, fmt.Errorf("version HTTP %d", res.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&info)
	return info, err
}

// Hold new calls while the manager rotates its socket. Never fall back to local.
var executorRuns sync.RWMutex

func TryExecutorMaintenance() (func(), bool) {
	if !executorRuns.TryLock() {
		return nil, false
	}
	return executorRuns.Unlock, true
}

// Run executes one command. The caller owns the context deadline; the executor
// enforces its own timeout as a second guard.
func (e *Executor) Run(ctx context.Context, req RunRequest) (RunResult, error) {
	for !executorRuns.TryRLock() {
		select {
		case <-ctx.Done():
			return RunResult{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer executorRuns.RUnlock()
	// Apply the allowlist at the serialization boundary even for direct callers.
	filtered := make(map[string]string)
	for key, value := range req.Env {
		if executorEnvKeys[key] && value != "" {
			filtered[key] = value
		}
	}
	req.Env = filtered
	if strings.TrimSpace(req.ScopeRoot) == "" && strings.TrimSpace(req.Workdir) != "" {
		req.ScopeRoot = workspace.ScopeRoot(req.Workdir)
	}
	// The existing Web data volume stays in place. Only task paths are
	// translated into the manager namespace, never the platform config root.
	if e.sessionSocket == filepath.Join(executordeploy.WebSocketDir, "executor.sock") {
		for _, field := range []*string{&req.ScopeRoot, &req.Workdir} {
			rel, err := filepath.Rel(executordeploy.WebDataDir, *field)
			if err != nil || !filepath.IsLocal(rel) || rel == "." {
				return RunResult{}, fmt.Errorf("invalid task workspace")
			}
			*field = filepath.Join("/work", rel)
		}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return RunResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/v1/runs", bytes.NewReader(body))
	if err != nil {
		return RunResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	token, err := e.requestToken()
	if err != nil {
		return RunResult{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)

	resp, err := e.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return RunResult{}, ctx.Err()
		}
		return RunResult{}, fmt.Errorf("executor request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return RunResult{}, executorHTTPError(resp)
	}
	var result RunResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&result); err != nil {
		return RunResult{}, fmt.Errorf("executor returned an invalid response")
	}
	return result, nil
}

// executorErrorMessages maps only the manager's known machine-readable codes
// to fixed messages. Never echo arbitrary upstream bodies: a reverse proxy may
// put request credentials or an HTML error page in its 503 response.
var executorErrorMessages = map[string]string{
	"worker_capacity":               "executor worker capacity exhausted",
	"worker_start_failed":           "executor worker failed to start",
	"worker_unavailable":            "executor worker unavailable",
	"worker_credential_unavailable": "executor worker credential unavailable",
	"manager_shutting_down":         "executor manager is shutting down",
}

func executorHTTPError(resp *http.Response) error {
	base := fmt.Sprintf("executor returned HTTP %d", resp.StatusCode)
	if resp.StatusCode != http.StatusServiceUnavailable {
		return fmt.Errorf("%s", base)
	}
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return fmt.Errorf("%s", base)
	}
	message, ok := executorErrorMessages[payload.Code]
	if !ok {
		return fmt.Errorf("%s", base)
	}
	return fmt.Errorf("%s: %s (%s)", base, message, payload.Code)
}

// Only CA file paths can cross this boundary. Proxy URLs can contain credentials.
var executorEnvKeys = map[string]bool{
	"SSL_CERT_FILE": true, "CURL_CA_BUNDLE": true, "REQUESTS_CA_BUNDLE": true,
	"GIT_SSL_CAINFO": true, "NODE_EXTRA_CA_CERTS": true,
}

func executorEnv(entries []string) map[string]string {
	out := map[string]string{}
	for _, entry := range entries {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !executorEnvKeys[key] || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}
