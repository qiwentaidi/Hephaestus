package scan

import (
	"hephaestus-backend/pkg/webscan"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
)

// GetTemplateListHandler 获取模板列表
func GetTemplateListHandler(c *gin.Context) {
	if err := webscan.EnsurePOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	// 从 WorkFlowDB 获取所有模板 ID
	templateIDs := webscan.GetTemplateList()

	// 按 ID 排序
	sort.Strings(templateIDs)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    templateIDs,
	})
}

func GetPOCTemplateFoldersHandler(c *gin.Context) {
	folders, err := webscan.GetAdditionalPOCTemplateFolders()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "获取追加模板目录失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"folders": folders,
		},
	})
}

func UpdatePOCTemplateFoldersHandler(c *gin.Context) {
	var req pocTemplateFoldersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "请求参数无效: " + err.Error(),
		})
		return
	}

	folders, err := webscan.SetAdditionalPOCTemplateFolders(req.Folders)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "保存追加模板目录失败: " + err.Error(),
		})
		return
	}

	if err := webscan.RefreshPOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"folders": folders,
		},
	})
}

type pocListItem struct {
	FileName              string   `json:"fileName"`
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Author                string   `json:"author"`
	Severity              string   `json:"severity"`
	Description           string   `json:"description"`
	Tags                  []string `json:"tags"`
	RelatedFingerprint    string   `json:"relatedFingerprint"`
	DetectionMethod       string   `json:"detectionMethod"`
	DAST                  bool     `json:"dast"`
	PrincipleDetection    bool     `json:"principleDetection"`
	VulnerabilityCategory string   `json:"vulnerabilityCategory"`
	VulnLabels            []string `json:"vulnLabels"`
	CreatedTime           string   `json:"createdTime"`
	UpdatedTime           string   `json:"updatedTime"`
	ModifiedTime          string   `json:"modifiedTime"`
	SearchContent         string   `json:"-"`
	sortTimes             pocSortTimes
}

// pocSortTimes 是列表默认排序用的时间快照，避免每次比较都重新解析时间字符串。
type pocSortTimes struct {
	created  time.Time
	updated  time.Time
	modified time.Time
}

// primary 返回该模板的排序主时间：创建时间优先，缺失时退回更新时间和文件修改时间。
func (times pocSortTimes) primary() time.Time {
	switch {
	case !times.created.IsZero():
		return times.created
	case !times.updated.IsZero():
		return times.updated
	default:
		return times.modified
	}
}

type vulnLabelBucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type savePoCRequest struct {
	Content string `json:"content"`
}

type pocTemplateFoldersRequest struct {
	Folders []string `json:"folders"`
}

func parseTemplateTags(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '|' || r == '\n' || r == '\t'
	})
	tags := make([]string, 0, len(parts))
	for _, item := range parts {
		tag := strings.TrimSpace(item)
		if tag == "" {
			continue
		}
		tags = append(tags, tag)
	}
	return tags
}

func parsePositiveIntOrDefault(raw string, defaultValue int) int {
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return defaultValue
	}
	return value
}

func parseMetadataBool(metadata map[string]any, key string) bool {
	if metadata == nil {
		return false
	}
	raw, exists := metadata[key]
	if !exists {
		return false
	}

	switch value := raw.(type) {
	case bool:
		return value
	case string:
		normalized := strings.TrimSpace(strings.ToLower(value))
		return normalized == "true" || normalized == "1" || normalized == "yes"
	case int:
		return value != 0
	case int64:
		return value != 0
	case float64:
		return value != 0
	default:
		return false
	}
}

func parseMetadataStringList(metadata map[string]any, key string) []string {
	if metadata == nil {
		return nil
	}
	raw, exists := metadata[key]
	if !exists || raw == nil {
		return nil
	}

	switch value := raw.(type) {
	case string:
		return parseTemplateTags(value)
	case []string:
		return value
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				text = strings.TrimSpace(text)
				if text != "" {
					items = append(items, text)
				}
			}
		}
		return items
	default:
		return nil
	}
}

