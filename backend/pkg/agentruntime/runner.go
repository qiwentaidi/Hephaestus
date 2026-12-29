package agentruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"hephaestus-backend/pkg/agentasset"
	assetstore "hephaestus-backend/pkg/asset"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/logger"
	"hephaestus-backend/pkg/nodepython"
	"hephaestus-backend/pkg/notification"
	"hephaestus-backend/pkg/portscan"
	"hephaestus-backend/pkg/scanexec"
	"hephaestus-backend/pkg/taskstate"
)

type TaskPayload struct {
	Generation int64

	ID          string
	Version     int
	ItemID      uint
	AgentID     string
	TaskName    string
	ScanType    string
	Targets     []string
	Config      map[string]interface{}
	LocalWorker bool // embedded worker: its asset files are local to the main service
}

type NodeUpsertOption struct {
	UpdateProtocol       int
	UpdateOS, UpdateArch string
	HostIdentity         string
	AIWorker             bool
	ScanWorker           *bool
	LocalWorker          bool
	AIConcurrency        int
	ScanConcurrency      int
	NetworkZones         []string

	DisplayName        string
	AgentVersion       string
	LastSeenIP         string
	LastSeenHost       string
	CPUUsagePercent    float64
	MemoryUsageBytes   uint64
	MemoryTotalBytes   uint64
	MemoryUsagePercent float64
	DiskUsageBytes     uint64
	DiskTotalBytes     uint64
	DiskUsagePercent   float64
}

type CommandPayload struct {
	ID          uint
	TaskID      string
	TaskVersion int
	Command     string
}

var errAgentTaskClaimLost = errors.New("agent task claim lost")

const defaultTaskItemMaxRetries = 2

// Keep each INSERT well below PostgreSQL's 65535 bind-parameter limit.
// A target item contains multiple columns, so the target count alone is not
// a safe statement-size limit.
const taskItemCreateBatchSize = 500

func normalizeLeaseTTL(leaseTTL time.Duration) time.Duration {
	if leaseTTL <= 0 {
		return 30 * time.Second
	}
	return leaseTTL
}

func UpsertAgentNode(agentID string, supportedTypes []string, opt NodeUpsertOption) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return fmt.Errorf("agentID 不能为空")
	}

	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	node, err := upsertAgentNodeInDB(db, agentID, supportedTypes, opt)
	if err != nil {
		return err
	}
	nodepython.Poll(db, node)
	return nil
}

// upsertAgentNodeInDB registers a heartbeat and keeps an existing node's
// persisted worker quotas: the node row is authoritative and config.yaml is
// only the fallback when a stored value is missing.
func upsertAgentNodeInDB(db *gorm.DB, agentID string, supportedTypes []string, opt NodeUpsertOption) (database.ScanAgentNode, error) {
	now := time.Now()
	if db.Dialector.Name() == "postgres" {
		if err := db.Raw("SELECT CURRENT_TIMESTAMP").Scan(&now).Error; err != nil {
			return database.ScanAgentNode{}, err
		}
	}
	displayName := strings.TrimSpace(opt.DisplayName)

	var existing database.ScanAgentNode
	existingFound := false
	switch err := db.Where("agent_id = ?", agentID).First(&existing).Error; {
	case err == nil:
		existingFound = true
		if opt.HostIdentity == "" {
			opt.HostIdentity = existing.HostIdentity
		}
		if strings.TrimSpace(existing.DisplayName) != "" {
			displayName = strings.TrimSpace(existing.DisplayName)
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
		if displayName == "" {
			displayName = agentID
		}
	default:
		return database.ScanAgentNode{}, fmt.Errorf("查询 Agent 节点失败: %w", err)
	}
	if displayName == "" {
		displayName = agentID
	}

	scanEnabled := opt.ScanWorker == nil || *opt.ScanWorker
	aiCapacity, scanCapacity := opt.AIConcurrency, opt.ScanConcurrency
	if aiCapacity <= 0 {
		aiCapacity = 1
	}
	if scanCapacity <= 0 {
		scanCapacity = 1
	}
	// The node row is the authority once it exists; config.yaml (carried in
	// opt) is only the fallback when the stored quota is missing. Heartbeats
	// must not reset a quota the user changed in the UI.
	if existingFound {
		if existing.AIConcurrency > 0 {
			aiCapacity = existing.AIConcurrency
		}
		if existing.ScanConcurrency > 0 {
			scanCapacity = existing.ScanConcurrency
		}
	}
	typesJSON, _ := json.Marshal(supportedTypes)
	zonesJSON, _ := json.Marshal(opt.NetworkZones)
	node := database.ScanAgentNode{
		UpdateProtocol: opt.UpdateProtocol, UpdateOS: opt.UpdateOS, UpdateArch: opt.UpdateArch,
		HostIdentity: opt.HostIdentity, Retired: existing.Retired,
		AIWorker: opt.AIWorker, ScanWorker: scanEnabled, LocalWorker: opt.LocalWorker,
		AIConcurrency: aiCapacity, ScanConcurrency: scanCapacity, SupportedTypes: string(typesJSON), NetworkZones: string(zonesJSON),
		AgentID:            agentID,
		DisplayName:        displayName,
		AgentVersion:       strings.TrimSpace(opt.AgentVersion),
		Enabled:            true,
		Status:             "online",
		LastHeartbeat:      now,
		LastSeenIP:         strings.TrimSpace(opt.LastSeenIP),
		LastSeenHost:       strings.TrimSpace(opt.LastSeenHost),
		CPUUsagePercent:    opt.CPUUsagePercent,
		MemoryUsageBytes:   opt.MemoryUsageBytes,
		MemoryTotalBytes:   opt.MemoryTotalBytes,
		MemoryUsagePercent: opt.MemoryUsagePercent,
		DiskUsageBytes:     opt.DiskUsageBytes,
		DiskTotalBytes:     opt.DiskTotalBytes,
		DiskUsagePercent:   opt.DiskUsagePercent,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := upsertNodeRecord(db, node); err != nil {
		return database.ScanAgentNode{}, err
	}
	return node, nil
}

func upsertNodeRecord(db *gorm.DB, node database.ScanAgentNode) error {
	updates := map[string]interface{}{
		"update_protocol": node.UpdateProtocol, "update_os": node.UpdateOS, "update_arch": node.UpdateArch,
		"host_identity": node.HostIdentity, "retired": node.Retired,
		"ai_worker": node.AIWorker, "scan_worker": node.ScanWorker, "local_worker": node.LocalWorker,
		"ai_concurrency": node.AIConcurrency, "scan_concurrency": node.ScanConcurrency,
		"supported_types": node.SupportedTypes, "network_zones": node.NetworkZones,
		"display_name":         node.DisplayName,
		"agent_version":        node.AgentVersion,
		"status":               "online",
		"last_heartbeat":       node.LastHeartbeat,
		"last_seen_ip":         node.LastSeenIP,
		"last_seen_host":       node.LastSeenHost,
		"cpu_usage_percent":    node.CPUUsagePercent,
		"memory_usage_bytes":   node.MemoryUsageBytes,
		"memory_total_bytes":   node.MemoryTotalBytes,
		"memory_usage_percent": node.MemoryUsagePercent,
		"disk_usage_bytes":     node.DiskUsageBytes,
		"disk_total_bytes":     node.DiskTotalBytes,
		"disk_usage_percent":   node.DiskUsagePercent,
		"updated_at":           node.UpdatedAt,
	}
	values := make(map[string]interface{}, len(updates)+3)
	for key, value := range updates {
		values[key] = value
	}
	values["agent_id"], values["enabled"], values["created_at"] = node.AgentID, node.Enabled, node.CreatedAt
	// A map preserves explicit false roles instead of GORM's default:true
	// substituting Scan Worker on the first registration of an AI-only node.
	return db.Model(&database.ScanAgentNode{}).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "agent_id"}}, DoUpdates: clause.Assignments(updates)}).Create(values).Error

}

