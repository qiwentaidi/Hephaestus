// Package execution stores the operator-selected AI execution mode and
// resolves the effective mode from the persisted setting plus deployment
// environment variables.
package execution

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

type Mode string

const (
	ModeAuto     Mode = "auto"
	ModeIsolated Mode = "isolated"
	ModeLocal    Mode = "local"
)

const (
	AuthToken         = "token"
	AuthSocketSession = "socket-session"
)

const (
	EnvExecutionMode = "HEPHAESTUS_EXECUTION_MODE"
	EnvExecutorURL   = "HEPHAESTUS_EXECUTOR_URL"
	EnvExecutorAuth  = "HEPHAESTUS_EXECUTOR_AUTH"
	EnvExecutorToken = "HEPHAESTUS_EXECUTOR_TOKEN"
)

const (
	SourceSettings = "settings"
	SourceEnv      = "env"
	SourceNone     = "none"
)

type Settings struct {
	Mode          Mode   `json:"mode,omitempty"`
	ExecutorURL   string `json:"executor_url,omitempty"`
	ExecutorAuth  string `json:"executor_auth,omitempty"`
	ExecutorToken string `json:"executor_token,omitempty"`
}

type Effective struct {
	Mode           Mode
	ModeSource     string
	EffectiveMode  Mode
	ExecutorURL    string
	ExecutorAuth   string
	ExecutorToken  string
	EndpointSource string
}

var (
	mu     sync.RWMutex
	stored = DefaultSettings()
)

func DefaultSettings() Settings {
	return Settings{Mode: ModeAuto, ExecutorAuth: AuthToken}
}

func validMode(mode Mode) bool {
	return mode == ModeAuto || mode == ModeIsolated || mode == ModeLocal
}

func normalize(settings Settings) Settings {
	settings.Mode = Mode(strings.TrimSpace(string(settings.Mode)))
	if settings.Mode == "" {
		settings.Mode = ModeAuto
	}
	settings.ExecutorURL = strings.TrimSpace(settings.ExecutorURL)
	settings.ExecutorAuth = strings.TrimSpace(settings.ExecutorAuth)
	if settings.ExecutorAuth == "" {
		settings.ExecutorAuth = AuthToken
	}
	settings.ExecutorToken = strings.TrimSpace(settings.ExecutorToken)
	return settings
}

func validate(settings Settings) error {
	if !validMode(settings.Mode) {
		return fmt.Errorf("invalid execution mode %q", settings.Mode)
	}
	if settings.ExecutorAuth != AuthToken && settings.ExecutorAuth != AuthSocketSession {
		return fmt.Errorf("invalid executor authentication mode %q", settings.ExecutorAuth)
	}
	if settings.ExecutorURL != "" {
		if strings.ContainsAny(settings.ExecutorURL, "\r\n\t") {
			return fmt.Errorf("invalid executor URL")
		}
	}
	if settings.ExecutorAuth == AuthSocketSession && settings.ExecutorToken != "" {
		return fmt.Errorf("socket-session must not include a static token")
	}
	return nil
}

// LoadStored replaces the persisted UI/API setting from a decoded database
// value. A nil value resets to the default auto mode.
func LoadStored(value any) error {
	if value == nil {
		return Store(DefaultSettings())
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode execution setting: %w", err)
	}
	var settings Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return fmt.Errorf("decode execution setting: %w", err)
	}
	return Store(settings)
}

func Store(settings Settings) error {
	settings = normalize(settings)
	if err := validate(settings); err != nil {
		return err
	}
	mu.Lock()
	stored = settings
	mu.Unlock()
	return nil
}

func Stored() Settings {
	mu.RLock()
	defer mu.RUnlock()
	return stored
}

// EffectiveSettings resolves the environment override. The environment owns
// the executor endpoint when HEPHAESTUS_EXECUTOR_URL is set; the persisted
// mode still decides whether that endpoint is used or the operator explicitly
// selected local compatibility execution.
func EffectiveSettings() Effective {
	settings := Stored()

	mode := settings.Mode
	modeSource := SourceSettings
	if envMode := Mode(strings.TrimSpace(os.Getenv(EnvExecutionMode))); envMode != "" && validMode(envMode) {
		mode = envMode
		modeSource = SourceEnv
	}

	effective := Effective{
		Mode:          mode,
		ModeSource:    modeSource,
		ExecutorURL:   settings.ExecutorURL,
		ExecutorAuth:  settings.ExecutorAuth,
		ExecutorToken: settings.ExecutorToken,
	}
	if effective.ExecutorURL != "" {
		effective.EndpointSource = SourceSettings
	} else {
		effective.EndpointSource = SourceNone
	}
	if envURL := strings.TrimSpace(os.Getenv(EnvExecutorURL)); envURL != "" {
		envAuth := strings.TrimSpace(os.Getenv(EnvExecutorAuth))
		if envAuth == "" {
			envAuth = AuthToken
		}
		effective.ExecutorURL = envURL
		effective.ExecutorAuth = envAuth
		effective.ExecutorToken = strings.TrimSpace(os.Getenv(EnvExecutorToken))
		effective.EndpointSource = SourceEnv
	}

	switch mode {
	case ModeLocal:
		effective.EffectiveMode = ModeLocal
	case ModeAuto:
		if effective.ExecutorURL != "" {
			effective.EffectiveMode = ModeIsolated
		} else {
			effective.EffectiveMode = ModeLocal
		}
	default:
		effective.EffectiveMode = ModeIsolated
	}
	return effective
}

func (e Effective) Local() bool {
	return e.EffectiveMode == ModeLocal
}

func (e Effective) ExecutorConfigured() bool {
	return e.EffectiveMode == ModeIsolated && e.ExecutorURL != ""
}