func resolveRelatedFingerprint(tags []string, metadata map[string]any) string {
	if metadata != nil {
		if productRaw, exists := metadata["product"]; exists {
			if product, ok := productRaw.(string); ok && strings.TrimSpace(product) != "" {
				if vendorRaw, hasVendor := metadata["vendor"]; hasVendor {
					if vendor, ok := vendorRaw.(string); ok && strings.TrimSpace(vendor) != "" {
						return strings.TrimSpace(vendor) + "-" + strings.TrimSpace(product)
					}
				}
				return strings.TrimSpace(product)
			}
		}
	}

	if len(tags) > 0 {
		return tags[0]
	}
	return ""
}

func normalizeCWE(cwe string) string {
	cwe = strings.TrimSpace(cwe)
	if cwe == "" {
		return ""
	}
	upper := strings.ToUpper(cwe)
	if strings.HasPrefix(upper, "CWE-") {
		return upper
	}
	return "CWE-" + upper
}

type pocSearchClause struct {
	Field string
	Value string
}

var pocSearchFieldPattern = regexp.MustCompile(`^([a-zA-Z0-9_.-]+)\s*:\s*(.+)$`)

func splitPoCSearchClauses(input string, separator string) []string {
	text := strings.TrimSpace(input)
	if text == "" {
		return nil
	}

	var result []string
	var current strings.Builder
	var quote byte
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if quote != 0 {
			current.WriteByte(ch)
			if ch == quote && (i == 0 || text[i-1] != '\\') {
				quote = 0
			}
			continue
		}

		if ch == '"' || ch == '\'' {
			quote = ch
			current.WriteByte(ch)
			continue
		}

		if len(separator) > 0 && i+len(separator) <= len(text) && strings.EqualFold(text[i:i+len(separator)], separator) {
			prevOK := i == 0 || unicode.IsSpace(rune(text[i-1]))
			nextIndex := i + len(separator)
			nextOK := nextIndex >= len(text) || unicode.IsSpace(rune(text[nextIndex]))
			if prevOK && nextOK {
				part := strings.TrimSpace(current.String())
				if part != "" {
					result = append(result, part)
				}
				current.Reset()
				for nextIndex < len(text) && unicode.IsSpace(rune(text[nextIndex])) {
					nextIndex++
				}
				i = nextIndex - 1
				continue
			}
		}

		current.WriteByte(ch)
	}

	if tail := strings.TrimSpace(current.String()); tail != "" {
		result = append(result, tail)
	}
	return result
}

func stripPoCSearchWrappingQuotes(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) < 2 {
		return value
	}
	if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
		return value[1 : len(value)-1]
	}
	return value
}

func parsePoCSearchClause(raw string) pocSearchClause {
	clause := strings.TrimSpace(raw)
	match := pocSearchFieldPattern.FindStringSubmatch(clause)
	if len(match) != 3 {
		return pocSearchClause{Value: strings.ToLower(stripPoCSearchWrappingQuotes(clause))}
	}
	return pocSearchClause{
		Field: strings.ToLower(strings.TrimSpace(match[1])),
		Value: strings.ToLower(stripPoCSearchWrappingQuotes(match[2])),
	}
}

