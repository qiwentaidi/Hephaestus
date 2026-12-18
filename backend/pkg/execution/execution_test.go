package execution

import (
	"encoding/json"
	"testing"
)

func resetForTest(t *testing.T) {
	t.Helper()
	t.Setenv(EnvExecutionMode, "")
	t.Setenv(EnvExecutorURL, "")
	t.Setenv(EnvExecutorAuth, "")
	t.Setenv(EnvExecutorToken, "")
	if err := Store(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Store(DefaultSettings()) })
}

func TestDefaultAutoFallsBackLocalWithoutExecutor(t *testing.T) {
	resetForTest(t)
	got := EffectiveSettings()
	if got.EffectiveMode != ModeLocal || !got.Local() {
		t.Fatalf("expected local fallback, got %+v", got)
	}
	if got.EndpointSource != SourceNone {
		t.Fatalf("expected no endpoint, got %q", got.EndpointSource)
	}
}

func TestAutoUsesConfiguredExecutor(t *testing.T) {
	resetForTest(t)
	t.Setenv(EnvExecutorURL, "https://executor.example.test")
	t.Setenv(EnvExecutorAuth, "socket-session")
	t.Setenv(EnvExecutorToken, "token")
	got := EffectiveSettings()
	if got.EffectiveMode != ModeIsolated || !got.ExecutorConfigured() {
		t.Fatalf("expected isolated executor, got %+v", got)
	}
	if got.ExecutorAuth != AuthSocketSession || got.EndpointSource != SourceEnv {
		t.Fatalf("environment endpoint not applied: %+v", got)
	}
}

func TestLocalOverridesConfiguredExecutor(t *testing.T) {
	resetForTest(t)
	t.Setenv(EnvExecutorURL, "https://executor.example.test")
	if err := Store(Settings{Mode: ModeLocal, ExecutorAuth: AuthToken}); err != nil {
		t.Fatal(err)
	}
	got := EffectiveSettings()
	if got.EffectiveMode != ModeLocal || !got.Local() {
		t.Fatalf("local mode did not win: %+v", got)
	}
}

func TestIsolatedModeDoesNotFallBackWhenEndpointIsMissing(t *testing.T) {
	resetForTest(t)
	if err := Store(Settings{Mode: ModeIsolated, ExecutorAuth: AuthToken}); err != nil {
		t.Fatal(err)
	}
	got := EffectiveSettings()
	if got.EffectiveMode != ModeIsolated || got.Local() || got.ExecutorConfigured() {
		t.Fatalf("isolated mode should not fall back or claim an executor: %+v", got)
	}
}

func TestStoredRoundTrip(t *testing.T) {
	resetForTest(t)
	want := Settings{
		Mode:          ModeIsolated,
		ExecutorURL:   "unix:///run/executor/executor.sock",
		ExecutorAuth:  AuthSocketSession,
		ExecutorToken: "",
	}
	if err := Store(want); err != nil {
		t.Fatal(err)
	}
	var decoded any
	raw, err := json.Marshal(Stored())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := LoadStored(decoded); err != nil {
		t.Fatal(err)
	}
	got := Stored()
	if got.Mode != want.Mode || got.ExecutorURL != want.ExecutorURL || got.ExecutorAuth != want.ExecutorAuth {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestSocketSessionRejectsStaticToken(t *testing.T) {
	resetForTest(t)
	if err := Store(Settings{Mode: ModeIsolated, ExecutorURL: "unix:///tmp/executor.sock", ExecutorAuth: AuthSocketSession, ExecutorToken: "secret"}); err == nil {
		t.Fatal("socket-session with static token accepted")
	}
}