func SetAgentNodeOffline(agentID string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil
	}
	db, err := database.GetDB()
	if err != nil {
		return err
	}
	return db.Model(&database.ScanAgentNode{}).
		Where("agent_id = ?", agentID).
		Updates(map[string]interface{}{
			"status":     "offline",
			"updated_at": time.Now(),
		}).Error
}

func HeartbeatAgent(agentID string, supportedTypes []string, leaseTTL time.Duration, opt NodeUpsertOption) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return fmt.Errorf("agentID 不能为空")
	}

	leaseTTL = normalizeLeaseTTL(leaseTTL)
	if err := UpsertAgentNode(agentID, supportedTypes, opt); err != nil {
		return err
	}

	db, err := database.GetDB()
	if err != nil {
		return err
	}
	if db.Dialector.Name() == "postgres" {
		return nil
	} // Each running item renews its own generation.
	leaseUntil := time.Now().Add(leaseTTL)
	if err := db.Model(&database.VulnScanTask{}).
		Where("status = ? AND worker_agent_id = ?", "running", agentID).
		Updates(map[string]interface{}{
			"lease_expires_at": &leaseUntil,
			"updated_at":       time.Now(),
		}).Error; err != nil {
		return err
	}
	return db.Model(&database.VulnScanTaskItem{}).
		Where("status = ? AND worker_agent_id = ?", "running", agentID).
		Updates(map[string]interface{}{
			"lease_expires_at": &leaseUntil,
			"updated_at":       time.Now(),
		}).Error
}

func EnsureAgentTaskItems(db *gorm.DB, task *database.VulnScanTask) error {
	if db == nil || task == nil {
		return fmt.Errorf("任务不能为空")
	}
	if !usesWorkerScanQueue(db, task.ScanMode) {
		return nil
	}

	var existing int64
	if err := db.Model(&database.VulnScanTaskItem{}).
		Where("task_id = ? AND version = ?", task.ID, task.Version).
		Count(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}

	targets, err := decodeTaskTargets(task.Targets)
	if err != nil {
		return err
	}
	items, err := buildTaskItems(task, targets)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("任务目标为空")
	}
	// Workers may call this for an existing task outside a creation transaction.
	// Never leave a partial target set that a later retry would treat as complete.
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.CreateInBatches(&items, taskItemCreateBatchSize).Error; err != nil {
			return err
		}
		return tx.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ?", task.ID, task.Version).
			Updates(map[string]interface{}{
				"total_count": len(targets),
				"updated_at":  time.Now(),
			}).Error
	})
}

// buildTaskItems splits the task targets into worker queue items. Most scan
// types keep one target per item, but a port scan has a large fixed cost per
// item: SYN discovery sends its probes at the configured rate and then waits
// the full timeout for late replies. Sending 320 probes from a single host at
// 3000/s takes about 0.1s, then the item sits in a 10s wait. Grouping multiple
// targets into one item keeps the sender busy for a useful fraction of the
// timeout and is what lets the configured rate actually be reached.
func buildTaskItems(task *database.VulnScanTask, targets []string) ([]database.VulnScanTaskItem, error) {
	now := time.Now()
	scanType := strings.ToLower(strings.TrimSpace(task.ScanType))
	shardTargets := 1
	if scanType == "portscan" {
		config := map[string]interface{}{}
		if strings.TrimSpace(task.Config) != "" {
			// A malformed config still lets the queue seed the legacy
			// one-target items; the executor will report the config error.
			if err := json.Unmarshal([]byte(task.Config), &config); err != nil {
				config = map[string]interface{}{}
			}
		}
		shardTargets = portscan.PortScanShardTargets(config, len(targets))
		if shardTargets <= 0 {
			shardTargets = 1
		}
	}

	items := make([]database.VulnScanTaskItem, 0, (len(targets)+shardTargets-1)/shardTargets)
	for start := 0; start < len(targets); start += shardTargets {
		end := start + shardTargets
		if end > len(targets) {
			end = len(targets)
		}
		chunk := targets[start:end]
		item := database.VulnScanTaskItem{
			TaskID:     task.ID,
			Version:    task.Version,
			ScanType:   scanType,
			Target:     chunk[0],
			Status:     "pending",
			MaxRetries: defaultTaskItemMaxRetries,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if scanType == "portscan" {
			encoded, err := json.Marshal(chunk)
			if err != nil {
				return nil, fmt.Errorf("编码端口扫描分片目标失败: %w", err)
			}
			item.Targets = string(encoded)
		}
		items = append(items, item)
	}
	return items, nil
}

func ResetAgentTaskItems(db *gorm.DB, task *database.VulnScanTask) error {
	if db == nil || task == nil {
		return fmt.Errorf("任务不能为空")
	}
	if !usesWorkerScanQueue(db, task.ScanMode) {
		return nil
	}
	if err := db.Where("task_id = ? AND version = ?", task.ID, task.Version).
		Delete(&database.VulnScanTaskItem{}).Error; err != nil {
		return err
	}
	return EnsureAgentTaskItems(db, task)
}

// EnsureAgentBatchTaskItem creates one work item that carries the task's whole
// target set. Combination modules use it so a module keeps its batch semantics
// on the worker queue: one fingerprint/nuclei pass over the module targets
// instead of one pipeline run per target. The claim payload already exposes the
// expanded target list, so distributed workers need no protocol change.
func EnsureAgentBatchTaskItem(db *gorm.DB, task *database.VulnScanTask) error {
	if db == nil || task == nil {
		return fmt.Errorf("任务不能为空")
	}
	if !usesWorkerScanQueue(db, task.ScanMode) {
		return nil
	}

	var existing int64
	if err := db.Model(&database.VulnScanTaskItem{}).
		Where("task_id = ? AND version = ?", task.ID, task.Version).
		Count(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}

	targets, err := decodeTaskTargets(task.Targets)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return fmt.Errorf("任务目标为空")
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return fmt.Errorf("编码任务目标失败: %w", err)
	}
	now := time.Now()
	item := database.VulnScanTaskItem{
		TaskID:     task.ID,
		Version:    task.Version,
		ScanType:   strings.ToLower(strings.TrimSpace(task.ScanType)),
		Target:     targets[0],
		Targets:    string(encoded),
		Status:     "pending",
		MaxRetries: defaultTaskItemMaxRetries,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	// total_count stays the number of scan targets, not the number of items, so
	// the task keeps reporting the workload size the user submitted.
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&item).Error; err != nil {
			return err
		}
		return tx.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ?", task.ID, task.Version).
			Updates(map[string]interface{}{
				"total_count": len(targets),
				"updated_at":  now,
			}).Error
	})
}

