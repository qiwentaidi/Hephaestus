package ai

import "testing"

func TestDraftSummaryAfterResume(t *testing.T) {
	summary := draftSummary("原摘要", 2, 1)
	if summary != "原摘要\n【证据核对】已登记 2 条漏洞，另有 1 条证据待补充。" || draftSummary(summary, 2, 1) != summary || draftSummary(summary, 3, 0) != "原摘要" {
		t.Fatal(summary)
	}
}
