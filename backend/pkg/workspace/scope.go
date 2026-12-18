// Package workspace names the filesystem scope owned by one agent task.
package workspace

import (
	"path/filepath"
	"strings"
)

// ScopeRoot returns the directory an agent may see for the given working
// directory. A task worker runs in <task>/i<id>, so its scope is the task
// root; planners, main agents and standalone sessions are their own root.
// The executor and the local file tools must use the same rule.
func ScopeRoot(workDir string) string {
	cleaned := filepath.Clean(workDir)
	base := filepath.Base(cleaned)
	if strings.HasPrefix(base, "i") && len(base) > 1 && strings.Trim(base[1:], "0123456789") == "" {
		return filepath.Dir(cleaned)
	}
	return cleaned
}

// Within reports whether child is root or a descendant of root.
func Within(root, child string) bool {
	rel, err := filepath.Rel(root, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
