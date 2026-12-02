package database

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"hephaestus-backend/pkg/logger"
)

const (
	subdomainResultIdentityIndex = "idx_subdomain_scan_result_identity"
	duplicateGroupBatchSize      = 200
	duplicateDeleteBatchSize     = 500
)

type subdomainResultIdentity struct {
	TaskID    string `gorm:"column:task_id"`
	Domain    string `gorm:"column:domain"`
	Subdomain string `gorm:"column:subdomain"`
}

func (i subdomainResultIdentity) key() string {
	return i.TaskID + "\x00" + i.Domain + "\x00" + i.Subdomain
}

// dedupeSubdomainResults repairs result rows written before dispatched items
// were scoped to their own target: those runs appended a full copy of every host
// per extra item. Duplicates are merged into one row (sources combined, newest
// resolved answer kept) so the identity (task_id, domain, subdomain) is unique
// before the identity index is created.
func dedupeSubdomainResults(ctx context.Context, db *gorm.DB) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !db.Migrator().HasTable(&SubdomainScanResult{}) {
		return true, nil
	}

	type identityGroup struct {
		TaskID    string `gorm:"column:task_id"`
		Domain    string `gorm:"column:domain"`
		Subdomain string `gorm:"column:subdomain"`
		Cnt       int64  `gorm:"column:cnt"`
	}
	var groups []identityGroup
	if err := db.Model(&SubdomainScanResult{}).
		Select("task_id, domain, subdomain, COUNT(*) AS cnt").
		Group("task_id, domain, subdomain").
		Having("COUNT(*) > 1").
		Scan(&groups).Error; err != nil {
		return false, fmt.Errorf("统计重复子域名结果失败: %w", err)
	}

	merged := 0
	for start := 0; start < len(groups); start += duplicateGroupBatchSize {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		end := start + duplicateGroupBatchSize
		if end > len(groups) {
			end = len(groups)
		}
		batch := make([]subdomainResultIdentity, 0, end-start)
		for _, group := range groups[start:end] {
			batch = append(batch, subdomainResultIdentity{TaskID: group.TaskID, Domain: group.Domain, Subdomain: group.Subdomain})
		}
		removed, err := mergeDuplicateSubdomainResultBatch(db, batch)
		if err != nil {
			return false, err
		}
		merged += removed
	}
	if merged > 0 {
		logger.Info("已合并 %d 条重复子域名结果", merged)
	}
	return true, nil
}

// ensureSubdomainResultIdentityIndex is repeatable because a GORM table rebuild
// (SQLite) or a manual schema restore can drop the index; it is what keeps
// concurrent writers idempotent.
func ensureSubdomainResultIdentityIndex(ctx context.Context, db *gorm.DB) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !db.Migrator().HasTable(&SubdomainScanResult{}) {
		return true, nil
	}
	if db.Migrator().HasIndex(&SubdomainScanResult{}, subdomainResultIdentityIndex) {
		return true, nil
	}
	if err := db.Exec("CREATE UNIQUE INDEX " + subdomainResultIdentityIndex + " ON subdomain_scan_result (task_id, domain, subdomain)").Error; err != nil {
		return false, fmt.Errorf("创建子域名结果唯一索引失败: %w", err)
	}
	return true, nil
}

// mergeDuplicateSubdomainResultBatch loads one page of duplicate identities and
// merges each group in memory: one read, at most one write per changed row and
// one batched delete.
func mergeDuplicateSubdomainResultBatch(db *gorm.DB, identities []subdomainResultIdentity) (int, error) {
	if len(identities) == 0 {
		return 0, nil
	}
	conditions := make([]string, 0, len(identities))
	args := make([]interface{}, 0, len(identities)*3)
	for _, identity := range identities {
		conditions = append(conditions, "(task_id = ? AND domain = ? AND subdomain = ?)")
		args = append(args, identity.TaskID, identity.Domain, identity.Subdomain)
	}
	var rows []SubdomainScanResult
	if err := db.Where(strings.Join(conditions, " OR "), args...).Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("读取重复子域名结果失败: %w", err)
	}

	byKey := make(map[string][]SubdomainScanResult, len(identities))
	for _, row := range rows {
		key := subdomainResultIdentity{TaskID: row.TaskID, Domain: row.Domain, Subdomain: row.Subdomain}.key()
		byKey[key] = append(byKey[key], row)
	}

	removed := 0
	deleteIDs := make([]string, 0, len(rows))
	for _, identity := range identities {
		group := byKey[identity.key()]
		if len(group) < 2 {
			continue
		}
		keep := group[0]
		for _, row := range group[1:] {
			if preferSubdomainResultRow(row, keep) {
				keep = row
			}
		}
		sources := subdomainResultSources(group)
		if err := updateMergedSubdomainSources(db, keep, sources); err != nil {
			return 0, err
		}
		for _, row := range group {
			if row.ID != keep.ID {
				deleteIDs = append(deleteIDs, row.ID)
			}
		}
	}

	for start := 0; start < len(deleteIDs); start += duplicateDeleteBatchSize {
		end := start + duplicateDeleteBatchSize
		if end > len(deleteIDs) {
			end = len(deleteIDs)
		}
		if err := db.Where("id IN ?", deleteIDs[start:end]).Delete(&SubdomainScanResult{}).Error; err != nil {
			return 0, fmt.Errorf("删除重复子域名结果失败: %w", err)
		}
		removed += end - start
	}
	return removed, nil
}

func updateMergedSubdomainSources(db *gorm.DB, keep SubdomainScanResult, sources []string) error {
	if len(sources) == 0 {
		return nil
	}
	encoded, err := json.Marshal(sources)
	if err != nil {
		return fmt.Errorf("序列化来源列表失败: %w", err)
	}
	if string(encoded) == keep.Sources && sources[0] == keep.Source {
		return nil
	}
	if err := db.Model(&SubdomainScanResult{}).Where("id = ?", keep.ID).
		Updates(map[string]interface{}{"sources": string(encoded), "source": sources[0]}).Error; err != nil {
		return fmt.Errorf("合并重复子域名结果失败: %w", err)
	}
	return nil
}

func subdomainResultSources(group []SubdomainScanResult) []string {
	sources := make([]string, 0, len(group))
	seen := make(map[string]struct{}, len(group))
	for _, row := range group {
		for _, source := range storedSubdomainSources(row) {
			if _, ok := seen[source]; ok {
				continue
			}
			seen[source] = struct{}{}
			sources = append(sources, source)
		}
	}
	return sources
}

func preferSubdomainResultRow(candidate, current SubdomainScanResult) bool {
	candidateResolved := subdomainRowHasAddresses(candidate)
	currentResolved := subdomainRowHasAddresses(current)
	if candidateResolved != currentResolved {
		return candidateResolved
	}
	return candidate.CreatedAt.After(current.CreatedAt)
}

func subdomainRowHasAddresses(row SubdomainScanResult) bool {
	var ips []string
	if err := json.Unmarshal([]byte(row.IPs), &ips); err != nil {
		return false
	}
	for _, ip := range ips {
		if strings.TrimSpace(ip) != "" {
			return true
		}
	}
	return false
}

func storedSubdomainSources(row SubdomainScanResult) []string {
	seen := make(map[string]struct{})
	sources := make([]string, 0, 2)
	appendSource := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		sources = append(sources, value)
	}
	var decoded []string
	if strings.TrimSpace(row.Sources) != "" {
		_ = json.Unmarshal([]byte(row.Sources), &decoded)
	}
	for _, source := range decoded {
		appendSource(source)
	}
	appendSource(row.Source)
	return sources
}
