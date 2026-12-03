package subdomain

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/taskstate"
	"hephaestus-backend/pkg/types"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// verifiedResultCondition hides results stored before DNS verification became
// mandatory. New scans never persist an unresolved candidate, so only legacy
// rows can still carry a null/empty address list.
const verifiedResultCondition = "COALESCE(ips, '') NOT IN ('', '[]', 'null')"

// ScopeVerifiedResults applies the DNS verification rule to any query over
// subdomain results, including readers outside this package.
func ScopeVerifiedResults(query *gorm.DB) *gorm.DB {
	return query.Where(verifiedResultCondition)
}

// ScanProgressDetail 保存子域名扫描的双层进度。
type ScanProgressDetail struct {
	TotalDomains          int    `json:"totalDomains"`
	CompletedDomains      int    `json:"completedDomains"`
	CurrentDomain         string `json:"currentDomain"`
	CurrentDomainIndex    int    `json:"currentDomainIndex"`
	CurrentDomainTotal    int    `json:"currentDomainTotal"`
	CurrentDomainResolved int    `json:"currentDomainResolved"`
	CurrentDomainProgress int    `json:"currentDomainProgress"`
	OverallProgress       int    `json:"overallProgress"`
}

// DeleteDomainScanResults removes the stored results of one scan target. Item
// dispatchers use it so a re-run replaces that domain instead of appending a
// second copy of every host.
func DeleteDomainScanResults(taskID string, domain string) error {
	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return deleteDomainScanResultsWithDB(db, taskID, domain)
}

func deleteDomainScanResultsWithDB(db *gorm.DB, taskID string, domain string) error {
	domain = strings.TrimSpace(domain)
	if taskID == "" || domain == "" {
		return nil
	}
	if err := db.Where("task_id = ? AND domain = ?", taskID, domain).
		Delete(&database.SubdomainScanResult{}).Error; err != nil {
		return fmt.Errorf("清理子域名旧结果失败: %w", err)
	}
	return nil
}

// PrepareScanTask resets subdomain-specific progress and results for an existing
// unified attack-surface task. Task creation and lifecycle state are owned by
// vul_scan_task and the shared scan runtime.
func PrepareScanTask(taskID string, config types.SubdomainOption) error {
	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return prepareScanTaskWithDB(db, taskID, config)
}

func prepareScanTaskWithDB(db *gorm.DB, taskID string, config types.SubdomainOption) error {
	return db.Transaction(func(tx *gorm.DB) error {
		task, err := findSubdomainTask(tx, taskID)
		if err != nil {
			return fmt.Errorf("查询统一子域名任务失败: %w", err)
		}
		if err := tx.Where("task_id = ?", taskID).Delete(&database.SubdomainScanResult{}).Error; err != nil {
			return err
		}
		if task.ScanType == "combination" || task.ParentCombinationID != "" {
			return taskstate.SaveCombinationCheckpoint(tx, task.ID, task.Version, "subdomain", "subdomain:scanning", 0, map[string]interface{}{
				"totalCount": len(config.Domains), "currentCount": 0, "progressDetail": map[string]interface{}{},
			})
		}
		return tx.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ?", task.ID, task.Version).
			Updates(map[string]interface{}{
				"progress":        0,
				"total_count":     len(config.Domains),
				"current_count":   0,
				"progress_detail": "{}",
				"error_msg":       "",
				"updated_at":      time.Now(),
			}).Error
	})
}

// UpdateTaskProgressWithDetail 更新任务进度和细分进度。
func UpdateTaskProgressWithDetail(taskID string, progress int, currentCount int, totalCount int, resultCount int, detail *ScanProgressDetail) error {
	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return updateTaskProgressWithDetailDB(db, taskID, progress, currentCount, totalCount, resultCount, detail)
}

