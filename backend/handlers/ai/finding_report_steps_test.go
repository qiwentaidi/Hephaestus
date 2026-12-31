package ai

import "testing"

func TestNormalizeFindingNumberedMarkdownMatchesDetailParser(t *testing.T) {
	source := "3. 检查文件，限制。\\n4)结论链：宽路径根。\n5. 未在步骤中，保留字面量"
	got := normalizeFindingNumberedMarkdown(source)
	want := "3. 检查文件，限制。\n4. 结论链：宽路径根。\n5. 未在步骤中，保留字面量"
	if got != want {
		t.Fatalf("normalizeFindingNumberedMarkdown() = %q, want %q", got, want)
	}

	doubled := "3. 检查文件，限制。\\\\n4)结论链：宽路径根。"
	wantDoubled := "3. 检查文件，限制。\n4. 结论链：宽路径根。"
	if got := normalizeFindingNumberedMarkdown(doubled); got != wantDoubled {
		t.Fatalf("doubled escape normalization = %q, want %q", got, wantDoubled)
	}

	escapedQuotes := "3. 读 \\\"output\\\" extra。\\n4) 结论链。"
	wantEscapedQuotes := "3. 读 \\\"output\\\" extra。\n4. 结论链。"
	if got := normalizeFindingNumberedMarkdown(escapedQuotes); got != wantEscapedQuotes {
		t.Fatalf("escaped quotes normalization = %q, want %q", got, wantEscapedQuotes)
	}

	inline := "1)检查；2)结论。3. 下一步。"
	wantInline := "1. 检查；\n2. 结论。\n3. 下一步。"
	if got := normalizeFindingNumberedMarkdown(inline); got != wantInline {
		t.Fatalf("inline normalization = %q, want %q", got, wantInline)
	}
}

func TestNormalizeFindingNumberedMarkdownProtectsLiteralContent(t *testing.T) {
	source := "1. 查看 `a。2. b` 和 \"x。2. c\"。2. 下一步。"
	got := normalizeFindingNumberedMarkdown(source)
	want := "1. 查看 `a。2. b` 和 \"x。2. c\"。\n2. 下一步。"
	if got != want {
		t.Fatalf("protected normalization = %q, want %q", got, want)
	}

	versions := "1. 版本从 2.0 升到 3.1。2. 重启服务。"
	wantVersions := "1. 版本从 2.0 升到 3.1。\n2. 重启服务。"
	if got := normalizeFindingNumberedMarkdown(versions); got != wantVersions {
		t.Fatalf("version normalization = %q, want %q", got, wantVersions)
	}

	code := "1. 检查\n```\n4) literal。\\n5) keep\n```\n2. 结束"
	wantCode := "1. 检查\n```\n4) literal。\\n5) keep\n```\n2. 结束"
	if got := normalizeFindingNumberedMarkdown(code); got != wantCode {
		t.Fatalf("code fence changed: %q", got)
	}
}
