package scan

import (
	"sort"
	"testing"

	"hephaestus-backend/pkg/webscan"
)

func pocTemplateWithTimes(createdAt, updatedAt, modifiedAt string) webscan.Template {
	metadata := map[string]any{}
	if createdAt != "" {
		metadata["create-at"] = createdAt
	}
	if updatedAt != "" {
		metadata["update-at"] = updatedAt
	}
	return webscan.Template{
		Id: "test-template",
		Info: webscan.TemplateInfo{
			Name:     "Test Template",
			Metadata: metadata,
		},
		ModifiedTime: modifiedAt,
	}
}

func sortedPocFileNames(items []pocListItem) []string {
	sort.Slice(items, func(i, j int) bool {
		return comparePoCDefaultOrder(items[i], items[j]) < 0
	})
	fileNames := make([]string, 0, len(items))
	for _, item := range items {
		fileNames = append(fileNames, item.FileName)
	}
	return fileNames
}

func TestComparePoCDefaultOrderSortsByCreatedTime(t *testing.T) {
	// 模板文件的修改时间相同，只有 metadata 里的创建时间不同；默认顺序必须按创建时间倒序，
	// 而不是退回文件名（模板 ID）顺序。
	items := []pocListItem{
		buildPoCListItem("CVE-2016-10973.yaml", pocTemplateWithTimes("2026-08-19", "2026-08-19", "2026-07-17")),
		buildPoCListItem("CVE-2026-0257.yaml", pocTemplateWithTimes("2026-07-17", "2026-07-17", "2026-07-17")),
		buildPoCListItem("CVE-2026-0561.yaml", pocTemplateWithTimes("2026-09-07", "2026-09-07", "2026-07-17")),
	}

	got := sortedPocFileNames(items)
	want := []string{"CVE-2026-0561.yaml", "CVE-2016-10973.yaml", "CVE-2026-0257.yaml"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("unexpected order: got %v, want %v", got, want)
		}
	}
}

func TestComparePoCDefaultOrderFallsBackToUpdatedAndModifiedTime(t *testing.T) {
	items := []pocListItem{
		buildPoCListItem("created.yaml", pocTemplateWithTimes("2026-07-17", "", "2026-07-17")),
		buildPoCListItem("updated-only.yaml", pocTemplateWithTimes("", "2026-11-20", "2026-07-17")),
		buildPoCListItem("modified-only.yaml", pocTemplateWithTimes("", "", "2026-10-01")),
		buildPoCListItem("no-time.yaml", pocTemplateWithTimes("", "", "")),
	}

	got := sortedPocFileNames(items)
	want := []string{"updated-only.yaml", "modified-only.yaml", "created.yaml", "no-time.yaml"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("unexpected order: got %v, want %v", got, want)
		}
	}
}

func TestComparePoCDefaultOrderBreaksTiesDeterministically(t *testing.T) {
	// 创建时间相同时先比更新时间，更新时间和文件名也相同时顺序必须稳定。
	items := []pocListItem{
		buildPoCListItem("b.yaml", pocTemplateWithTimes("2026-07-17", "2026-08-01", "2026-07-17")),
		buildPoCListItem("c.yaml", pocTemplateWithTimes("2026-07-17", "2026-09-01", "2026-07-17")),
		buildPoCListItem("a.yaml", pocTemplateWithTimes("2026-07-17", "2026-08-01", "2026-07-17")),
	}

	got := sortedPocFileNames(items)
	want := []string{"c.yaml", "a.yaml", "b.yaml"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("unexpected order: got %v, want %v", got, want)
		}
	}
}

func TestParsePoCTemplateTimeAcceptsTemplateFormats(t *testing.T) {
	cases := map[string]bool{
		"2026-08-19":           true,
		"2026-08-19 10:20:30":  true,
		"2026-08-19T10:20:30Z": true,
		"2026/8/19":            true,
		"2026-8-9":             true,
		"":                     false,
		"not-a-date":           false,
	}
	for raw, wantValid := range cases {
		parsed := parsePoCTemplateTime(raw)
		if parsed.IsZero() == wantValid {
			t.Fatalf("parsePoCTemplateTime(%q) valid = %v, want %v", raw, !parsed.IsZero(), wantValid)
		}
	}
}
