// Package toolpolicy carries the scenario-specific tool-policy key through a
// context. The operational role (planner/worker/mainagent) still decides native
// tool semantics; this key selects which visibility row (and therefore which
// tool set) the scenario uses, mirroring the per-scenario prompt keys.
package toolpolicy

import "context"

type key struct{}

// WithKey attaches the scenario agent key (for example "apkaudit_worker").
func WithKey(ctx context.Context, value string) context.Context {
	return context.WithValue(ctx, key{}, value)
}

// Key returns the scenario agent key, or "" when the caller kept the legacy
// per-role policy.
func Key(ctx context.Context) string {
	value, _ := ctx.Value(key{}).(string)
	return value
}