func updateTaskProgressWithDetailDB(db *gorm.DB, taskID string, progress int, currentCount int, totalCount int, resultCount int, detail *ScanProgressDetail) error {
	updates := map[string]interface{}{
		"progress":      progress,
		"current_count": currentCount,
		"total_count":   totalCount,
		"updated_at":    time.Now(),
	}
	_ = resultCount // Result count is derived from subdomain_scan_result.

	if detail != nil {
		detailJSON, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("序列化进度详情失败: %w", err)
		}
		updates["progress_detail"] = string(detailJSON)
	}

	task, err := findSubdomainTask(db, taskID)
	if err != nil {
		return fmt.Errorf("查询统一子域名任务失败: %w", err)
	}
	isCombination := task.ScanType == "combination" || task.ParentCombinationID != ""
	stage := "subdomain:scanning"
	if progress >= 100 {
		stage = "subdomain:completed"
	}
	completedDomains, totalDomains := 0, task.TotalCount
	if detail != nil {
		completedDomains, totalDomains = detail.CompletedDomains, detail.TotalDomains
	}
	tracker := taskstate.NewStageTracker(taskstate.ScanCheckpoint(task, "subdomain", isCombination), 30)
	if progress >= 100 {
		tracker.Record("complete", "扫描结束")
	} else {
		tracker.Record("subdomain:scanning", fmt.Sprintf("子域名收集 · 已完成 %d/%d 个域名", completedDomains, totalDomains))
	}
	meta := map[string]interface{}{
		"currentCount": currentCount,
		"totalCount":   totalCount,
		"stageEvents":  tracker.Events(),
	}
	if detail != nil {
		meta["progressDetail"] = detail
	}
	if isCombination {
		return taskstate.SaveCombinationCheckpoint(db, task.ID, task.Version, "subdomain", stage, progress, meta)
	}
	updates["current_stage"] = stage
	updates["checkpoint_json"] = taskstate.MarshalCheckpoint(stage, progress, meta)
	if err := db.Model(&database.VulnScanTask{}).
		Where("id = ? AND version = ?", task.ID, task.Version).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("更新任务进度失败: %w", err)
	}
	return nil
}

func findSubdomainTask(db *gorm.DB, taskID string) (database.VulnScanTask, error) {
	var task database.VulnScanTask
	if err := db.Where("id = ?", taskID).Order("version DESC").Take(&task).Error; err != nil {
		return task, err
	}
	if task.ScanType != "subdomain" && task.ScanType != "combination" {
		return task, gorm.ErrRecordNotFound
	}
	return task, nil
}

// SaveScanResult 保存扫描结果
func SaveScanResult(taskID string, result SubdomainResult) error {
	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return saveScanResultWithDB(db, taskID, result)
}

func saveScanResultWithDB(db *gorm.DB, taskID string, result SubdomainResult) error {
	return upsertScanResultsWithDB(db, taskID, []SubdomainResult{result})
}

// mergeSubdomainResult folds a repeated emission of the same host into the
// first one: sources combine, and the newest resolved answer wins.
func mergeSubdomainResult(base SubdomainResult, incoming SubdomainResult) SubdomainResult {
	combined := append(append([]string(nil), base.Sources...), incoming.Sources...)
	base.Sources = normalizeSources(combined, base.Source)
	base.Source = firstSource(base.Sources)
	if len(incoming.IPs) > 0 {
		base.IPs = incoming.IPs
		base.AssetType = incoming.AssetType
		base.AssetName = incoming.AssetName
		base.IsWildcard = incoming.IsWildcard
		base.ResolutionError = incoming.ResolutionError
	}
	return base
}

// upsertScanResultsWithDB writes a batch idempotently. The same task/domain/
// host identity updates the existing row instead of appending another copy, so
// re-runs and racing dispatchers cannot duplicate results.
func upsertScanResultsWithDB(db *gorm.DB, taskID string, results []SubdomainResult) error {
	if len(results) == 0 {
		return nil
	}

	merged := make(map[string]SubdomainResult, len(results))
	order := make([]string, 0, len(results))
	for _, result := range results {
		key := result.Domain + "\x00" + result.Subdomain
		if existing, ok := merged[key]; ok {
			merged[key] = mergeSubdomainResult(existing, result)
			continue
		}
		merged[key] = result
		order = append(order, key)
	}

	return db.Transaction(func(tx *gorm.DB) error {
		domains := make([]string, 0, len(merged))
		subdomains := make([]string, 0, len(merged))
		seenDomains := make(map[string]struct{}, len(merged))
		seenSubdomains := make(map[string]struct{}, len(merged))
		for _, result := range merged {
			if _, ok := seenDomains[result.Domain]; !ok {
				seenDomains[result.Domain] = struct{}{}
				domains = append(domains, result.Domain)
			}
			if _, ok := seenSubdomains[result.Subdomain]; !ok {
				seenSubdomains[result.Subdomain] = struct{}{}
				subdomains = append(subdomains, result.Subdomain)
			}
		}

		var existingRows []database.SubdomainScanResult
		if err := tx.Where("task_id = ? AND domain IN ? AND subdomain IN ?", taskID, domains, subdomains).
			Find(&existingRows).Error; err != nil {
			return fmt.Errorf("查询已有扫描结果失败: %w", err)
		}
		existingByKey := make(map[string]database.SubdomainScanResult, len(existingRows))
		for _, row := range existingRows {
			existingByKey[row.Domain+"\x00"+row.Subdomain] = row
		}

		inserts := make([]database.SubdomainScanResult, 0, len(merged))
		for _, key := range order {
			result := merged[key]
			row, err := buildSubdomainResultRow(taskID, result)
			if err != nil {
				return err
			}
			previous, exists := existingByKey[key]
			if !exists {
				inserts = append(inserts, row)
				continue
			}
			sources := normalizeSources(append(parseStoredSources(previous.Sources, previous.Source), result.Sources...), result.Source)
			sourcesJSON, err := json.Marshal(sources)
			if err != nil {
				return fmt.Errorf("序列化来源列表失败: %w", err)
			}
			updates := map[string]interface{}{
				"ips":              row.IPs,
				"asset_type":       row.AssetType,
				"asset_name":       row.AssetName,
				"is_wildcard":      row.IsWildcard,
				"resolution_error": row.ResolutionError,
				"source":           firstSource(sources),
				"sources":          string(sourcesJSON),
			}
			if err := tx.Model(&database.SubdomainScanResult{}).Where("id = ?", previous.ID).Updates(updates).Error; err != nil {
				return fmt.Errorf("更新扫描结果失败: %w", err)
			}
		}

		if len(inserts) > 0 {
			// DoNothing keeps a concurrent writer's row instead of failing the
			// whole batch; its data is equivalent because both resolved the host.
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(inserts, 100).Error; err != nil {
				return fmt.Errorf("批量保存扫描结果失败: %w", err)
			}
		}
		return nil
	})
}

