// Package findingevidence checks the structure of recorded evidence, not its authenticity.
package findingevidence

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const HTTPField = "本次实际发送或观察了 HTTP/HTTPS 验证请求时填 true。仅引用链接、静态路由或代码不算请求。"
const Guidance = "证据必填。仅保留步骤短标题、脱敏原文、必要的来源和一句观察。不写开场白、免责声明、定性、入口背景、工具参数或重复复现分析。入口线索与上游依据只写在 reproduction，不单独列为证据步骤。实际 HTTP 验证标记 http_verified，每步已有的 RAW HTTP 请求和响应分别放入独立的 http 围栏代码块。静态审计及非 HTTP 提供原始材料即可。缺少记录时不要编造或追加测试。"

var (
	request  = regexp.MustCompile(`^[A-Z]+ [^[:space:]]+ HTTP/(1\.[01]|2(\.0)?|3(\.0)?)$`)
	response = regexp.MustCompile(`^HTTP/(1\.[01]|2(\.0)?|3(\.0)?) [1-5][0-9]{2}( |$)`)
	// A route declaration or documentation URL alone does not attest to a request.
	observed = regexp.MustCompile(`(?im)^[ \t]*(?:(?:\x60{3}|~~~)[ \t]*http[ \t]*\r?$|(?:[A-Z]+ [^[:space:]]+ )?HTTP/[123](?:\.[01])?(?:[ \t]|\r?$)|(?:[$] )?curl[ \t]+)|(?:实测|实际发送|已发送|请求了|访问了|sent|requested)[ ：:]*\b(?:GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS|TRACE|CONNECT)\s+(?:/|https?://)`)
)

func HasHTTPRecord(steps, evidence string) bool {
	return observed.MatchString(steps) || observed.MatchString(evidence)
}

func Validate(_ string, steps, evidence string, isHTTP bool) error {
	switch strings.ToLower(strings.Trim(evidence, " \t\n\r。.-`")) {
	case "", "空", "无", "未记录", "暂无", "未提供", "证据不完整", "n/a", "none", "null", "尚未记录此项内容":
		return errors.New("证据不完整：evidence 为空或只有占位符")
	}
	if !isHTTP && !HasHTTPRecord(steps, evidence) {
		return nil
	}
	var fence string
	var httpBlock, first bool
	count, lineNo, start := 0, 0, 0
	issue := func(line int, reason string) error {
		return fmt.Errorf("证据不完整：evidence 第 %d 步，第 %d 行，%s", count/2+1, line, reason)
	}
	for line := range strings.SplitSeq(evidence, "\n") {
		lineNo++
		line = strings.TrimSpace(line)
		if fence == "" {
			if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
				fence = line[:3]
				start = lineNo
				httpBlock = strings.EqualFold(strings.TrimSpace(line[3:]), "http")
				first = true
			} else if request.MatchString(line) || response.MatchString(line) {
				return issue(lineNo, "报文未放入 http 代码块")
			}
			continue
		}
		if line == fence {
			if httpBlock {
				if first {
					return issue(start, "http 代码块为空")
				}
				count++
			}
			fence = ""
			continue
		}
		if line == "" {
			continue
		}
		if first && httpBlock {
			if count%2 == 0 && !request.MatchString(line) {
				return issue(lineNo, "请求块首行格式错误或顺序颠倒")
			}
			if count%2 == 1 && !response.MatchString(line) {
				return issue(lineNo, "响应块首行格式错误或顺序颠倒")
			}
		} else if request.MatchString(line) || response.MatchString(line) {
			return issue(lineNo, "请将已有请求和响应分别放入独立的 http 代码块")
		}
		first = false
	}
	if fence != "" {
		return issue(start, "代码块未闭合")
	}
	if count == 0 {
		return issue(1, "没有可识别的 http 请求与响应块")
	}
	if count%2 != 0 {
		return issue(lineNo, "缺少对应的响应块")
	}
	return nil
}
