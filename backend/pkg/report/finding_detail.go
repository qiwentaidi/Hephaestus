package report

import (
	"bytes"
	"fmt"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// FindingDetailMeta is one item in the finding summary card.
type FindingDetailMeta struct {
	Label string
	Value string
	Wide  bool
}

// FindingDetailSection is one report section in a single-finding export.
type FindingDetailSection struct {
	Title    string
	Markdown string
}

// FindingDetailReport is the single-finding HTML export. Its order and labels
// intentionally follow the finding detail page rather than the list report.
type FindingDetailReport struct {
	Title         string
	Severity      string
	SeverityLabel string
	Status        string
	StatusLabel   string
	Meta          []FindingDetailMeta
	Sections      []FindingDetailSection
}

// RenderFindingDetailHTML renders a standalone single-finding report that
// mirrors the detail page header, metadata card, and report section layout.
func RenderFindingDetailHTML(doc FindingDetailReport) ([]byte, error) {
	if strings.TrimSpace(doc.Title) == "" {
		doc.Title = "漏洞详情"
	}
	renderer := goldmark.New(goldmark.WithExtensions(extension.GFM))
	var sections strings.Builder
	for _, section := range doc.Sections {
		if strings.TrimSpace(section.Markdown) == "" {
			continue
		}
		var rendered bytes.Buffer
		if err := renderer.Convert([]byte(section.Markdown), &rendered); err != nil {
			return nil, fmt.Errorf("render finding section %q: %w", section.Title, err)
		}
		sections.WriteString(`<section class="report-section"><h2>`)
		sections.WriteString(html.EscapeString(section.Title))
		sections.WriteString(`</h2><div class="report-section-body">`)
		sections.Write(rendered.Bytes())
		sections.WriteString(`</div></section>`)
	}
	if sections.Len() == 0 {
		return nil, fmt.Errorf("finding report content is empty")
	}

	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"/>`)
	b.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1"/>`)
	b.WriteString("<title>")
	b.WriteString(html.EscapeString(doc.Title))
	b.WriteString("</title><style>")
	b.WriteString(reportHTMLCoreStyle)
	b.WriteString(reportHTMLMarkdownBodyStyle)
	b.WriteString(reportHTMLFindingDetailStyle)
	b.WriteString(`</style></head><body><div class="container finding-detail"><header><div class="finding-badges">`)
	severityLabel := findingDetailFirstNonEmpty(doc.SeverityLabel, doc.Severity, "未评级")
	b.WriteString(`<span class="badge sev-`)
	b.WriteString(findingDetailSeverityClass(doc.Severity))
	b.WriteString(`">`)
	b.WriteString(html.EscapeString(severityLabel))
	b.WriteString(`</span>`)
	statusLabel := findingDetailFirstNonEmpty(doc.StatusLabel, doc.Status, "未记录")
	b.WriteString(`<span class="badge"><span class="status-dot status-`)
	b.WriteString(findingDetailStatusClass(doc.Status))
	b.WriteString(`"></span>`)
	b.WriteString(html.EscapeString(statusLabel))
	b.WriteString(`</span></div><h1 class="finding-title">`)
	b.WriteString(html.EscapeString(doc.Title))
	b.WriteString(`</h1>`)
	if len(doc.Meta) > 0 {
		b.WriteString(`<dl class="finding-meta">`)
		for _, item := range doc.Meta {
			if item.Wide {
				b.WriteString(`<div class="wide">`)
			} else {
				b.WriteString(`<div>`)
			}
			b.WriteString(`<dt>`)
			b.WriteString(html.EscapeString(item.Label))
			b.WriteString(`</dt><dd>`)
			b.WriteString(html.EscapeString(item.Value))
			b.WriteString(`</dd></div>`)
		}
		b.WriteString(`</dl>`)
	}
	b.WriteString(`</header><main class="report-body finding-report">`)
	b.WriteString(sections.String())
	b.WriteString(`</main></div></body></html>`)
	return []byte(b.String()), nil
}

func findingDetailFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func findingDetailSeverityClass(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "critical", "high", "medium", "low":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "info"
	}
}

func findingDetailStatusClass(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "open", "in_progress", "fixed", "false_positive", "ignored":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "default"
	}
}

const reportHTMLFindingDetailStyle = `.finding-detail{max-width:1120px}` +
	`.finding-detail .finding-badges{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-bottom:10px}` +
	`.finding-detail .badge{display:inline-flex;align-items:center;gap:6px;border:1px solid #e2e8f0;border-radius:6px;padding:2px 8px;font-size:12px;font-weight:500;line-height:18px;white-space:nowrap}` +
	`.finding-detail .badge.sev-critical{border-color:rgba(239,68,68,.35);background:rgba(239,68,68,.1);color:#b91c1c}` +
	`.finding-detail .badge.sev-high{border-color:rgba(249,115,22,.35);background:rgba(249,115,22,.1);color:#c2410c}` +
	`.finding-detail .badge.sev-medium{border-color:rgba(245,158,11,.35);background:rgba(245,158,11,.1);color:#b45309}` +
	`.finding-detail .badge.sev-low{border-color:rgba(132,204,22,.35);background:rgba(132,204,22,.1);color:#4d7c0f}` +
	`.finding-detail .badge.sev-info{border-color:#e2e8f0;background:#f1f5f9;color:#64748b}` +
	`.finding-detail .status-dot{width:9px;height:9px;border-radius:50%;background:#94a3b8}` +
	`.finding-detail .status-dot.status-open{background:#f59e0b}` +
	`.finding-detail .status-dot.status-in_progress{background:#2563eb}` +
	`.finding-detail .status-dot.status-fixed{background:#10b981}` +
	`.finding-detail .finding-title{margin:8px 0 14px;font-size:28px;font-weight:600;line-height:1.25;letter-spacing:0;overflow-wrap:anywhere}` +
	`.finding-detail .finding-meta{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px 28px;padding:14px 20px;margin:0;border:1px solid #e2e8f0;border-radius:12px;background:#fff}` +
	`.finding-detail .finding-meta>div{display:grid;grid-template-columns:5rem minmax(0,1fr);gap:10px;align-items:baseline;min-width:0}` +
	`.finding-detail .finding-meta dt{font-size:12px;line-height:18px;color:#64748b}` +
	`.finding-detail .finding-meta dd{margin:0;font-size:13px;line-height:20px;font-weight:400;overflow-wrap:anywhere}` +
	`.finding-detail .finding-meta .wide{grid-column:1/-1}` +
	`.finding-detail .report-body{margin-top:18px;padding:22px 28px;border-radius:12px}` +
	`.finding-detail .report-body h2{margin:0 0 10px;padding:0;border:0;font-size:18px;font-weight:600;line-height:1.5}` +
	`.finding-detail .report-section{padding:18px 0}` +
	`.finding-detail .report-section+.report-section{border-top:1px solid #e2e8f0}` +
	`.finding-detail .report-section:first-child{padding-top:0}` +
	`.finding-detail .report-section:last-child{padding-bottom:0}` +
	`@media (max-width:1020px){.finding-detail .finding-meta{grid-template-columns:repeat(2,minmax(0,1fr))}}` +
	`@media (max-width:720px){.finding-detail .finding-title{font-size:22px}.finding-detail .report-body{padding:16px 14px}}` +
	`@media (max-width:640px){.finding-detail .finding-meta{grid-template-columns:minmax(0,1fr);padding:14px}.finding-detail .report-section{padding:10px 0}}`