func buildSubdomainResultRow(taskID string, result SubdomainResult) (database.SubdomainScanResult, error) {
	ipsJSON, err := json.Marshal(result.IPs)
	if err != nil {
		return database.SubdomainScanResult{}, fmt.Errorf("序列化IP列表失败: %w", err)
	}
	sources := normalizeSources(result.Sources, result.Source)
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return database.SubdomainScanResult{}, fmt.Errorf("序列化来源列表失败: %w", err)
	}
	return database.SubdomainScanResult{
		ResolutionError: result.ResolutionError,
		ID:              database.GenerateNanoid(),
		TaskID:          taskID,
		Domain:          result.Domain,
		Subdomain:       result.Subdomain,
		IPs:             string(ipsJSON),
		AssetType:       result.AssetType,
		AssetName:       result.AssetName,
		Source:          firstSource(sources),
		Sources:         string(sourcesJSON),
		IsWildcard:      result.IsWildcard,
	}, nil
}

// BatchSaveScanResults 批量保存扫描结果
func BatchSaveScanResults(taskID string, results []SubdomainResult) error {
	if len(results) == 0 {
		return nil
	}

	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return batchSaveScanResultsWithDB(db, taskID, results)
}

func batchSaveScanResultsWithDB(db *gorm.DB, taskID string, results []SubdomainResult) error {
	return upsertScanResultsWithDB(db, taskID, results)
}

func AddScanResultSource(taskID string, domain string, subdomains []string, source string) error {
	source = strings.TrimSpace(source)
	if taskID == "" || domain == "" || len(subdomains) == 0 || source == "" {
		return nil
	}

	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}

	var records []database.SubdomainScanResult
	if err := db.Where("task_id = ? AND domain = ? AND subdomain IN ?", taskID, domain, subdomains).
		Find(&records).Error; err != nil {
		return fmt.Errorf("查询已有扫描结果失败: %w", err)
	}

	for _, record := range records {
		sources := normalizeSources(append(parseStoredSources(record.Sources, record.Source), source), "")
		sourcesJSON, err := json.Marshal(sources)
		if err != nil {
			return fmt.Errorf("序列化来源列表失败: %w", err)
		}
		if err := db.Model(&database.SubdomainScanResult{}).
			Where("id = ?", record.ID).
			Updates(map[string]interface{}{
				"source":  firstSource(sources),
				"sources": string(sourcesJSON),
			}).Error; err != nil {
			return fmt.Errorf("更新扫描结果来源失败: %w", err)
		}
	}

	return nil
}