// ResetAgentBatchTaskItem replaces any queued work with a single batch item.
// The caller is responsible for providing the module target list in task.Targets.
func ResetAgentBatchTaskItem(db *gorm.DB, task *database.VulnScanTask) error {
	if db == nil || task == nil {
		return fmt.Errorf("任务不能为空")
	}
	if !usesWorkerScanQueue(db, task.ScanMode) {
		return nil
	}
	if err := db.Where("task_id = ? AND version = ?", task.ID, task.Version).
		Delete(&database.VulnScanTaskItem{}).Error; err != nil {
		return err
	}
	return EnsureAgentBatchTaskItem(db, task)
}

// decodeTaskTargets parses the JSON target list stored on a scan task and drops
// blank entries so an empty payload is treated as an error by the callers.
func decodeTaskTargets(raw string) ([]string, error) {
	var targets []string
	if err := json.Unmarshal([]byte(raw), &targets); err != nil {
		return nil, fmt.Errorf("解析任务目标失败: %w", err)
	}
	out := make([]string, 0, len(targets))
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		out = append(out, target)
	}
	return out, nil
}

func ensureNextPendingAgentTaskItems(db *gorm.DB, agentID string, supportedTypes []string) (bool, error) {
	var task database.VulnScanTask
	query := db.Model(&database.VulnScanTask{}).
		Where("scan_mode IN ? AND status = ?", workerScanModes(db, agentID), "pending").
		Where("(COALESCE(assigned_agent_id, '') = '' OR assigned_agent_id = ?)", agentID).
		Where("NOT EXISTS (?)",
			db.Model(&database.VulnScanTaskItem{}).
				Select("1").
				Where("vul_scan_task_item.task_id = vul_scan_task.id").
				Where("vul_scan_task_item.version = vul_scan_task.version"),
		)
	if len(supportedTypes) > 0 {
		query = query.Where("scan_type IN ?", supportedTypes)
	}
	if err := query.Order("created_at ASC").Order("version ASC").First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if err := EnsureAgentTaskItems(db, &task); err != nil {
		return false, err
	}
	return true, nil
}

