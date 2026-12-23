package ai

import (
	"fmt"
	"strings"
)

// Replace the previous footer on resume or repeated terminal transitions.
func draftSummary(summary string, confirmed, drafts int) string {
	const prefix = "【证据核对】"
	last := strings.LastIndexByte(summary, '\n') + 1
	if strings.HasPrefix(summary[last:], prefix) || strings.HasPrefix(summary[last:], "【漏洞中心】已登记 ") {
		summary = strings.TrimSuffix(summary[:last], "\n")
	}
	if drafts == 0 {
		return summary
	}
	return strings.TrimSpace(summary + fmt.Sprintf("\n%s已登记 %d 条漏洞，另有 %d 条证据待补充。", prefix, confirmed, drafts))
}