func parsePoCSearchQuery(input string) [][]pocSearchClause {
	orClauses := splitPoCSearchClauses(input, "OR")
	if len(orClauses) == 0 {
		return nil
	}

	groups := make([][]pocSearchClause, 0, len(orClauses))
	for _, orClause := range orClauses {
		andClauses := splitPoCSearchClauses(orClause, "AND")
		group := make([]pocSearchClause, 0, len(andClauses))
		for _, andClause := range andClauses {
			parsed := parsePoCSearchClause(andClause)
			if parsed.Value == "" {
				continue
			}
			group = append(group, parsed)
		}
		if len(group) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

func matchPoCSearchClause(item pocListItem, clause pocSearchClause) bool {
	if clause.Value == "" {
		return true
	}

	contains := func(value string) bool {
		return strings.Contains(strings.ToLower(value), clause.Value)
	}
	matchTag := func() bool {
		for _, tag := range item.Tags {
			if contains(tag) {
				return true
			}
		}
		return false
	}
	matchBool := func(value bool) bool {
		switch clause.Value {
		case "true", "1", "yes":
			return value
		case "false", "0", "no":
			return !value
		default:
			return false
		}
	}

	switch clause.Field {
	case "id":
		return contains(item.ID)
	case "name":
		return contains(item.Name)
	case "author":
		return contains(item.Author)
	case "tag", "tags":
		return matchTag()
	case "severity":
		return contains(item.Severity)
	case "method", "detectionmethod":
		return contains(item.DetectionMethod)
	case "principle-detection", "principledetection", "info.metadata.principle-detection":
		return matchBool(item.PrincipleDetection)
	case "cwe", "vulnerabilitycategory":
		return contains(item.VulnerabilityCategory)
	case "", "keyword":
		return contains(item.FileName) ||
			contains(item.ID) ||
			contains(item.Name) ||
			contains(item.Author) ||
			contains(item.Description) ||
			contains(item.RelatedFingerprint) ||
			contains(item.VulnerabilityCategory) ||
			contains(item.DetectionMethod) ||
			contains(item.SearchContent) ||
			matchTag()
	default:
		return false
	}
}

func matchPoCListItem(item pocListItem, keyword string) bool {
	groups := parsePoCSearchQuery(keyword)
	if len(groups) == 0 {
		return true
	}

	for _, group := range groups {
		matched := true
		for _, clause := range group {
			if !matchPoCSearchClause(item, clause) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func containsStringFold(items []string, target string) bool {
	target = strings.TrimSpace(strings.ToLower(target))
	if target == "" {
		return false
	}
	for _, item := range items {
		if strings.ToLower(strings.TrimSpace(item)) == target {
			return true
		}
	}
	return false
}

// pocTemplateTimeLayouts 覆盖模板元数据里出现过的时间写法，日期格式优先命中。
var pocTemplateTimeLayouts = []string{
	"2006-01-02",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	time.RFC3339,
	time.RFC3339Nano,
	"2006-1-2",
	"2006-1-2 15:04:05",
	"2006/01/02",
	"2006/1/2",
}

// parsePoCTemplateTime 解析模板时间；空值或无法识别的写法返回零值。
func parsePoCTemplateTime(raw string) time.Time {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range pocTemplateTimeLayouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

// comparePoCTimeDesc 把较新的时间排在前面；零值时间排在有时间的模板之后。
func comparePoCTimeDesc(left, right time.Time) int {
	return comparePoCTimeOrders(left, right, false)
}

// comparePoCTimeOrders 比较两个时间；零值时间始终排在有时间的模板之后。
func comparePoCTimeOrders(left, right time.Time, ascending bool) int {
	switch {
	case left.Equal(right):
		return 0
	case left.IsZero():
		return 1
	case right.IsZero():
		return -1
	case ascending && left.Before(right):
		return -1
	case ascending:
		return 1
	case left.After(right):
		return -1
	default:
		return 1
	}
}

const (
	poCSortByCreated  = "created"
	poCSortBySeverity = "severity"
)

// poCSeverityRank 把风险等级映射为可比较的序号，未知等级排在最低。
func poCSeverityRank(severity string) int {
	switch strings.ToUpper(strings.TrimSpace(severity)) {
	case "CRITICAL":
		return 5
	case "HIGH":
		return 4
	case "MEDIUM":
		return 3
	case "LOW":
		return 2
	case "INFO":
		return 1
	default:
		return 0
	}
}

// normalizePoCSort 解析排序列和排序方向；未指定或无法识别时返回空值，走默认顺序。
func normalizePoCSort(sortBy, sortOrder string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case poCSortByCreated:
		sortBy = poCSortByCreated
	case poCSortBySeverity:
		sortBy = poCSortBySeverity
	default:
		return "", ""
	}
	if strings.ToLower(strings.TrimSpace(sortOrder)) == "asc" {
		return sortBy, "asc"
	}
	return sortBy, "desc"
}

// comparePoCListOrder 处理显式排序：风险等级按等级序号，公布时间按排序时间；
// 同一等级或同一时间回落到默认顺序（公布时间倒序），保证顺序稳定。
func comparePoCListOrder(left, right pocListItem, sortBy, sortOrder string) int {
	ascending := sortOrder == "asc"
	switch sortBy {
	case poCSortBySeverity:
		leftRank, rightRank := poCSeverityRank(left.Severity), poCSeverityRank(right.Severity)
		if leftRank != rightRank {
			if ascending {
				return leftRank - rightRank
			}
			return rightRank - leftRank
		}
	case poCSortByCreated:
		if cmp := comparePoCTimeOrders(left.sortTimes.primary(), right.sortTimes.primary(), ascending); cmp != 0 {
			return cmp
		}
		return strings.Compare(left.FileName, right.FileName)
	}
	return comparePoCDefaultOrder(left, right)
}

// comparePoCDefaultOrder 定义模板仓库的默认顺序：创建时间倒序，其次更新时间、文件修改时间，
// 最后按文件名正序，保证时间完全相同的模板顺序稳定。
func comparePoCDefaultOrder(left, right pocListItem) int {
	leftTimes, rightTimes := left.sortTimes, right.sortTimes
	if cmp := comparePoCTimeDesc(leftTimes.primary(), rightTimes.primary()); cmp != 0 {
		return cmp
	}
	if cmp := comparePoCTimeDesc(leftTimes.updated, rightTimes.updated); cmp != 0 {
		return cmp
	}
	if cmp := comparePoCTimeDesc(leftTimes.modified, rightTimes.modified); cmp != 0 {
		return cmp
	}
	return strings.Compare(left.FileName, right.FileName)
}

// buildPoCListItem 把缓存的模板转成列表条目，并预先解析排序用的时间。
func buildPoCListItem(fileName string, template webscan.Template) pocListItem {
	tags := parseTemplateTags(template.Info.Tags)
	principleDetection := parseMetadataBool(template.Info.Metadata, "principle-detection")
	detectionMethod := "exploit"
	if principleDetection {
		detectionMethod = "principle"
	}

	item := pocListItem{
		FileName:              fileName,
		ID:                    template.Id,
		Name:                  template.Info.Name,
		Author:                template.Info.Author,
		Severity:              strings.ToUpper(template.Info.Severity),
		Description:           template.Info.Description,
		Tags:                  tags,
		RelatedFingerprint:    resolveRelatedFingerprint(tags, template.Info.Metadata),
		DetectionMethod:       detectionMethod,
		DAST:                  parseMetadataBool(template.Info.Metadata, "dast"),
		PrincipleDetection:    principleDetection,
		VulnerabilityCategory: normalizeCWE(template.Info.Classification.CweID),
		VulnLabels:            parseMetadataStringList(template.Info.Metadata, "vuln-labels"),
		CreatedTime:           template.CreatedTime(),
		UpdatedTime:           template.UpdatedTime(),
		ModifiedTime:          template.ModifiedTime,
		SearchContent:         template.RawContent,
	}
	item.sortTimes = pocSortTimes{
		created:  parsePoCTemplateTime(item.CreatedTime),
		updated:  parsePoCTemplateTime(item.UpdatedTime),
		modified: parsePoCTemplateTime(item.ModifiedTime),
	}
	return item
}

// ListPoCsHandler 获取 PoC 列表
func ListPoCsHandler(c *gin.Context) {
	if err := webscan.EnsurePOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	page := parsePositiveIntOrDefault(c.DefaultQuery("page", "1"), 1)
	pageSize := parsePositiveIntOrDefault(c.DefaultQuery("pageSize", "20"), 20)
	if pageSize > 200 {
		pageSize = 200
	}
	keyword := strings.TrimSpace(c.Query("keyword"))
	selectedVulnLabel := strings.TrimSpace(c.Query("vulnLabel"))
	sortBy, sortOrder := normalizePoCSort(c.Query("sortBy"), c.Query("sortOrder"))

	templateMap := webscan.GetTemplateMapCopy()
	items := make([]pocListItem, 0, len(templateMap))
	for fileName, template := range templateMap {
		items = append(items, buildPoCListItem(fileName, template))
	}

	sort.Slice(items, func(i, j int) bool {
		return comparePoCListOrder(items[i], items[j], sortBy, sortOrder) < 0
	})

	filtered := make([]pocListItem, 0, len(items))
	for _, item := range items {
		if matchPoCListItem(item, keyword) {
			filtered = append(filtered, item)
		}
	}

	labelCounter := make(map[string]int)
	for _, item := range items {
		for _, label := range item.VulnLabels {
			label = strings.TrimSpace(label)
			if label == "" {
				continue
			}
			labelCounter[label]++
		}
	}

	labelBuckets := make([]vulnLabelBucket, 0, len(labelCounter))
	for label, count := range labelCounter {
		labelBuckets = append(labelBuckets, vulnLabelBucket{
			Label: label,
			Count: count,
		})
	}
	sort.Slice(labelBuckets, func(i, j int) bool {
		if labelBuckets[i].Count == labelBuckets[j].Count {
			return labelBuckets[i].Label < labelBuckets[j].Label
		}
		return labelBuckets[i].Count > labelBuckets[j].Count
	})

	totalBeforeVulnLabel := len(items)

	if selectedVulnLabel != "" {
		groupFiltered := make([]pocListItem, 0, len(filtered))
		for _, item := range filtered {
			if containsStringFold(item.VulnLabels, selectedVulnLabel) {
				groupFiltered = append(groupFiltered, item)
			}
		}
		filtered = groupFiltered
	}

	total := len(filtered)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	pagedItems := filtered[start:end]

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":           pagedItems,
			"total":           total,
			"totalAll":        totalBeforeVulnLabel,
			"page":            page,
			"pageSize":        pageSize,
			"vulnLabelGroups": labelBuckets,
		},
	})
}

// GetPoCContentHandler 获取单个 PoC 内容
func GetPoCContentHandler(c *gin.Context) {
	if err := webscan.EnsurePOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	pocID := c.Param("id")
	content, err := webscan.ReadPOCContent(pocID)
	if err != nil {
		switch {
		case os.IsNotExist(err):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"error":   "PoC 文件不存在",
			})
		default:
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"error":   "读取 PoC 失败: " + err.Error(),
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"content": content,
		},
	})
}

// UpdatePoCContentHandler 保存 PoC 内容
func UpdatePoCContentHandler(c *gin.Context) {
	if err := webscan.EnsurePOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	pocID := c.Param("id")

	var req savePoCRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "请求参数无效: " + err.Error(),
		})
		return
	}

	if err := webscan.SavePOCContent(pocID, req.Content); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "保存 PoC 失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"id": pocID,
		},
	})
}

// DeletePoCHandler 删除 PoC 文件
func DeletePoCHandler(c *gin.Context) {
	if err := webscan.EnsurePOCTemplateCache(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "刷新 PoC 模板仓库失败: " + err.Error(),
		})
		return
	}

	pocID := c.Param("id")
	if err := webscan.DeletePOC(pocID); err != nil {
		if os.IsNotExist(err) {
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"error":   "PoC 文件不存在",
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "删除 PoC 失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}
