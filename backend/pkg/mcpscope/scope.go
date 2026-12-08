// Package mcpscope carries the scenario scope through a context so external MCP
// servers can be limited to the scenarios where they make sense. It is a leaf
// package to keep the agent, capabilities and handler layers free of import
// cycles.
package mcpscope

import "context"

type mobileKey struct{}

// WithMobile marks the run as the mobile-package review scenario. Only then may
// servers scoped to "mobile" contribute tools.
func WithMobile(ctx context.Context) context.Context {
	return context.WithValue(ctx, mobileKey{}, true)
}

// Mobile reports whether the current run is the mobile-package review scenario.
func Mobile(ctx context.Context) bool {
	enabled, _ := ctx.Value(mobileKey{}).(bool)
	return enabled
}