func ClaimNextAgentTask(agentID string, supportedTypes []string, leaseTTL time.Duration) (*TaskPayload, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("agentID 不能为空")
	}

	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	var node database.ScanAgentNode
	if err := db.Where("agent_id = ?", agentID).First(&node).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("查询 Agent 节点失败: %w", err)
	}
	return claimNextAgentTaskWithDB(db, node, supportedTypes, leaseTTL)
}
func claimNextAgentTaskWithDB(db *gorm.DB, node database.ScanAgentNode, supportedTypes []string, leaseTTL time.Duration) (*TaskPayload, error) {
	agentID := node.AgentID
	if !node.ScanWorker {
		return nil, nil
	}
	if len(supportedTypes) == 0 {
		_ = json.Unmarshal([]byte(node.SupportedTypes), &supportedTypes)
	}
	if !node.Enabled || node.UpdatePending {
		return nil, nil
	}

	leaseTTL = normalizeLeaseTTL(leaseTTL)
	now := time.Now()
	leaseUntil := now.Add(leaseTTL)

	type claimedItem struct {
		ItemID     uint
		TaskID     string
		Version    int
		TaskName   string
		Generation int64
		ScanType   string
		Target     string
		Targets    string
		Config     string
	}
	var claimed claimedItem
	for {
		txErr := db.Transaction(func(tx *gorm.DB) error {
			if tx.Dialector.Name() == "postgres" {
				if err := tx.Raw("SELECT CURRENT_TIMESTAMP").Scan(&now).Error; err != nil {
					return err
				}
				leaseUntil = now.Add(leaseTTL)
			}
			var current database.ScanAgentNode
			if tx.Dialector.Name() == "postgres" {
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("agent_id=?", agentID).First(&current).Error; err != nil {
					return err
				}
			} else if err := tx.Where("agent_id=?", agentID).First(&current).Error; err != nil {
				return err
			}
			if !current.Enabled || current.UpdatePending || !current.ScanWorker || current.Status != "online" || current.LastHeartbeat.Before(now.Add(-30*time.Second)) {
				return errWorkerCapacityFull
			}
			var count int64
			var countErr error
			if tx.Dialector.Name() == "postgres" {
				countErr = tx.Model(&database.VulnScanTaskItem{}).
					Where("worker_agent_id=? AND status='running' AND lease_expires_at>CURRENT_TIMESTAMP", agentID).
					Count(&count).Error
			} else {
				countErr = tx.Model(&database.VulnScanTaskItem{}).
					Where("worker_agent_id=? AND status='running' AND lease_expires_at IS NOT NULL AND lease_expires_at > ?", agentID, now).
					Count(&count).Error
			}
			if countErr != nil {
				return countErr
			}
			if count >= int64(current.ScanConcurrency) {
				return errWorkerCapacityFull
			}
			query := tx.Table("vul_scan_task_item AS item").
				Select("item.id AS item_id, task.id AS task_id, task.version, task.task_name, item.scan_type, item.target, item.targets, task.config, item.worker_generation AS generation").
				Joins("JOIN vul_scan_task AS task ON task.id = item.task_id AND task.version = item.version").
				Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
				Where("task.scan_mode IN ?", workerScanModes(tx, agentID)).
				Where("task.pause_requested = ?", false).
				Where("task.status = ? OR NOT EXISTS (SELECT 1 FROM scan_schedule AS schedule WHERE schedule.task_id = task.id)", "running").
				Where("task.status IN ?", []string{"pending", "running"}).
				Where("(COALESCE(task.assigned_agent_id, '') = '' OR task.assigned_agent_id = ?)", agentID).
				Where(
					"(item.status = ? OR (item.status = ? AND item.lease_expires_at IS NOT NULL AND item.lease_expires_at < ?))",
					"pending", "running", now,
				)

			if len(supportedTypes) > 0 {
				query = query.Where("item.scan_type IN ?", supportedTypes)
			}
			if tx.Dialector.Name() == "postgres" {
				query = query.Where(`COALESCE(task.config::jsonb->>'networkZone','')='' OR jsonb_exists(COALESCE(?::jsonb,'[]'::jsonb), task.config::jsonb->>'networkZone')`, node.NetworkZones)
				if node.LocalWorker {
					// An explicit assignment to this node is a pin, not an auto
					// task: remote availability must not delay a task the user
					// deliberately placed on the local agent.
					query = query.Where(`task.scan_mode='local' OR task.assigned_agent_id = ? OR NOT EXISTS (
 SELECT 1 FROM scan_agent_node remote WHERE remote.local_worker=false AND remote.scan_worker=true AND remote.enabled=true AND remote.status='online' AND remote.last_heartbeat>CURRENT_TIMESTAMP-INTERVAL '30 seconds'
 AND (remote.supported_types IS NULL OR remote.supported_types IN ('[]','null') OR jsonb_exists(remote.supported_types::jsonb,item.scan_type))
 AND (COALESCE(task.config::jsonb->>'networkZone','')='' OR jsonb_exists(remote.network_zones::jsonb,task.config::jsonb->>'networkZone'))
 AND remote.scan_concurrency>(SELECT COUNT(*) FROM vul_scan_task_item occupied WHERE occupied.worker_agent_id=remote.agent_id AND occupied.status='running' AND occupied.lease_expires_at>CURRENT_TIMESTAMP))`, agentID)
				}
			}

			// A task's target items all share the node's worker slots. Ordering
			// solely by item age lets a large or slow task occupy every slot on
			// every node while newer tasks wait. Claim from the eligible task with
			// the fewest live running items instead: tasks share slots evenly,
			// a newly runnable task wins the first slot that frees up, and the
			// last task left still uses all idle capacity. Count only leases that
			// still occupy a slot, matching the capacity check above.
			fairShareOrder := clause.OrderBy{Expression: clause.Expr{
				SQL: `(SELECT COUNT(*) FROM vul_scan_task_item AS busy_item
 WHERE busy_item.task_id = item.task_id AND busy_item.version = item.version
 AND busy_item.status = ? AND busy_item.lease_expires_at IS NOT NULL
 AND busy_item.lease_expires_at > ?) ASC,
 CASE WHEN item.status = ? THEN 0 ELSE 1 END ASC,
 item.created_at ASC, item.id ASC`,
				Vars: []interface{}{"running", now, "pending"},
			}}
			if err := query.
				Order(fairShareOrder).
				Limit(1).
				Scan(&claimed).Error; err != nil {
				return err
			}
			if claimed.ItemID == 0 {
				return gorm.ErrRecordNotFound
			}

			updateFields := map[string]interface{}{
				"worker_generation": claimed.Generation + 1,
				"status":            "running",
				"worker_agent_id":   agentID,
				"lease_expires_at":  &leaseUntil,
				"error_msg":         "",
				"started_at":        &now,
				"updated_at":        now,
			}
			claimUpdate := tx.Model(&database.VulnScanTaskItem{}).
				Where("id = ?", claimed.ItemID).
				Where(
					"(status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at < ?))",
					"pending", "running", now,
				).
				Updates(updateFields)
			if claimUpdate.Error != nil {
				return claimUpdate.Error
			}
			if claimUpdate.RowsAffected == 0 {
				return errAgentTaskClaimLost
			}

			parentUpdates := map[string]interface{}{
				"status":           "running",
				"worker_agent_id":  agentID,
				"lease_expires_at": &leaseUntil,
				"error_msg":        "",
				"started_at":       &now,
				"updated_at":       now,
			}
			return tx.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ? AND status IN ?", claimed.TaskID, claimed.Version, []string{"pending", "running"}).
				Updates(parentUpdates).Error
		})

		if errors.Is(txErr, errWorkerCapacityFull) {
			return nil, nil
		}
		if txErr == nil {
			break
		}
		if errors.Is(txErr, errAgentTaskClaimLost) {
			continue
		}
		if errors.Is(txErr, gorm.ErrRecordNotFound) {
			seeded, seedErr := ensureNextPendingAgentTaskItems(db, agentID, supportedTypes)
			if seedErr != nil {
				return nil, fmt.Errorf("初始化 Agent 任务分片失败: %w", seedErr)
			}
			if seeded {
				continue
			}
			return nil, nil
		}
		return nil, fmt.Errorf("claim agent 任务失败: %w", txErr)
	}

	config := make(map[string]interface{})
	if strings.TrimSpace(claimed.Config) != "" {
		if err := json.Unmarshal([]byte(claimed.Config), &config); err != nil {
			_ = db.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ?", claimed.TaskID, claimed.Version).
				Updates(map[string]interface{}{
					"status":           "failed",
					"error_msg":        "解析任务配置失败: " + err.Error(),
					"lease_expires_at": nil,
					"updated_at":       time.Now(),
				}).Error
			return nil, fmt.Errorf("解析任务配置失败: %w", err)
		}
	}

	return &TaskPayload{
		Generation:  claimed.Generation + 1,
		ID:          claimed.TaskID,
		Version:     claimed.Version,
		ItemID:      claimed.ItemID,
		AgentID:     agentID,
		TaskName:    claimed.TaskName,
		ScanType:    claimed.ScanType,
		Targets:     claimTargets(claimed.Target, claimed.Targets),
		Config:      config,
		LocalWorker: node.LocalWorker,
	}, nil
}

