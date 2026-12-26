package modelrequest

import "testing"

func TestIsQuotaExhaustedMessage(t *testing.T) {
	cases := []struct {
		message string
		want    bool
	}{
		{"openai: status 402: insufficient_quota", true},
		{"You exceeded your current quota, please check your plan and billing details", true},
		{"billing hard limit reached", true},
		{"模型积分不足", false},
		{"余额不足", true},
		{"额度已用尽", true},
		{"429 rate limit reached for requests", false},
		{"429 quota exceeded: quota metric rpm limit", false},
		{"status 401 unauthorized", false},
		{"status 503 service unavailable", false},
		{"RESOURCE_EXHAUSTED: rate limit exceeded", false},
	}
	for _, tc := range cases {
		if got := IsQuotaExhaustedMessage(tc.message); got != tc.want {
			t.Errorf("IsQuotaExhaustedMessage(%q) = %v, want %v", tc.message, got, tc.want)
		}
	}
}
