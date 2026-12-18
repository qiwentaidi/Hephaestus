package workspace

import "testing"

func TestScopeRoot(t *testing.T) {
	tests := map[string]string{
		"/data/ai-pentest/tasks/7":     "/data/ai-pentest/tasks/7",
		"/data/ai-pentest/tasks/7/i3":  "/data/ai-pentest/tasks/7",
		"/data/ai-pentest/tasks/7/i12": "/data/ai-pentest/tasks/7",
		"/data/ai-pentest/sessions/id": "/data/ai-pentest/sessions/id",
		"/data/ai-pentest/tasks/7/i":   "/data/ai-pentest/tasks/7/i",
	}
	for workDir, want := range tests {
		if got := ScopeRoot(workDir); got != want {
			t.Errorf("ScopeRoot(%q) = %q, want %q", workDir, got, want)
		}
	}
}