// claimTargets expands a batch item back into its target list. Legacy rows only
// carry Target; a malformed batch payload degrades to that single target so a
// worker never silently scans nothing.
func claimTargets(target, encoded string) []string {
	target = strings.TrimSpace(target)
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return []string{target}
	}
	var batch []string
	if err := json.Unmarshal([]byte(encoded), &batch); err != nil {
		logger.Warning("[agent] 分片批量目标解析失败，按单目标执行: %v", err)
		return []string{target}
	}
	targets := make([]string, 0, len(batch))
	for _, item := range batch {
		if item = strings.TrimSpace(item); item != "" {
			targets = append(targets, item)
		}
	}
	if len(targets) == 0 {
		return []string{target}
	}
	return targets
}

func ClaimPendingAgentCommands(agentID string, limit int) ([]CommandPayload, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("agentID 不能为空")
	}
	if limit <= 0 {
		limit = 20
	}

	db, err := database.GetDB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接失败: %w", err)
	}

	var commands []database.ScanAgentCommand
	now := time.Now()
	txErr := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&database.ScanAgentCommand{}).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("agent_id = ? AND status = ?", agentID, "pending").
			Order("created_at ASC").
			Limit(limit).
			Find(&commands).Error; err != nil {
			return err
		}
		if len(commands) == 0 {
			return nil
		}

		ids := make([]uint, 0, len(commands))
		for _, cmd := range commands {
			ids = append(ids, cmd.ID)
		}
		claimUpdate := tx.Model(&database.ScanAgentCommand{}).
			Where("id IN ?", ids).
			Where("agent_id = ? AND status = ?", agentID, "pending").
			Updates(map[string]interface{}{
				"status":        "dispatched",
				"dispatched_at": &now,
				"updated_at":    now,
			})
		if claimUpdate.Error != nil {
			return claimUpdate.Error
		}
		if claimUpdate.RowsAffected == 0 {
			commands = nil
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}

	out := make([]CommandPayload, 0, len(commands))
	for _, cmd := range commands {
		out = append(out, CommandPayload{
			ID:          cmd.ID,
			TaskID:      cmd.TaskID,
			TaskVersion: cmd.TaskVersion,
			Command:     cmd.Command,
		})
	}
	return out, nil
}

func FinishAgentCommand(commandID uint, status, resultMsg string) error {
	if commandID == 0 {
		return fmt.Errorf("commandID 不能为空")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = "done"
	}
	if status != "done" && status != "failed" {
		status = "done"
	}
	now := time.Now()

	db, err := database.GetDB()
	if err != nil {
		return err
	}

	return db.Model(&database.ScanAgentCommand{}).
		Where("id = ?", commandID).
		Updates(map[string]interface{}{
			"status":     status,
			"result_msg": strings.TrimSpace(resultMsg),
			"acked_at":   &now,
			"updated_at": now,
		}).Error
}

