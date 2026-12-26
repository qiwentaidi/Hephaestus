package modelrequest

import "testing"

func TestIsContextLimitMessage(t *testing.T) {
	for _, message := range []string{
		"openai: status 400: maximum context length exceeded",
		"prompt is too long: 250000 tokens > 200000 maximum",
		"context_length_exceeded",
		"context_window_exceeded",
		"status 413 payload too large",
	} {
		if !IsContextLimitMessage(message) {
			t.Errorf("IsContextLimitMessage(%q) = false, want true", message)
		}
	}
	for _, message := range []string{
		"openai: status 401: invalid api key",
		"openai: status 400: model does not support tools",
		"openai: status 429: rate limit reached",
		"openai: status 402: insufficient_quota",
	} {
		if IsContextLimitMessage(message) {
			t.Errorf("IsContextLimitMessage(%q) = true, want false", message)
		}
	}
}
