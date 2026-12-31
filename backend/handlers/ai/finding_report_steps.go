package ai

import (
	"regexp"
	"strconv"
	"strings"
)

var findingListFirstPattern = regexp.MustCompile(`^([ \t]*)(\d{1,4})([)）、]|[.．])([ \t]*)`)
var findingProtectedRangePattern = regexp.MustCompile("`[^`]*`" + `|\\".*?\\"` + "|\"(?:\\\\.|[^\"\\\\])*\"|'[^']*'")
var findingInlineStepPattern = regexp.MustCompile(`([。；;]|\.[ \t]+)([ \t]*)(\d{1,4})([)）、]|[.．])([ \t]*)`)

// normalizeFindingNumberedMarkdown applies the same legacy numbered-step
// recovery as the finding detail page before delivering an exported report.
// It ensures goldmark sees real line boundaries and space-delimited markers.
func normalizeFindingNumberedMarkdown(source string) string {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	var b strings.Builder
	var fenceChar byte
	fenceLen := 0
	for index, line := range lines {
		if fenceLen > 0 {
			b.WriteString(line)
			if char, length, ok := findingCodeFence(line); ok && char == fenceChar && length >= fenceLen && findingFenceRestEmpty(line, length) {
				fenceLen = 0
			}
		} else if char, length, ok := findingCodeFence(line); ok {
			fenceChar, fenceLen = char, length
			b.WriteString(line)
		} else {
			b.WriteString(normalizeFindingListLine(line))
		}
		if index < len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func normalizeFindingListLine(line string) string {
	match := findingListFirstPattern.FindStringSubmatchIndex(line)
	if match == nil {
		return line
	}
	marker := line[match[6]:match[7]]
	afterMarker := match[1]
	if (marker == "." || marker == "．") && afterMarker == match[7] && afterMarker < len(line) && findingDigit(line[afterMarker]) {
		return line
	}
	expected, err := strconv.Atoi(line[match[4]:match[5]])
	if err != nil {
		return line
	}
	expected++
	content := line[afterMarker:]
	content = transformFindingProtectedRanges(content, func(part string) string {
		part = splitFindingEscapedSteps(part, &expected)
		return splitFindingInlineSteps(part, &expected)
	})
	return line[match[2]:match[3]] + line[match[4]:match[5]] + ". " + content
}

func transformFindingProtectedRanges(text string, transform func(string) string) string {
	matches := findingProtectedRangePattern.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return transform(text)
	}
	var b strings.Builder
	last := 0
	for _, match := range matches {
		b.WriteString(transform(text[last:match[0]]))
		b.WriteString(text[match[0]:match[1]])
		last = match[1]
	}
	b.WriteString(transform(text[last:]))
	return b.String()
}

func splitFindingEscapedSteps(text string, expected *int) string {
	var b strings.Builder
	for i := 0; i < len(text); {
		slashEnd := i
		for slashEnd < len(text) && text[slashEnd] == '\\' {
			slashEnd++
		}
		if slashEnd > i && slashEnd < len(text) && text[slashEnd] == 'n' {
			pos := slashEnd + 1
			for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t') {
				pos++
			}
			start := pos
			for pos < len(text) && pos-start < 4 && findingDigit(text[pos]) {
				pos++
			}
			if pos > start {
				number, _ := strconv.Atoi(text[start:pos])
				if after, ok := findingStepMarker(text, pos); ok && number == *expected {
					b.WriteString("\n")
					b.WriteString(strconv.Itoa(number))
					b.WriteString(". ")
					*expected++
					i = after
					continue
				}
			}
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

func splitFindingInlineSteps(text string, expected *int) string {
	matches := findingInlineStepPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] < last {
			continue
		}
		marker := text[match[8]:match[9]]
		afterMarker := match[9] + (match[11] - match[10])
		if (marker == "." || marker == "．") && match[11] == match[10] && afterMarker < len(text) && findingDigit(text[afterMarker]) {
			continue
		}
		number, err := strconv.Atoi(text[match[6]:match[7]])
		if err != nil || number != *expected {
			continue
		}
		boundary := text[match[2]:match[3]]
		if strings.HasPrefix(boundary, ".") {
			boundary = "."
		}
		b.WriteString(text[last:match[0]])
		b.WriteString(boundary)
		b.WriteString("\n")
		b.WriteString(strconv.Itoa(number))
		b.WriteString(". ")
		last = match[1]
		*expected++
		if last >= len(text) {
			break
		}
	}
	b.WriteString(text[last:])
	return b.String()
}

func findingStepMarker(text string, pos int) (int, bool) {
	if pos >= len(text) {
		return pos, false
	}
	marker := ""
	if text[pos] == ')' || text[pos] == '.' {
		marker = text[pos : pos+1]
	} else {
		for _, candidate := range []string{"）", "、", "．"} {
			if strings.HasPrefix(text[pos:], candidate) {
				marker = candidate
				break
			}
		}
	}
	if marker == "" {
		return pos, false
	}
	markerLength := len(marker)
	after := pos + markerLength
	for after < len(text) && (text[after] == ' ' || text[after] == '\t') {
		after++
	}
	if (marker == "." || marker == "．") && after == pos+markerLength && after < len(text) && findingDigit(text[after]) {
		return pos, false
	}
	return after, true
}

func findingDigit(value byte) bool { return value >= '0' && value <= '9' }

func findingCodeFence(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	char := trimmed[0]
	if char != '`' && char != '~' {
		return 0, 0, false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	if length < 3 {
		return 0, 0, false
	}
	if char == '`' && strings.ContainsRune(trimmed[length:], '`') {
		return 0, 0, false
	}
	return char, length, true
}

func findingFenceRestEmpty(line string, length int) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return length <= len(trimmed) && strings.TrimSpace(trimmed[length:]) == ""
}
