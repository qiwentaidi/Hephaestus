package modelrequest

import "strings"

// IsContextLimitMessage reports whether a provider error message says the
// request cannot succeed because it is larger than the model's context window
// or the transport's request-size limit. Moving the same request to another
// endpoint cannot fix that, so the model failover layers must not treat it as a
// reason to switch channels.
//
// It is the single deny-list shared by the workbench agent loop and the
// orchestration task router so both agree on what is NOT a failover signal.
func IsContextLimitMessage(message string) bool {
	s := strings.ToLower(message)
	for _, marker := range []string{
		"context_length_exceeded",
		"context_window_exceeded",
		"context length",
		"context_length",
		"maximum context",
		"prompt is too long",
		"too long",
		"status 413",
		"request entity too large",
		"payload too large",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}