func AggregateAgentTaskProgress(db *gorm.DB, taskID string, version int) error {
	if db == nil {
		return fmt.Errorf("数据库连接不能为空")
	}

	shouldSync := false
	err := db.Transaction(func(db *gorm.DB) error {
		var current database.VulnScanTask
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND version = ?", taskID, version).First(&current).Error; err != nil {
			return err
		}
		if current.Status == "cancelled" || current.Status == "deleting" {
			return nil
		}

		type statusCount struct {
			Status      string
			Count       int64
			NoHosts     int64
			TargetCount int64
		}
		var counts []statusCount
		query := db.Model(&database.VulnScanTaskItem{}).Where("task_id = ? AND version = ?", taskID, version)
		combination := current.ParentCombinationID != ""
		scanType := current.ScanType
		if combination {
			scanType = current.StepModule
			query = query.Where("scan_type = ?", current.StepModule)
		}
		// Port scan items carry a shard of targets. Weight their progress by the
		// number of targets instead of the number of items so a batch item is
		// not reported as one target and total_count stays the submitted target
		// count. Combination modules keep their item-based module progress.
		weightedTargets := false
		weightExpr := ""
		if scanType == "portscan" && !combination {
			weightExpr, weightedTargets = portScanItemTargetCountExpr(db)
		}
		columns := "status, COUNT(*) AS count"
		if scanType == "portscan" {
			if weightedTargets {
				columns += ", COALESCE(SUM(" + weightExpr + "), 0) AS target_count"
				columns += ", COALESCE(SUM(CASE WHEN port_scan_no_hosts THEN " + weightExpr + " ELSE 0 END), 0) AS no_hosts"
			} else {
				columns += ", COUNT(CASE WHEN port_scan_no_hosts THEN 1 END) AS no_hosts"
			}
		}
		if err := query.Select(columns).
			Group("status").
			Scan(&counts).Error; err != nil {
			return err
		}

		var total, completed, failed, cancelled, noHosts int64
		for _, item := range counts {
			count := item.Count
			if weightedTargets && item.TargetCount > 0 {
				count = item.TargetCount
			}
			total += count
			switch item.Status {
			case "completed":
				completed += count
				noHosts += item.NoHosts
			case "failed":
				failed += count
			case "cancelled":
				cancelled += count
			}
		}
		if total == 0 {
			return nil
		}

		if current.Status == "cancelling" || current.PauseRequested {
			var running int64
			if err := db.Model(&database.VulnScanTaskItem{}).Where("task_id=? AND version=? AND status='running'", taskID, version).Count(&running).Error; err != nil {
				return err
			}
			status := "cancelling"
			if current.PauseRequested {
				status = "pausing"
			}
			if running == 0 {
				status = "cancelled"
				if current.PauseRequested {
					status = "paused"
				}
			}
			return db.Model(&database.VulnScanTask{}).Where("id=? AND version=?", taskID, version).Updates(map[string]any{"status": status, "updated_at": time.Now()}).Error
		}

		terminal := completed + failed + cancelled
		progress := int((terminal * 100) / total)
		if progress > 100 {
			progress = 100
		}
		now := time.Now()
		var finalCheckpoint *taskstate.Checkpoint
		if terminal >= total && scanType == "portscan" {
			checkpoint := taskstate.ScanCheckpoint(current, "portscan", combination)
			if finishWorkerPortScanStages(&checkpoint, noHosts == total, now) {
				finalCheckpoint = &checkpoint
			}
		}
		if combination {
			// A batch module has a single item, so "every item failed" means the
			// module itself failed. Reporting it as completed would silently
			// finish the combination step without any scan results.
			allFailed := terminal >= total && failed > 0 && completed == 0
			stage := current.StepModule + ":agent"
			if terminal >= total {
				stage = current.StepModule + ":completed"
			}
			if allFailed {
				stage = current.StepModule + ":failed"
			}
			meta := map[string]interface{}{
				"totalCount": total, "currentCount": terminal, "errorCount": failed,
			}
			if finalCheckpoint != nil {
				meta["stageEvents"] = finalCheckpoint.Meta["stageEvents"]
			}
			if err := taskstate.SaveCombinationCheckpoint(db, taskID, version, current.StepModule, stage, progress, meta); err != nil {
				return err
			}
			if !allFailed {
				return nil
			}
			return db.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ?", taskID, version).
				Updates(map[string]interface{}{
					"status":       "failed",
					"error_msg":    fmt.Sprintf("模块 %s 全部 %d 个分片执行失败", current.StepModule, failed),
					"completed_at": &now,
					"updated_at":   now,
				}).Error
		}

		updates := map[string]interface{}{
			"status":           "running",
			"progress":         progress,
			"total_count":      total,
			"error_count":      failed,
			"heartbeat_at":     now,
			"lease_expires_at": nil,
			"updated_at":       now,
		}
		if terminal >= total {
			shouldSync = current.Status != "completed"
			updates["status"] = "completed"
			updates["progress"] = 100
			updates["completed_at"] = &now
			updates["heartbeat_at"] = nil
			updates["worker_agent_id"] = ""
			if finalCheckpoint != nil {
				updates["checkpoint_json"] = taskstate.MarshalCheckpoint(taskstate.StatusCompleted, 100, finalCheckpoint.Meta)
			}
		}

		return db.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ? AND status <> ?", taskID, version, "cancelled").
			Updates(updates).Error
	})
	if err != nil {
		return err
	}
	if shouldSync {
		if _, syncErr := assetstore.SyncCompletedTask(context.Background(), db, taskID, version); syncErr != nil {
			logger.Warning("[agent] 统一资产目录同步失败: task=%s version=%d err=%v", taskID, version, syncErr)
		}
	}
	return nil
}

// portScanItemTargetCountExpr returns the per-item target weight for the
// supported worker queue databases. Empty Targets is a legacy single-target
// item. Both supported dialects have JSON array length functions, so progress
// aggregation stays a grouped count instead of loading every item row.
func portScanItemTargetCountExpr(db *gorm.DB) (string, bool) {
	switch db.Dialector.Name() {
	case "postgres":
		return "CASE WHEN BTRIM(COALESCE(targets, '')) = '' THEN 1 ELSE GREATEST(COALESCE(jsonb_array_length(targets::jsonb), 1), 1) END", true
	case "sqlite":
		return "CASE WHEN TRIM(COALESCE(targets, '')) = '' THEN 1 ELSE MAX(COALESCE(json_array_length(targets), 1), 1) END", true
	default:
		return "", false
	}
}

func ExecuteAgentTask(payload *TaskPayload) error {
	return ExecuteAgentTaskWithContext(context.Background(), payload)
}

func ExecuteAgentTaskWithContext(ctx context.Context, payload *TaskPayload) error {
	if payload == nil {
		return fmt.Errorf("payload 不能为空")
	}

	db, err := database.GetDB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	return executeAgentTaskWithDB(ctx, db, payload)
}

