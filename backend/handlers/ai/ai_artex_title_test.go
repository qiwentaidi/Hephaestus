package ai

import (
	"strings"
	"testing"
)

func TestOrchestrationConversationTitleUsesObjective(t *testing.T) {
	objective := "请对下面URL目标进行渗透测试漏洞挖掘"
	for _, role := range []string{"controller", "planner"} {
		got := orchestrationConversationTitle(objective, "接码平台")
		if got != objective {
			t.Fatalf("%s title %q should be the bare run objective", role, got)
		}
		if strings.Contains(got, "接码平台") {
			t.Fatalf("%s title %q fell back to the project name", role, got)
		}
	}
	if got := orchestrationConversationTitle("  ", "接码平台"); got != "接码平台" {
		t.Fatalf("empty objective fallback = %q", got)
	}
	if got := orchestrationConversationTitle("第一行\n第二行", ""); got != "第一行 第二行" {
		t.Fatalf("objective should be compacted into one line, got %q", got)
	}
}

func TestOrchestrationConversationTitleTruncatesLongObjective(t *testing.T) {
	got := orchestrationConversationTitle(strings.Repeat("目标", 100), "")
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("long objective should be truncated, got %q", got)
	}
}
