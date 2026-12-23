package findingevidence

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	const req = "```http\nGET / HTTP/1.1\nHost: example.test\n\n```\n"
	const res = "```http\nHTTP/1.1 200 OK\n\n[redacted]\n```\n"
	for _, bad := range []string{"", "  ", "未记录", "plain text", "curl https://example.test", req, res, res + req, req + req, req + res + req, req + strings.TrimSuffix(res, "```\n"), "```http\n\n```\n" + res} {
		if Validate("https://example.test", "", bad, true) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{req + res, strings.ReplaceAll("1\n"+req+res+"2\n"+req+res, "\n", "\r\n")} {
		if err := Validate("https://example.test", "", good, false); err != nil {
			t.Error(err)
		}
	}
	if Validate("example.test", "", "", false) == nil || Validate("example.test", "", "log", true) == nil || Validate("example.test", "已发送 GET /", "log", false) == nil {
		t.Error("accepted missing evidence")
	}
	if err := Validate("local file", "", "audit log line 42", false); err != nil {
		t.Error(err)
	}
}

func TestEvidenceClassification(t *testing.T) {
	for _, tc := range []struct{ target, steps, evidence string }{
		{"com.example:permission", "检查 Manifest", "Manifest:8，参考 https://docs.invalid/"},
		{"src/view.go:31", "源代码中声明 GET /help", "路由 GET /help 位于第 31 行"},
		{"https://demo.invalid", "仅审阅仓库", "Info.plist 第 6 行"},
		{"host:22", "服务日志", "SSH 版本记录"},
	} {
		if err := Validate(tc.target, tc.steps, tc.evidence, false); err != nil {
			t.Error(err)
		}
	}
	for _, e := range []string{"已发送 GET /help", "HTTP/1.1 200 OK", "curl https://demo.invalid", "GET / HTTP/1.1"} {
		if err := Validate("demo.invalid", "", e, false); err == nil {
			t.Errorf("missed %q", e)
		}
	}
}