func executeAgentTaskWithDB(ctx context.Context, db *gorm.DB, payload *TaskPayload) error {
	handler, ok := scanexec.GetHandler(payload.ScanType)
	if !ok || handler == nil {
		return fmt.Errorf("scanType 不支持: %s", payload.ScanType)
	}

	if payload.ItemID > 0 {
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					pollCtx, stopPoll := context.WithTimeout(runCtx, 2*time.Second)
					pollDB := db.WithContext(pollCtx)
					var parent database.VulnScanTask
					err := pollDB.Select("status", "pause_requested").Where("id=? AND version=?", payload.ID, payload.Version).First(&parent).Error
					if err != nil || parent.PauseRequested || (parent.Status != "running" && parent.Status != "pending") {
						stopPoll()
						cancel()
						return
					}
					if pollDB.Dialector.Name() == "postgres" {
						result := pollDB.Model(&database.VulnScanTaskItem{}).Where("id=? AND worker_agent_id=? AND worker_generation=? AND status='running' AND lease_expires_at>CURRENT_TIMESTAMP", payload.ItemID, payload.AgentID, payload.Generation).Updates(map[string]any{"lease_expires_at": gorm.Expr("CURRENT_TIMESTAMP + INTERVAL '30 seconds'"), "updated_at": gorm.Expr("CURRENT_TIMESTAMP")})
						stopPoll()
						if result.Error != nil || result.RowsAffected != 1 {
							cancel()
							return
						}
					} else {
						// SQLite leases are renewed by the embedded worker
						// heartbeat (HeartbeatAgent) every few seconds. Keep
						// this loop read-only so pause/cancel detection does
						// not add per-second write contention to SQLite.
						stopPoll()
					}
				}
			}
		}()
		defer func() { cancel(); <-done }()
		ctx = runCtx
	}

	if payload.ItemID > 0 {
		itemConfig, execErr := materializeScanEvidence(ctx, db, payload)
		if itemConfig == nil {
			itemConfig = map[string]interface{}{}
		}
		itemConfig["agentItemMode"] = true
		itemConfig["agentItemID"] = payload.ItemID
		// Worker-side scanners do not own the task checkpoint. Install a stage
		// reporter so their progress survives into the task timeline without
		// overwriting agent-managed progress.
		stageParent := database.VulnScanTask{}
		_ = db.Select("parent_combination_id", "step_module").Where("id = ? AND version = ?", payload.ID, payload.Version).First(&stageParent).Error
		stageCombination := stageParent.ParentCombinationID != ""
		stageModule := payload.ScanType
		if stageCombination && stageParent.StepModule != "" {
			stageModule = stageParent.StepModule
		}
		if payload.ScanType != "portscan" {
			ctx = taskstate.WithStageReporter(ctx, func(ctx context.Context, stage, label string) error {
				return taskstate.AppendStageEvents(db, payload.ID, payload.Version, stageModule, stageCombination, []taskstate.StageEvent{{
					Time: time.Now(), Stage: stage, Label: label,
				}})
			})
		}
		portScanNoHosts := false
		if payload.ScanType == "portscan" {
			ctx = portscan.WithStageReporter(ctx, func(ctx context.Context, stage, label string) error {
				if stage == portscan.StageNoHosts {
					portScanNoHosts = true
					return nil
				}
				return saveWorkerPortScanStage(ctx, db, payload, stage, label)
			})
		}
		if execErr == nil {
			execErr = handler(ctx, payload.ID, payload.Targets, itemConfig)
		}
		now := time.Now()
		if execErr != nil {
			if errors.Is(execErr, context.Canceled) || ctx.Err() == context.Canceled {
				result := liveItemLeaseQuery(db, payload.ItemID, payload.AgentID, payload.Generation).
					Updates(map[string]interface{}{
						"status":           cancelledItemStatus(db, payload.ID, payload.Version),
						"error_msg":        "任务已取消",
						"lease_expires_at": nil,
						"completed_at":     &now,
						"updated_at":       now,
					})
				if result.Error == nil && result.RowsAffected > 0 {
					_ = AggregateAgentTaskProgress(db, payload.ID, payload.Version)
				}
				return execErr
			}

			updates := map[string]interface{}{
				"error_msg":        execErr.Error(),
				"lease_expires_at": nil,
				"updated_at":       now,
			}
			var item database.VulnScanTaskItem
			if err := db.Select("retry_count", "max_retries").Where("id = ?", payload.ItemID).First(&item).Error; err == nil && item.RetryCount < item.MaxRetries {
				updates["status"] = "pending"
				updates["worker_agent_id"] = ""
				updates["retry_count"] = item.RetryCount + 1
			} else {
				updates["status"] = "failed"
				updates["completed_at"] = &now
			}
			result := liveItemLeaseQuery(db, payload.ItemID, payload.AgentID, payload.Generation).
				Updates(updates)
			if result.Error == nil && result.RowsAffected > 0 {
				_ = AggregateAgentTaskProgress(db, payload.ID, payload.Version)
			}
			return execErr
		}

		var current database.VulnScanTask
		if err := db.Select("status").Where("id = ? AND version = ?", payload.ID, payload.Version).First(&current).Error; err == nil && current.Status == "cancelled" {
			result := liveItemLeaseQuery(db, payload.ItemID, payload.AgentID, payload.Generation).
				Updates(map[string]interface{}{
					"status":           "cancelled",
					"lease_expires_at": nil,
					"completed_at":     &now,
					"updated_at":       now,
				})
			if result.Error == nil && result.RowsAffected > 0 {
				_ = AggregateAgentTaskProgress(db, payload.ID, payload.Version)
			}
			return context.Canceled
		}

		updates := map[string]interface{}{
			"status":           "completed",
			"error_msg":        "",
			"lease_expires_at": nil,
			"completed_at":     &now,
			"updated_at":       now,
		}
		if payload.ScanType == "portscan" {
			updates["port_scan_no_hosts"] = portScanNoHosts
		}
		result := liveItemLeaseQuery(db, payload.ItemID, payload.AgentID, payload.Generation).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		// An embedded worker shares the main service's filesystem: the HTTP
		// handler serves its screenshot/favicon files directly from the local
		// asset directory, so copying their bytes into scan_asset_file is
		// redundant. A remote worker still syncs only the fingerprints produced
		// by this item (never the whole task's fingerprint set).
		if !payload.LocalWorker {
			if err := agentasset.SyncTaskAssetFilesForItem(ctx, db, payload.ID, payload.Version, payload.ItemID); err != nil {
				logger.Warning("[agent] 任务产物同步失败: id=%s version=%d item=%d err=%v", payload.ID, payload.Version, payload.ItemID, err)
			}
		}
		_ = AggregateAgentTaskProgress(db, payload.ID, payload.Version)
		return nil
	}

	if payload.Config == nil {
		payload.Config = map[string]interface{}{}
	}
	execErr := handler(ctx, payload.ID, payload.Targets, payload.Config)
	if execErr != nil {
		now := time.Now()
		if errors.Is(execErr, context.Canceled) || ctx.Err() == context.Canceled {
			_ = db.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ?", payload.ID, payload.Version).
				Updates(map[string]interface{}{
					"status":           "cancelled",
					"error_msg":        "任务已取消",
					"lease_expires_at": nil,
					"updated_at":       now,
				}).Error
			return execErr
		}
		_ = db.Model(&database.VulnScanTask{}).
			Where("id = ? AND version = ?", payload.ID, payload.Version).
			Updates(map[string]interface{}{
				"status":           "failed",
				"error_msg":        execErr.Error(),
				"lease_expires_at": nil,
				"updated_at":       now,
			}).Error
		go notification.NotifyScanComplete(payload.ID, payload.TaskName, 0, "failed")
		return execErr
	}

	var current database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", payload.ID, payload.Version).First(&current).Error; err == nil {
		if current.Status == "cancelled" {
			_ = db.Model(&database.VulnScanTask{}).
				Where("id = ? AND version = ?", payload.ID, payload.Version).
				Updates(map[string]interface{}{
					"lease_expires_at": nil,
					"updated_at":       time.Now(),
				}).Error
			return context.Canceled
		}
	}

	if !payload.LocalWorker {
		if err := agentasset.SyncTaskAssetFilesWithContext(ctx, db, payload.ID, payload.Version); err != nil {
			logger.Warning("[agent] 任务产物同步失败: id=%s version=%d err=%v", payload.ID, payload.Version, err)
		}
	}
	if current.ParentCombinationID != "" {
		return taskstate.SaveCombinationCheckpoint(db, payload.ID, payload.Version, payload.ScanType, payload.ScanType+":completed", 100, nil)
	}

	now := time.Now()
	_ = db.Model(&database.VulnScanTask{}).
		Where("id = ? AND version = ?", payload.ID, payload.Version).
		Updates(map[string]interface{}{
			"status":           "completed",
			"progress":         100,
			"completed_at":     &now,
			"lease_expires_at": nil,
			"updated_at":       now,
		}).Error
	if _, syncErr := assetstore.SyncCompletedTask(ctx, db, payload.ID, payload.Version); syncErr != nil {
		logger.Warning("[agent] 统一资产目录同步失败: task=%s version=%d err=%v", payload.ID, payload.Version, syncErr)
	}

	go func() {
		var vulnCount int64
		db.Model(&database.VulnerabilityInfo{}).
			Where("task_id = ? AND version = ?", payload.ID, payload.Version).
			Count(&vulnCount)
		notification.NotifyScanComplete(payload.ID, payload.TaskName, int(vulnCount), "completed")
	}()

	return nil
}

