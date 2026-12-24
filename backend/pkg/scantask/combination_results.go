package scantask

import (
	"strings"

	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

// CombinationResultTaskIDs returns the task IDs that own the results of one
// combination task version. Current runs write module results on the parent
// task itself; older runs created a separate task row per module. The parent
// ID is always returned first so callers keep a stable result scope.
func CombinationResultTaskIDs(db *gorm.DB, task database.VulnScanTask, version int) ([]string, error) {
	ids := []string{task.ID}
	if task.ScanType != "combination" || strings.TrimSpace(task.ParentCombinationID) == "" {
		return ids, nil
	}

	var childIDs []string
	if err := db.Model(&database.VulnScanTask{}).
		Where("parent_combination_id = ? AND version = ? AND scan_type <> ?", task.ParentCombinationID, version, "combination").
		Pluck("id", &childIDs).Error; err != nil {
		return nil, err
	}

	seen := map[string]struct{}{task.ID: {}}
	for _, id := range childIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		ids = append(ids, id)
		seen[id] = struct{}{}
	}
	return ids, nil
}
