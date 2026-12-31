package report

import (
	"strings"
	"testing"
)

func TestRenderFindingDetailHTMLUsesDetailPageLayout(t *testing.T) {
	content, err := RenderFindingDetailHTML(FindingDetailReport{
		Title:         `FileProvider <script>alert(1)</script>`,
		Severity:      "high",
		SeverityLabel: "高危",
		Status:        "open",
		StatusLabel:   "待处理",
		Meta: []FindingDetailMeta{
			{Label: "影响资产", Value: "https://a.example/x"},
			{Label: "来源会话", Value: "会话 A", Wide: true},
		},
		Sections: []FindingDetailSection{
			{Title: "摘要与影响", Markdown: "**summary** <script>alert(1)</script>"},
			{Title: "复现步骤", Markdown: "1. first\n2. second"},
		},
	})
	if err != nil {
		t.Fatalf("RenderFindingDetailHTML() error = %v", err)
	}
	html := string(content)
	for _, want := range []string{
		"<!doctype html>",
		`class="container finding-detail"`,
		`class="badge sev-high">高危</span>`,
		`class="status-dot status-open"`,
		`<h1 class="finding-title">FileProvider &lt;script&gt;alert(1)&lt;/script&gt;</h1>`,
		`<dl class="finding-meta">`,
		`<div class="wide">`,
		`<h2>摘要与影响</h2>`,
		`<strong>summary</strong>`,
		`<h2>复现步骤</h2>`,
		`<li>first</li>`,
		`<li>second</li>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("detail report HTML is missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Fatalf("detail report rendered raw script content:\n%s", html)
	}
}

func TestRenderFindingDetailHTMLRejectsEmptyReport(t *testing.T) {
	if _, err := RenderFindingDetailHTML(FindingDetailReport{Title: "empty"}); err == nil {
		t.Fatal("RenderFindingDetailHTML() accepted an empty report")
	}
}