func RequeueRunningAgentTasks(reason string) (int64, error) {
	db, err := database.GetDB()
	if err != nil {
		return 0, fmt.Errorf("获取数据库连接失败: %w", err)
	}

	if db.Dialector.Name() == "postgres" {
		return 0, nil
	} // Expired items are claimed with a new generation, never bulk-reset.

	updateFields := map[string]interface{}{
		"status":           "pending",
		"worker_agent_id":  "",
		"lease_expires_at": nil,
		"updated_at":       time.Now(),
		"started_at":       nil,
		"completed_at":     nil,
	}
	if strings.TrimSpace(reason) != "" {
		updateFields["error_msg"] = reason
	}

	var rowsAffected int64
	txErr := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&database.VulnScanTaskItem{}).
			Where("status = ?", "running").
			Updates(map[string]interface{}{
				"status":           "pending",
				"worker_agent_id":  "",
				"lease_expires_at": nil,
				"updated_at":       time.Now(),
			})
		if result.Error != nil {
			return result.Error
		}
		rowsAffected += result.RowsAffected

		result = tx.Model(&database.VulnScanTask{}).
			Where("scan_mode = ? AND status = ?", "agent", "running").
			Updates(updateFields)
		if result.Error != nil {
			return result.Error
		}
		rowsAffected += result.RowsAffected
		return nil
	})
	if txErr != nil {
		return 0, txErr
	}
	return rowsAffected, nil
}

// AcknowledgeInterruptedLocalScanStops finalizes scan items that were already
// asked to stop when the embedded worker process was interrupted. For
// PostgreSQL, acquiring the host-scoped NodeSession proves the previous local
// worker has exited; desktop SQLite is a single-process embedded worker and
// acknowledges these items before starting its scan claim loops. Running items
// from ordinary scans are deliberately left alone and remain eligible for
// lease-based recovery.
func AcknowledgeInterruptedLocalScanStops(agentID string) (int64, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return 0, fmt.Errorf("agentID 不能为空")
	}
	db, err := database.GetDB()
	if err != nil {
		return 0, fmt.Errorf("获取数据库连接失败: %w", err)
	}
	if !usesWorkerScanQueue(db, "local") {
		return 0, nil
	}

	var itemIDs []uint
	if err := db.Table("vul_scan_task_item AS item").
		Joins("JOIN vul_scan_task AS task ON task.id = item.task_id AND task.version = item.version").
		Where("item.worker_agent_id = ? AND item.status = ? AND task.pause_requested = ? AND task.status IN ?", agentID, "running", true, []string{"running", "recovering", "pausing"}).
		Pluck("item.id", &itemIDs).Error; err != nil {
		return 0, err
	}
	if len(itemIDs) == 0 {
		return 0, nil
	}
	now := time.Now()
	result := db.Model(&database.VulnScanTaskItem{}).
		Where("id IN ? AND worker_agent_id = ? AND status = ?", itemIDs, agentID, "running").
		Updates(map[string]interface{}{
			"status":           "paused",
			"lease_expires_at": nil,
			"completed_at":     &now,
			"updated_at":       now,
		})
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

var errWorkerCapacityFull = errors.New("worker capacity full")

func liveItemLeaseQuery(db *gorm.DB, itemID uint, agentID string, generation int64) *gorm.DB {
	query := db.Model(&database.VulnScanTaskItem{}).
		Where("id = ? AND worker_agent_id = ? AND worker_generation = ?", itemID, agentID, generation)
	if db.Dialector.Name() == "postgres" {
		return query.Where("lease_expires_at>CURRENT_TIMESTAMP")
	}
	return query.Where("lease_expires_at IS NOT NULL AND lease_expires_at > ?", time.Now())
}

func usesWorkerScanQueue(db *gorm.DB, mode string) bool {
	if mode == "agent" {
		return true
	}
	if mode != "auto" && mode != "local" {
		return false
	}
	if db.Dialector.Name() == "postgres" || db.Dialector.Name() == "sqlite" {
		// Every supported SQLite runtime starts the embedded local Agent scan
		// worker too, so it uses the same durable item queue as PostgreSQL.
		return true
	}
	return false
}
func workerScanModes(db *gorm.DB, nodeID string) []string {
	modes := []string{"agent"}
	if db.Dialector.Name() == "postgres" {
		modes = append(modes, "auto")
	}
	var local bool
	if db.Model(&database.ScanAgentNode{}).Select("local_worker").Where("agent_id=?", nodeID).Scan(&local).Error == nil && local {
		modes = append(modes, "local")
	}
	return modes
}

func cancelledItemStatus(db *gorm.DB, id string, version int) string {
	var pause bool
	_ = db.Model(&database.VulnScanTask{}).Select("pause_requested").Where("id=? AND version=?", id, version).Scan(&pause).Error
	if pause {
		return "paused"
	}
	return "cancelled"
}