// GetScanResults 获取任务的扫描结果
// wildcardFilters 可选值为 all、exclude、only；省略时保持查询全部结果的行为。
func GetScanResults(taskID string, limit int, offset int, searchQuery string, sourceFilter string, wildcardFilters ...string) ([]SubdomainResult, int64, error) {
	db, err := database.GetDB()
	if err != nil {
		return nil, 0, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	wildcardFilter := ""
	if len(wildcardFilters) > 0 {
		wildcardFilter = wildcardFilters[0]
	}
	return getScanResultsWithDB(db, taskID, limit, offset, searchQuery, sourceFilter, wildcardFilter)
}

func getScanResultsWithDB(db *gorm.DB, taskID string, limit int, offset int, searchQuery string, sourceFilter string, wildcardFilter string) ([]SubdomainResult, int64, error) {
	// 构建基础查询条件
	baseQuery := ScopeVerifiedResults(db.Model(&database.SubdomainScanResult{}).Where("task_id = ?", taskID))

	// 添加搜索条件
	if searchQuery != "" {
		searchPattern := "%" + searchQuery + "%"
		baseQuery = baseQuery.Where("subdomain LIKE ? OR domain LIKE ?", searchPattern, searchPattern)
	}

	// 添加来源筛选
	if sourceFilter != "" && sourceFilter != "all" {
		sourceFilter = strings.TrimSpace(sourceFilter)
		if sourceFilter != "" {
			sourcePattern, _ := json.Marshal(sourceFilter)
			baseQuery = baseQuery.Where("source = ? OR sources LIKE ?", sourceFilter, "%"+string(sourcePattern)+"%")
		}
	}

	switch wildcardFilter {
	case "exclude":
		baseQuery = baseQuery.Where("is_wildcard = ?", false)
	case "only":
		baseQuery = baseQuery.Where("is_wildcard = ?", true)
	}

	var total int64
	if err := baseQuery.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("查询结果总数失败: %w", err)
	}

	var resultRecords []database.SubdomainScanResult
	query := baseQuery.Order("created_at DESC, id DESC")

	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	if err := query.Find(&resultRecords).Error; err != nil {
		return nil, 0, fmt.Errorf("查询扫描结果失败: %w", err)
	}

	results := make([]SubdomainResult, len(resultRecords))
	for i, rr := range resultRecords {
		var ips []string
		if err := json.Unmarshal([]byte(rr.IPs), &ips); err != nil {
			return nil, 0, fmt.Errorf("解析IP列表失败: %w", err)
		}
		sources := parseStoredSources(rr.Sources, rr.Source)

		results[i] = SubdomainResult{
			ResolutionError: rr.ResolutionError,
			Domain:          rr.Domain,
			Subdomain:       rr.Subdomain,
			IPs:             ips,
			AssetType:       rr.AssetType,
			AssetName:       rr.AssetName,
			Source:          firstSource(sources),
			Sources:         sources,
			IsWildcard:      rr.IsWildcard,
		}
	}

	return results, total, nil
}

func parseStoredSources(storedSources string, fallbackSource string) []string {
	var sources []string
	if strings.TrimSpace(storedSources) != "" {
		if err := json.Unmarshal([]byte(storedSources), &sources); err == nil {
			return normalizeSources(sources, fallbackSource)
		}
	}
	return normalizeSources(nil, fallbackSource)
}

// GetScanResultSourceStats 统计整个任务的来源数量，不受分页或结果筛选影响。
func GetScanResultSourceStats(taskID string) (map[string]int64, error) {
	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return getScanResultSourceStatsWithDB(db, taskID)
}

func getScanResultSourceStatsWithDB(db *gorm.DB, taskID string) (map[string]int64, error) {
	var groups []struct {
		Source      string
		Sources     string
		ResultCount int64
	}
	if err := ScopeVerifiedResults(db.Model(&database.SubdomainScanResult{}).
		Select("source, sources, COUNT(*) AS result_count").
		Where("task_id = ?", taskID)).
		Group("source, sources").
		Scan(&groups).Error; err != nil {
		return nil, fmt.Errorf("统计扫描结果来源失败: %w", err)
	}
	stats := make(map[string]int64)
	for _, group := range groups {
		for _, source := range parseStoredSources(group.Sources, group.Source) {
			stats[source] += group.ResultCount
		}
	}
	return stats, nil
}

func GetAllScanResults(taskID string, batchSize int, searchQuery string, sourceFilter string) ([]SubdomainResult, int64, error) {
	if batchSize <= 0 {
		batchSize = 500
	}

	offset := 0
	allResults := make([]SubdomainResult, 0, batchSize)
	var total int64

	for {
		results, currentTotal, err := GetScanResults(taskID, batchSize, offset, searchQuery, sourceFilter)
		if err != nil {
			return nil, 0, err
		}
		total = currentTotal

		if len(results) == 0 {
			break
		}

		allResults = append(allResults, results...)
		offset += len(results)

		if int64(offset) >= total || len(results) < batchSize {
			break
		}
	}

	return allResults, total, nil
}
