package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	artexdb "hephaestus-backend/lib/pentest/taskengine/db"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	aipkg "hephaestus-backend/pkg/ai"
	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/toolruntime"

	"github.com/gin-gonic/gin"
)

var artexProjectionMu sync.Mutex
var artexGraphHashes sync.Map

// defaultOrchestrationWorkers 是智能编排未指定 Worker 并发时的默认值；硬上限 8
// 见下方 min(workers, 8)。可被任务级 hephaestus_task_options.workers 覆盖。
const defaultOrchestrationWorkers = 4

func nativeTaskID(runID string) string {
	return strings.TrimPrefix(runID, pentest.OrchestrationRunPrefix)
}
func nativeConversation(runID, role string) string { return runID + ":" + role }
func nativeNodeID(runID string, id int64) string   { return fmt.Sprintf("%s:node:%d", runID, id) }

// firstOrEmpty keeps optional target lists usable: a run may start with no
// operator-declared assets, and conversation Target cannot index an empty slice.
func firstOrEmpty(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// resolveOrchestrationObjective keeps the run meaningful when the operator
// declares no targets: the objective then is the only statement of what may be
// tested, so it must be explicit. A declared target list keeps the legacy
// default objective for compatibility.
func resolveOrchestrationObjective(scenario string, targets []string, raw string) (string, error) {
	if objective := strings.TrimSpace(raw); objective != "" {
		return objective, nil
	}
	if scenario == "codeaudit" {
		return "对提交的源码进行代码审计：梳理接口与鉴权、追踪数据流、确认缺陷并给出文件:行号证据", nil
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("objective is required when no target is given")
	}
	return "对选中资产进行信息收集和渗透测试，梳理攻击面并验证风险", nil
}

// orchestrationTaskDescription feeds the goal decomposer, which lifts the run's
// test scope out of it via add_task_scope. Never emit an empty
// "目标资产：/授权范围：" pair: when the operator declared nothing, the objective
// alone carries the boundary and the scope stays with the engine.
func orchestrationTaskDescription(targets, scope []string) string {
	sections := make([]string, 0, 2)
	targetBlock := strings.Join(targets, "\n")
	if targetBlock != "" {
		sections = append(sections, "目标资产："+targetBlock)
	}
	// Scope defaults to targets, which would otherwise be duplicated verbatim.
	if scopeBlock := strings.Join(scope, "\n"); scopeBlock != "" && scopeBlock != targetBlock {
		sections = append(sections, "授权范围："+scopeBlock)
	}
	return strings.Join(sections, "\n")
}

// orchestrationConversationTitle names the auto-created Controller and Planner
// conversations after the run objective the operator asked for. Their roles are
// shown by the sidebar group, so the title does not repeat them as a prefix. The
// target list is only one input to that objective, so the first target must not
// become the session name.
func orchestrationConversationTitle(objective, fallback string) string {
	return firstNonEmptyPentest(compactPentestProgressText(objective, 80), fallback)
}

// parseOrchestrationSourceTaskIDs validates the operator's inherited-task picks:
// decimal native task ids, unique, bounded by db.MaxTaskSourceCount. Existence is
// checked by the caller (it needs the plan-run store and the live runtime).
func parseOrchestrationSourceTaskIDs(raw []string) ([]int64, error) {
	if len(raw) > artexdb.MaxTaskSourceCount {
		return nil, fmt.Errorf("关联任务最多选择 %d 个", artexdb.MaxTaskSourceCount)
	}
	seen := make(map[int64]bool, len(raw))
	ids := make([]int64, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		id, err := strconv.ParseInt(item, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("关联任务 id 无效: %s", item)
		}
		if seen[id] {
			return nil, fmt.Errorf("关联任务 id 重复: %d", id)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// projectNativePlanTask adds the native scenario and linked task IDs to the
// application projection without another database lookup per row.
func projectNativePlanTask(ctx context.Context, run *pentest.PlanRun) []string {
	if !pentest.IsOrchestrationRun(run.ID) {
		return []string{}
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		return []string{}
	}
	id := nativeTaskID(run.ID)
	run.Scenario = rt.Engine.HostTaskScenario(id)
	return rt.Engine.HostTaskSourceIDs(id)
}

func resolvePlanSourceTasks(ctx context.Context, store *pentest.SQLStore, rt *taskengine.Runtime, raw []string) ([]int64, error) {
	ids, err := parseOrchestrationSourceTaskIDs(raw)
	if err != nil {
		return nil, err
	}
	for _, source := range ids {
		id := strconv.FormatInt(source, 10)
		if _, err := store.GetPlanRun(ctx, pentest.OrchestrationRunPrefix+id); err != nil {
			return nil, fmt.Errorf("关联任务 #%d 不存在或不是智能编排任务", source)
		}
		if rt.Engine.HostTaskScenario(id) == "" {
			return nil, fmt.Errorf("关联任务 #%d 的运行实例不存在", source)
		}
	}
	return ids, nil
}

func artexProfile(providerID, model string) (artexdb.LLMProfile, error) {
	cfg, err := config.GetAIConfig()
	if err != nil {
		return artexdb.LLMProfile{}, err
	}
	cfg = config.NormalizeAIConfig(cfg)
	id := resolvePentestPrimaryProviderID(cfg, providerID)
	cfg = resolvePentestAIProvider(cfg, id, model)
	if !cfg.Enabled || strings.TrimSpace(cfg.Key) == "" {
		return artexdb.LLMProfile{}, fmt.Errorf("AI provider is not configured")
	}
	format := "openai"
	if cfg.Protocol == config.AIProtocolAnthropic {
		format = "anthropic"
	}
	p := artexdb.LLMProfile{Name: "Hephaestus " + id + " " + cfg.Model, Format: format, Model: cfg.Model, APIKey: cfg.Key, BaseURL: cfg.API, Streaming: true, PoolExclude: true}
	p.HostProviderID = id
	for _, v := range cfg.Providers {
		if v.ID == id {
			p.Streaming = v.SupportsStreaming
			p.MaxTokens = v.MaxOutputTokens
			p.ContextWindowK = v.MaxTotalTokens / 1000
			p.RatePerMinute = float64(v.WorkbenchRequestsPerMinute)
			break
		}
	}
	// The task engine already supports one dynamic, per-session header. Wire
	// OpenCode's routing header into it so worker and operator turns keep a
	// stable session identity instead of the provider-wide fallback value.
	p.SessionHeaderKey = openCodeSessionHeaderKey(cfg.API, cfg.Headers)
	return p, nil
}

func openCodeSessionHeaderKey(api string, headers []config.AIProviderHeader) string {
	if config.IsOpenCodeAPI(api) || hasProviderHeader(headers, "x-opencode-session") {
		return "x-opencode-session"
	}
	return ""
}

func hasProviderHeader(headers []config.AIProviderHeader, name string) bool {
	for _, header := range headers {
		if strings.EqualFold(strings.TrimSpace(header.Name), name) {
			return true
		}
	}
	return false
}

// artexFallbackProfiles reuses the AI Workbench backup channels as the
// orchestration task-wide backup chain, in the configured order. It is opt-in
// through the same setting, and a broken entry must not block creating the
// primary task: unusable channels are skipped.
func artexFallbackProfiles() ([]artexdb.LLMProfile, bool, error) {
	cfg, err := config.GetAIConfig()
	if err != nil {
		return nil, false, err
	}
	cfg = config.NormalizeAIConfig(cfg)
	if !cfg.Routing.WorkbenchFallbackEnabled {
		return nil, false, nil
	}
	providerIDs := cfg.Routing.WorkbenchFallbacks
	if len(providerIDs) == 0 {
		if legacy := strings.TrimSpace(cfg.Routing.WorkbenchFallback); legacy != "" {
			providerIDs = []string{legacy}
		}
	}
	if len(providerIDs) == 0 {
		return nil, false, nil
	}
	profiles := make([]artexdb.LLMProfile, 0, len(providerIDs))
	for _, providerID := range providerIDs {
		providerID = strings.TrimSpace(providerID)
		if providerID == "" {
			continue
		}
		profile, err := artexProfile(providerID, "")
		if err != nil {
			// A selected channel that is disabled or missing its key cannot be
			// used. Skipping is intentional, but it silently shortens the task's
			// backup chain, so say which one and why.
			log.Printf("[orchestration] 备用渠道 %s 当前不可用，已跳过: %v", providerID, err)
			continue
		}
		profile.Name += " fallback"
		profiles = append(profiles, profile)
	}
	if len(profiles) == 0 {
		return nil, false, nil
	}
	return profiles, true, nil
}

func createARTEXPlan(c *gin.Context) {
	var req createPlanRunRequest
	upload, cleanupUpload, err := bindAuditMaterial(c, &req)
	defer cleanupUpload()
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	targets := normalizePentestNonEmptyStrings(req.Targets)
	scenario := strings.ToLower(strings.TrimSpace(req.Scenario))
	if scenario == "" {
		scenario = "pentest"
	}
	if scenario == taskengine.APKAuditScenario {
		createAPKPlan(c, req, upload)
		return
	}
	if scenario != "pentest" && scenario != "codeaudit" {
		nativeError(c, 400, fmt.Errorf("unknown scenario: %s", scenario))
		return
	}
	if scenario == "pentest" && !toolruntime.LocalExecutionAllowed() {
		executor, err := toolruntime.ExecutorFromEnv()
		if err != nil || executor == nil {
			nativeError(c, 400, fmt.Errorf("%s", toolruntime.IsolationRequired))
			return
		}
	}
	sourcePath := strings.TrimSpace(req.SourcePath)
	archive := upload != nil || strings.TrimSpace(req.MaterialURL) != ""
	if archive && (scenario != "codeaudit" || sourcePath != "") {
		nativeError(c, 400, fmt.Errorf("代码审计材料只能选择一种来源"))
		return
	}
	if scenario == "codeaudit" && !archive {
		// Either a local absolute directory or a public repository URL.
		if sourcePath == "" || (!strings.HasPrefix(sourcePath, "/") && !strings.HasPrefix(sourcePath, "https://")) {
			nativeError(c, 400, fmt.Errorf("sourcePath must be an absolute directory path or an https repository URL"))
			return
		}
		// Check a local tree before anything is persisted: project creation runs
		// before task admission, and a rejected path must not leave a project
		// behind.
		if strings.HasPrefix(sourcePath, "/") {
			if info, statErr := os.Stat(sourcePath); statErr != nil || !info.IsDir() {
				nativeError(c, 400, fmt.Errorf("源码目录不可读: %s", sourcePath))
				return
			}
		}
		// No live targets: the code-audit surface has no network tools at all.
		targets = []string{sourcePath}
	}
	// A pentest run may start without an operator-declared target list. The goal
	// decomposer lifts the test scope out of the objective (add_task_scope), so an
	// objective that names a finding or a system is enough to start.
	planner, err := artexProfile(req.PlannerProviderID, req.PlannerModel)
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	worker, err := artexProfile(req.WorkerProviderID, req.WorkerModel)
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	if req.MaxTotalWorkers > 0 {
		nativeError(c, 400, fmt.Errorf("智能编排不使用旧 Worker 总数预算，请设为 0"))
		return
	}
	rt, err := taskengine.Get(c.Request.Context())
	if err != nil {
		nativeError(c, 503, err)
		return
	}
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		nativeError(c, 500, err)
		return
	}
	ctx := c.Request.Context()
	// Read-only inherited context: validate the operator's source picks before a
	// project or task is created, so a rejected pick never leaves partial state.
	sourceIDs, err := resolvePlanSourceTasks(ctx, store, rt, req.SourceTaskIDs)
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	var stagedSource, sourceLabel string
	if archive {
		material, receiveErr := receiveAuditMaterial(c, upload, req.MaterialURL)
		if receiveErr != nil {
			nativeError(c, 400, receiveErr)
			return
		}
		defer material.Close()
		var cleanup func()
		stagedSource, cleanup, err = rt.Engine.StageSourceArchive(ctx, material)
		defer cleanup()
		if err != nil {
			nativeError(c, 400, err)
			return
		}
		sourceLabel = material.Name
		targets = nil
	} else {
		sourceLabel = sourcePath
	}
	scope := normalizePentestNonEmptyStrings(req.Scope)
	if len(scope) == 0 {
		scope = targets
	}
	objective, err := resolveOrchestrationObjective(scenario, targets, req.Objective)
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	defaultName := "AI 编排"
	if len(targets) > 0 {
		defaultName += " · " + targets[0]
	}
	if scenario == "codeaudit" {
		defaultName = "代码审计 · " + sourceLabel
	}
	name := firstNonEmptyPentest(req.ProjectName, defaultName)
	var project pentest.Project
	if req.ProjectID != "" {
		project, err = store.GetProject(ctx, req.ProjectID)
	} else {
		project, err = store.UpsertProject(ctx, pentest.Project{Name: name, Description: objective, ScopeJSON: marshalPlanScope(scope), Status: "active"})
	}
	if err != nil {
		nativeError(c, 400, err)
		return
	}
	workers := req.MaxWorkers
	if workers <= 0 {
		workers = defaultOrchestrationWorkers
	}
	workers = min(workers, 8)
	var fallbackProfiles []artexdb.LLMProfile
	if fallbacks, ok, fallbackErr := artexFallbackProfiles(); fallbackErr != nil {
		log.Printf("[orchestration] 备用模型配置不可用，本次任务不启用主备切换: %v", fallbackErr)
	} else if ok {
		fallbackProfiles = fallbacks
	}
	description := orchestrationTaskDescription(targets, scope)
	if archive {
		description = "源码材料已在当前任务的 source 目录就绪。"
	} else if scenario == "codeaudit" {
		description = "源码材料：" + sourceLabel
	}
	t, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: project.Name, Description: description, Goal: objective, Planner: planner, Worker: worker, Fallbacks: fallbackProfiles, Workers: workers, SourceTaskIDs: sourceIDs, Scenario: scenario, SourceDir: sourcePath, StagedSource: stagedSource})
	if err != nil {
		nativeError(c, 500, err)
		return
	}
	// A code audit is authorized for the repository/source tree it was given — not
	// for the code-hosting domain that URL happens to live on. Register the whole
	// material as the boundary before planning starts, so nothing downstream
	// (scope panel, coverage, linked tasks) can widen it to a host.
	if scenario == "codeaudit" {
		if scopeErr := addMaterialScope(rt, t.ID, "repo", sourceLabel, "代码审计材料"); scopeErr != nil {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = rt.Engine.DeleteHostTask(cleanupCtx, t.ID)
			nativeError(c, 500, scopeErr)
			return
		}
	}
	run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + t.ID, ProjectID: project.ID, Objective: objective, ScopeJSON: marshalPlanScope(scope), Status: "planning", PlannerProviderID: req.PlannerProviderID, PlannerModel: planner.Model, WorkerProviderID: req.WorkerProviderID, WorkerModel: worker.Model, MaxWorkers: workers}
	run, projectionPending, err := publishPreparedPlan(ctx, store, rt, project, t, run, targets, objective)
	if err != nil {
		nativeError(c, 500, err)
		return
	}
	snapshot, snapshotErr := planRunSnapshot(ctx, store, run)
	if snapshotErr != nil {
		snapshot = map[string]any{"run": run, "project": planProjectDTO(project), "items": []any{}, "projectionPending": true}
	} else if projectionPending {
		snapshot["projectionPending"] = true
	}
	c.JSON(200, gin.H{"success": true, "data": snapshot})
}

// publishPreparedPlan turns a prepared host task into the run projection the UI
// reads: role conversations, the plan run row, task admission and the first
// ARTEX projection. Every scenario (including the APK manifest review) shares
// this path so admission, inheritance and rollback behave identically.
func publishPreparedPlan(ctx context.Context, store *pentest.SQLStore, rt *taskengine.Runtime, project pentest.Project, t *taskengine.Task, run pentest.PlanRun, targets []string, objective string) (pentest.PlanRun, bool, error) {
	mapped := false
	ownedConversations := make(map[string]bool, 2)
	defer func() {
		if mapped {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := rt.Engine.DeleteHostTask(cleanupCtx, t.ID); e != nil {
			log.Printf("[orchestration] rollback prepared task %s: %v", t.ID, e)
		}
		for id, owned := range ownedConversations {
			if !owned {
				continue
			}
			if e := store.DeleteConversation(cleanupCtx, id); e != nil {
				log.Printf("[orchestration] rollback conversation: %v", e)
			}
		}
	}()
	run.PlannerConversationID = nativeConversation(run.ID, "planner")
	run.ControllerConversationID = nativeConversation(run.ID, "controller")
	for _, role := range []string{"planner", "controller"} {
		id := nativeConversation(run.ID, role)
		// A re-created native task can reuse a numeric id and therefore this run id.
		// Never append a new run's history onto an existing conversation: the
		// planner transcript would then mix two round sequences (and round numbers
		// would appear to go backwards). Rollback must not delete that history.
		if existing, e := store.GetConversation(ctx, id); e == nil {
			return run, false, fmt.Errorf("编排会话 %s 已存在（项目 %s），请重试以分配新的任务编号", id, existing.ProjectID)
		} else if !errors.Is(e, sql.ErrNoRows) {
			return run, false, e
		}
		_, err := store.UpsertConversation(ctx, pentest.Conversation{ID: id, ProjectID: project.ID, Title: orchestrationConversationTitle(objective, project.Name), Target: firstOrEmpty(targets), ScopeJSON: run.ScopeJSON, Mode: pentest.SoloPentestMode, Status: "completed"})
		if err != nil {
			return run, false, err
		}
		ownedConversations[id] = true
		if err = store.SetAgentRole(ctx, id, role, "", run.ID); err != nil {
			return run, false, err
		}
	}
	run, err := store.CreatePlanRun(ctx, run)
	if err != nil {
		return run, false, err
	}
	mapped = true
	if err = rt.Engine.StartHostTask(t.ID); err != nil {
		return run, false, err
	}
	// Once admitted, a projection read failure must not look like task creation failed.
	projectionErr := syncARTEXRun(ctx, store, rt, run)
	if projectionErr != nil {
		log.Printf("[orchestration] initial projection %s: %v", run.ID, projectionErr)
	}
	if persisted, e := store.GetPlanRun(ctx, run.ID); e == nil {
		run = persisted
	}
	return run, projectionErr != nil, nil
}
func nativeError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"success": false, "error": err.Error()})
}

func nativeIntentState(state string) string {
	switch state {
	case "open":
		return "pending"
	case "running":
		return "in_progress"
	case "done":
		return "completed"
	case "deleted":
		return "stopped"
	}
	return state
}
func nativeRunState(state string) string {
	switch state {
	case "done":
		return "completed"
	case "paused":
		return "paused"
	case "cancelling":
		return "pausing"
	case "created", "running":
		return "planning"
	case "queued":
		return "waiting"
	case "timeout":
		return "blocked"
	}
	return state
}

// A finding name is distinct from its narrative summary. Never use the generic
// node-text fallback (which deliberately prefers summary for other node kinds).
func artexFindingTitle(payload map[string]any) string {
	summary, _ := payload["summary"].(string)
	summary = strings.TrimSpace(summary)
	for _, key := range []string{"name", "vulnclass"} {
		value, _ := payload[key].(string)
		value = strings.TrimSpace(value)
		if value != "" && value != summary {
			return value
		}
	}
	return "未命名漏洞"
}

func orchestrationRunTarget(run pentest.PlanRun) string {
	scope := parseScopeJSON(run.ScopeJSON)
	if len(scope) > 0 {
		return scope[0]
	}
	return ""
}

func syncARTEXRun(ctx context.Context, store *pentest.SQLStore, rt *taskengine.Runtime, run pentest.PlanRun) error {
	artexProjectionMu.Lock()
	defer artexProjectionMu.Unlock()
	t, dto, err := rt.Engine.HostTask(nativeTaskID(run.ID))
	if err != nil {
		return err
	}
	// Bound this pass before reading the graph. A concurrently-created intent
	// must not have its newer activity routed through a graph snapshot that has
	// not yet materialized that intent's Worker conversation.
	var activityCeiling int64
	if err = rt.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM activity WHERE exploration_id=$1`, t.ExpID).Scan(&activityCeiling); err != nil {
		return err
	}
	nodes, err := t.Store.Nodes(100000)
	if err != nil {
		return err
	}
	edges, err := t.Store.Edges(100000)
	if err != nil {
		return err
	}
	if len(nodes) >= 100000 || len(edges) >= 100000 {
		return fmt.Errorf("智能编排图谱投影达到上限，原始数据已保留")
	}
	// Reports live in the native findings table, outside the graph payload. Include
	// them in the projection hash so asynchronous report updates reach the UI.
	findingRows, err := rt.DB.QueryContext(ctx, rt.DB.Choose(`SELECT f.node_id,COALESCE(f.name,''),COALESCE(f.report,''),f.vulnclass,f.summary,f.evidence,
        COALESCE((SELECT string_agg(target, E'\n' ORDER BY first_seen) FROM (
            SELECT target, MIN(position) AS first_seen FROM (
                SELECT ids.position, COALESCE(NULLIF(a.url,''),
                    CASE WHEN a.port IS NOT NULL THEN
                        CASE WHEN COALESCE(NULLIF(a.domain,''),a.ip) LIKE '%:%'
                            THEN '[' || COALESCE(NULLIF(a.domain,''),a.ip) || ']'
                            ELSE COALESCE(NULLIF(a.domain,''),a.ip) END || ':' || a.port::text END,
                    NULLIF(a.domain,''),NULLIF(a.ip,''),NULLIF(a.bundle_id,''),NULLIF(a.app_name,'')) AS target
                FROM jsonb_array_elements_text(f.asset_ids) WITH ORDINALITY AS ids(id,position)
                JOIN assets a ON a.id=ids.id::bigint
            ) resolved WHERE target IS NOT NULL GROUP BY target
        ) targets),'')
        FROM findings f WHERE f.task_id=$1 AND f.node_id IS NOT NULL`, `SELECT f.node_id,COALESCE(f.name,''),COALESCE(f.report,''),f.vulnclass,f.summary,f.evidence,
        COALESCE((SELECT group_concat(target, char(10) ORDER BY first_seen) FROM (
            SELECT target, MIN(position) AS first_seen FROM (
                SELECT ids.key AS position, COALESCE(NULLIF(a.url,''),
                    CASE WHEN a.port IS NOT NULL THEN
                        CASE WHEN COALESCE(NULLIF(a.domain,''),a.ip) LIKE '%:%'
                            THEN '[' || COALESCE(NULLIF(a.domain,''),a.ip) || ']'
                            ELSE COALESCE(NULLIF(a.domain,''),a.ip) END || ':' || a.port::text END,
                    NULLIF(a.domain,''),NULLIF(a.ip,''),NULLIF(a.bundle_id,''),NULLIF(a.app_name,'')) AS target
                FROM json_each(f.asset_ids) AS ids
                JOIN assets a ON a.id=ids.value
            ) resolved WHERE target IS NOT NULL GROUP BY target
        ) targets),'')
        FROM findings f WHERE f.task_id=$1 AND f.node_id IS NOT NULL`), t.ID)
	if err != nil {
		return err
	}
	type reportFields struct{ name, report, class, summary, evidence, target string }
	reports := map[int64]reportFields{}
	for findingRows.Next() {
		var nodeID int64
		var fields reportFields
		if err = findingRows.Scan(&nodeID, &fields.name, &fields.report, &fields.class, &fields.summary, &fields.evidence, &fields.target); err != nil {
			findingRows.Close()
			return err
		}
		reports[nodeID] = fields
	}
	err = findingRows.Err()
	findingRows.Close()
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if fields, ok := reports[n.ID]; ok {
			var payload map[string]any
			if err = json.Unmarshal(n.Payload, &payload); err != nil {
				return err
			}
			if payload == nil {
				payload = map[string]any{}
			}
			payload["name"], payload["report"], payload["vulnclass"] = fields.name, fields.report, fields.class
			// Read the canonical standalone values, not the graph's {by,poc} envelope.
			payload["summary"], payload["evidence"] = fields.summary, fields.evidence
			if fields.target != "" {
				payload["target"] = fields.target
			}
			n.Payload, _ = json.Marshal(payload)
		}
	}
	owners := map[int64]string{}
	for _, n := range nodes {
		if n.Kind == "intent" {
			owners[n.ID] = nativeConversation(run.ID, fmt.Sprintf("intent:%d", n.ID))
		}
	}
	for _, e := range edges {
		if e.Rel == "yields" && owners[e.From] != "" {
			owners[e.To] = owners[e.From]
		}
	}
	hashBody, _ := json.Marshal([]any{nodes, edges, dto.Status, dto.Paused})
	hash := sha256.Sum256(hashBody)
	if old, ok := artexGraphHashes.Load(run.ID); !ok || old != hash {
		out := make([]pentest.ARTEXNode, 0, len(nodes))
		refs := map[int64]string{}
		// Plan-item execution metadata (start/finish/result) comes from the native
		// activity stream; it is read once per projection pass.
		executions, err := t.Store.IntentExecutions()
		if err != nil {
			return err
		}
		for _, n := range nodes {
			id := nativeNodeID(run.ID, n.ID)
			owner := owners[n.ID]
			if owner == "" {
				owner = run.PlannerConversationID
			}
			refs[n.ID] = n.Kind + ":" + id
			execution := executions[n.ID]
			var payload map[string]any
			_ = json.Unmarshal(n.Payload, &payload)
			title := taskengine.HostNodeText(n)
			if n.Kind == "finding" {
				title = artexFindingTitle(payload)
			}
			if n.Kind == "intent" {
				conv, e := store.GetConversation(ctx, owner)
				if e != nil {
					conv = pentest.Conversation{ID: owner, ProjectID: run.ProjectID, Title: title, Target: orchestrationRunTarget(run), ScopeJSON: run.ScopeJSON, Mode: pentest.SoloPentestMode}
				}
				conv.Status, _, _ = artexWorkerProjection(n.State, dto.Status, dto.Paused)
				if target := orchestrationRunTarget(run); target != "" {
					conv.Target = target
				}
				conv.ScopeJSON = run.ScopeJSON
				if n.State == "stopped" && payload["disposition"] != nil {
					conv.Status = "cancelled"
				}
				if _, err = store.UpsertConversation(ctx, conv); err != nil {
					return err
				}
				if err = store.SetAgentRole(ctx, owner, pentest.AgentRoleWorker, run.PlannerConversationID, run.ID); err != nil {
					return err
				}
			}
			projectedState, reason := nativeIntentState(n.State), n.BlockedReason
			if n.Kind == "intent" {
				_, projectedState, reason = artexWorkerProjection(n.State, dto.Status, dto.Paused)
				if reason == "" || payload["disposition"] != nil {
					reason = n.BlockedReason
				}
				reason = intentTerminalReasonForPlan(n.State, reason, execution)
				if payload == nil {
					payload = map[string]any{}
				}
				payload["native_state"] = n.State
				if reason != "" {
					payload["status_reason"] = reason
				}
			}
			projected := pentest.ARTEXNode{ID: id, Kind: n.Kind, Title: title, State: projectedState, Body: prettyNativePayload(payload), OwnerConversation: owner, Reason: reason, Priority: n.Priority, CreatedAt: n.CreatedAt, Payload: payload}
			if n.Kind == "intent" {
				projected.StartedAt, projected.CompletedAt, projected.ResultSummary = execution.StartedAt, execution.CompletedAt, execution.Result
			}
			out = append(out, projected)
		}
		relations := make([]pentest.ExplorationRelation, 0, len(edges))
		for _, e := range edges {
			if refs[e.From] != "" && refs[e.To] != "" {
				relations = append(relations, pentest.ExplorationRelation{Source: refs[e.From], Target: refs[e.To], Relation: e.Rel, ConversationID: run.PlannerConversationID})
			}
		}
		if err = store.SyncARTEXGraph(ctx, run, out, relations); err != nil {
			return err
		}
		artexGraphHashes.Store(run.ID, hash)
	}
	var cursor int64
	if err = rt.DB.QueryRowContext(ctx, `SELECT activity_cursor FROM hephaestus_task_options WHERE task_id=$1`, t.ID).Scan(&cursor); err != nil {
		return err
	}
	for {
		records, next, e := rt.Engine.HostActivities(t.ID, cursor)
		if e != nil {
			return e
		}
		for _, a := range records {
			if a.ID > activityCeiling {
				next = activityCeiling
				break
			}
			conv := run.PlannerConversationID
			if a.Worker == "mainagent" {
				conv = nativeConversation(run.ID, "controller")
			} else if a.NodeID != nil && owners[*a.NodeID] != "" {
				conv = owners[*a.NodeID]
			}
			if err = projectARTEXActivity(ctx, store, run, conv, a); err != nil {
				return err
			}
		}
		if next > cursor {
			if _, err = rt.DB.ExecContext(ctx, `UPDATE hephaestus_task_options SET activity_cursor=$1 WHERE task_id=$2`, next, t.ID); err != nil {
				return err
			}
			cursor = next
		}
		if cursor >= activityCeiling || len(records) < 500 {
			break
		}
	}
	status := nativeRunState(dto.Status)
	// A switch that ended in a successful run is not an error. Only keep the
	// reason while the run is paused/running, so a completed task does not show a
	// stale "primary failed" banner.
	failoverReason := dto.LLMFailoverReason
	if status == "completed" || status == "cancelled" {
		failoverReason = ""
	}
	if status != run.Status || ((status == "paused" || status == "pausing") && run.CompletedAt != nil) {
		summary := draftSummary(run.Summary, 0, 0)
		if status == "completed" || status == "failed" || status == "cancelled" || dto.Status == "timeout" {
			var drafts, confirmed int
			if err = rt.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM finding_drafts WHERE task_id=$1),(SELECT COUNT(*) FROM findings WHERE task_id=$2)`, t.ID, t.ID).Scan(&drafts, &confirmed); err != nil {
				return err
			}
			summary = draftSummary(summary, confirmed, drafts)
		}
		if err = store.SyncARTEXRunStatus(ctx, run.ID, status, summary, failoverReason); err != nil {
			return err
		}
	}
	for _, role := range []string{"planner", "controller"} {
		conv, e := store.GetConversation(ctx, nativeConversation(run.ID, role))
		if e != nil {
			return e
		}
		next := "completed"
		if role == "controller" {
			if rt.Engine.HostChatBusy(t.ID) {
				next = "running"
			}
		} else {
			switch status {
			case "planning", "waiting":
				next = "running"
			case "pausing":
				next = "cancelling"
			case "paused":
				next = "paused"
			case "failed", "blocked":
				next = status
			}
		}
		if conv.Status != next {
			conv.Status = next
			if _, err = store.UpsertConversation(ctx, conv); err != nil {
				return err
			}
		}
	}
	return nil
}

// Parent lifecycle controls presentation only; native intent records are preserved.
func artexWorkerProjection(state, parent string, paused bool) (conversation, intent, reason string) {
	conversation, intent = artexConversationState(state), nativeIntentState(state)
	active := state == "open" || state == "running" || state == "paused"
	terminal := parent == "done" || parent == "failed" || parent == "timeout"
	if terminal && active {
		if state == "open" {
			return "not_executed", "stopped", "未执行 · 任务已结束"
		}
		// A terminal task can briefly retain running children while cancellation drains.
		if state == "running" {
			return "cancelling", "in_progress", "任务已结束，等待 Worker 退出确认"
		}
		return "task_stopped", "stopped", "已停止 · 任务已结束"
	}
	if terminal && state == "stopped" {
		if parent == "done" {
			return "goal_stopped", "stopped", "已停止 · 目标已达成"
		}
		return "task_stopped", "stopped", "已停止 · 任务已结束"
	}
	if parent == "cancelling" && active {
		return "cancelling", intent, "等待 Worker 退出确认"
	}
	if paused && active {
		return "paused", "paused", "任务已暂停"
	}
	return conversation, intent, ""
}

// intentTerminalReasonForPlan returns the operator-facing explanation of an
// intent that ended blocked/exhausted. New runs persist an exact reason in the
// native graph; rows written before that only kept the internal quota code or
// nothing at all, so the Plan projection fills a concrete fallback for them.
func intentTerminalReasonForPlan(state, reason string, execution artexdb.IntentExecution) string {
	if reason == artexdb.IntentBlockedLLMQuota {
		return "模型链路配额或重试已用尽，Worker 未能继续执行"
	}
	if reason != "" {
		return reason
	}
	switch state {
	case "blocked":
		if execution.ResultFailed {
			return "Worker 执行失败结束，错误详情见结果摘要与 Worker 会话"
		}
		return "Worker 执行失败结束，未记录具体错误；可在 Worker 会话中查看执行过程"
	case "exhausted":
		return "达到运行预算上限（步数或时长），已收尾并写回事实"
	}
	return ""
}

func artexConversationState(state string) string {
	switch state {
	case "open":
		return "queued"
	case "running":
		return "running"
	case "done":
		return "completed"
	case "paused":
		return "paused"
	case "stopped", "deleted":
		return "cancelled"
	case "exhausted":
		return "blocked"
	}
	return state
}
func prettyNativePayload(p map[string]any) string {
	b, _ := json.MarshalIndent(p, "", "  ")
	return string(b)
}

func projectARTEXActivity(ctx context.Context, store *pentest.SQLStore, run pentest.PlanRun, conv string, a artexdb.Activity) error {
	if a.Kind == "usage" {
		return nil
	}
	id := fmt.Sprintf("%s:activity:%d", run.ID, a.ID)
	detail := strings.TrimSpace(a.Detail)
	content := firstNonEmptyPentest(detail, a.Summary)
	role := "progress"
	p := pentestProgressPayload{RunID: run.ID, BlockID: id, Sequence: int(a.ID), Status: "completed", Detail: detail, Label: a.Summary, ToolName: a.Tool, ToolCallID: a.ToolUseID, UpdatedAt: a.CreatedAt.Format(time.RFC3339Nano)}
	switch a.Kind {
	case "user":
		role = "user"
	case "text", "result":
		role = "assistant"
	case "thinking":
		p.Type = "reasoning"
		p.Label = "推理过程"
	case "tool_use":
		p.Type = "tool_start"
		p.Status = "running"
		p.Label = "正在调用工具：" + a.Tool
	case "tool_result", "tool_execution_update":
		p.Type = "tool_done"
		p.Label = "工具调用完成：" + a.Tool
		if a.IsError {
			p.Status = "failed"
		}
	default:
		p.Type = "assistant_commentary"
		// A planner round boundary carries no body of its own; the UI renders it
		// as a divider instead of an empty commentary card.
		p.Round = a.Kind == "round"
	}
	if a.ToolUseID != "" && (a.Kind == "tool_use" || a.Kind == "tool_result" || a.Kind == "tool_execution_update") {
		execID := conv + ":tool:" + a.ToolUseID
		exec, e := store.GetToolExecution(ctx, execID)
		if e != nil {
			exec = pentest.ToolExecution{ID: execID, ConversationID: conv, ToolCallID: a.ToolUseID, ToolName: a.Tool, StartTime: a.CreatedAt}
		}
		if a.Kind == "tool_use" {
			exec.ArgumentsJSON = content
			exec.Status = "running"
		} else {
			exec.Status = p.Status
			exec.EndTime = &a.CreatedAt
			exec.ResultJSON = content
			if a.IsError {
				exec.Error = content
			}
		}
		if o, ok := toolruntime.ParseOutcome(content); ok && a.Kind != "tool_use" && o.ToolName == a.Tool && o.ToolUseID == a.ToolUseID {
			exec.Status, p.Status = o.Status, o.Status
			exec.EndTime = o.CompletedAt
			exec.Error = o.Error
			if o.CompletedAt != nil {
				exec.Duration = o.CompletedAt.Sub(exec.StartTime)
			}
		}
		if a.NodeID != nil {
			exec.IntentID = nativeNodeID(run.ID, *a.NodeID)
		}
		if _, err := store.SaveARTEXToolExecution(ctx, run.ID, exec); err != nil {
			return err
		}
		p.ExecutionID = execID
	}
	if p.Type == "tool_done" {
		p.Label = pentestProgressLabelFromToolStatus(a.Tool, p.Status)
	}
	if role == "progress" {
		b, _ := json.Marshal(p)
		content = string(b)
	}
	if strings.TrimSpace(content) != "" {
		if _, err := store.AddMessage(ctx, pentest.Message{ID: id, ConversationID: conv, Role: role, Content: content, CreatedAt: a.CreatedAt}); err != nil {
			return err
		}
	}
	if a.Kind == "result" && (a.InputTokens != nil || a.OutputTokens != nil) {
		val := func(p *int) int64 {
			if p == nil {
				return 0
			}
			return int64(*p)
		}
		usage := pentest.TokenUsage{InputTokens: val(a.InputTokens), OutputTokens: val(a.OutputTokens), CacheReadTokens: val(a.CacheReadTokens)}
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
		messages, err := store.ListMessages(ctx, conv, -1)
		if err != nil {
			return err
		}
		_, turns := buildPentestChatForStatus(messages, "")
		if err := store.RecordTurnTokenUsageDetail(ctx, id, conv, artexMessageTurnIDs(turns)[id], usage); err != nil {
			return err
		}
	}
	return nil
}

// Use the same turn boundaries as the snapshot, including Workers whose first
// message is an assistant message. Never infer a turn from a lifetime total.
func artexMessageTurnIDs(turns []gin.H) map[string]string {
	ids := make(map[string]string)
	for _, turn := range turns {
		id, _ := turn["id"].(string)
		if view, ok := turn["userMessageView"].(gin.H); ok {
			messageID, _ := view["id"].(string)
			ids[messageID] = id
		}
		if views, ok := turn["assistantMessageViews"].([]gin.H); ok {
			for _, view := range views {
				messageID, _ := view["id"].(string)
				ids[messageID] = id
			}
		}
	}
	return ids
}

func syncARTEXConversation(ctx context.Context, store *pentest.SQLStore, conversationID string) error {
	role, err := store.GetAgentRole(ctx, conversationID)
	if err != nil {
		return err
	}
	if !pentest.IsOrchestrationRun(role.PlanRunID) {
		return nil
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		return err
	}
	run, err := store.GetPlanRun(ctx, role.PlanRunID)
	if err != nil {
		return err
	}
	return syncARTEXRun(ctx, store, rt, run)
}

func handleARTEXMessage(c *gin.Context, req pentestMessageRequest, stream bool) bool {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		return false
	}
	role, err := store.GetAgentRole(c.Request.Context(), c.Param("id"))
	if err != nil || !pentest.IsOrchestrationRun(role.PlanRunID) {
		return false
	}
	if role.Role != pentest.AgentRoleController {
		nativeError(c, 409, fmt.Errorf("Planner/Worker 会话只读，请使用主控"))
		return true
	}
	if req.EditMessageID != "" {
		nativeError(c, 409, fmt.Errorf("主控历史不可改写，请发送补充消息"))
		return true
	}
	rt, err := taskengine.Get(c.Request.Context())
	if err != nil {
		nativeError(c, 503, err)
		return true
	}
	if req.AgentProviderID != "" || req.AgentModel != "" {
		profile, e := artexProfile(req.AgentProviderID, req.AgentModel)
		if e != nil {
			nativeError(c, 400, e)
			return true
		}
		if e = rt.Engine.ConfigureHostChatProfile(nativeTaskID(role.PlanRunID), req.AgentProviderID, profile); e != nil {
			nativeError(c, 409, e)
			return true
		}
	}
	content, err := nativeMessageContent(c.Request.Context(), rt, role.PlanRunID, c.Param("id"), req.Content, req.Metadata)
	if err != nil {
		nativeError(c, 400, err)
		return true
	}
	if strings.TrimSpace(content) == "" {
		nativeError(c, 400, fmt.Errorf("content is required"))
		return true
	}
	if err = rt.Engine.HostChat(nativeTaskID(role.PlanRunID), content); err != nil {
		nativeError(c, 409, err)
		return true
	}
	if stream {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			snap, e := buildPentestLiveSessionSnapshot(c.Request.Context(), store, c.Param("id"), "", "")
			if e != nil {
				writeSSE(c, "error", gin.H{"error": e.Error()})
				return true
			}
			writeSSE(c, "session_snapshot", gin.H{"session": snap})
			if !rt.Engine.HostChatBusy(nativeTaskID(role.PlanRunID)) {
				writeSSE(c, "done", gin.H{"session": snap})
				return true
			}
			select {
			case <-c.Request.Context().Done():
				return true
			case <-tick.C:
			}
		}
	}
	snap, err := buildPentestLiveSessionSnapshot(c.Request.Context(), store, c.Param("id"), "", "")
	if err != nil {
		nativeError(c, 500, err)
	} else {
		c.JSON(200, gin.H{"success": true, "data": snap})
	}
	return true
}

func cancelARTEXPlan(c *gin.Context, store *pentest.SQLStore, run pentest.PlanRun) {
	rt, err := taskengine.Get(c.Request.Context())
	if err != nil {
		nativeError(c, 503, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	pauseErr := rt.Engine.PauseHostTask(ctx, nativeTaskID(run.ID))
	if pauseErr != nil && !errors.Is(pauseErr, context.DeadlineExceeded) && !errors.Is(pauseErr, context.Canceled) {
		nativeError(c, 500, pauseErr)
		return
	}
	if err = syncARTEXRun(c.Request.Context(), store, rt, run); err != nil {
		nativeError(c, 500, err)
		return
	}
	run, _ = store.GetPlanRun(c.Request.Context(), run.ID)
	snap, err := planRunSnapshot(c.Request.Context(), store, run)
	if err != nil {
		nativeError(c, 500, err)
		return
	}
	if pauseErr != nil {
		snap["stopPending"] = true
	}
	c.JSON(200, gin.H{"success": true, "data": snap})
}

// Kept separate from the legacy worker queue: only native task state drives it.
func reconcileARTEX(ctx context.Context, store *pentest.SQLStore) {
	rt, err := taskengine.Get(ctx)
	if err != nil {
		return
	}
	rows, err := rt.DB.QueryContext(ctx, `SELECT task_id FROM hephaestus_task_options`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, strconv.FormatInt(id, 10))
		}
	}
	rows.Close()
	for _, id := range ids {
		run, e := store.GetPlanRun(ctx, pentest.OrchestrationRunPrefix+id)
		if e == nil {
			if err := syncARTEXRun(ctx, store, rt, run); err != nil {
				log.Printf("[orchestration] projection task %s: %v", id, err)
			}
		}
	}
}

func handleARTEXCancel(c *gin.Context, store *pentest.SQLStore) bool {
	role, err := store.GetAgentRole(c.Request.Context(), c.Param("id"))
	if err != nil || role.PlanRunID == "" {
		return false
	}
	if !pentest.IsOrchestrationRun(role.PlanRunID) {
		nativeError(c, 409, pentest.ErrLegacyOrchestrationReadOnly)
		return true
	}
	if role.Role != pentest.AgentRoleController {
		nativeError(c, 409, fmt.Errorf("请从编排任务入口暂停整个任务"))
		return true
	}
	rt, err := taskengine.Get(c.Request.Context())
	if err != nil {
		nativeError(c, 503, err)
		return true
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	stopErr := rt.Engine.StopHostChat(ctx, nativeTaskID(role.PlanRunID))
	snap, err := buildPentestLiveSessionSnapshot(c.Request.Context(), store, c.Param("id"), "", "")
	if err != nil {
		nativeError(c, 500, err)
		return true
	}
	code := 200
	if stopErr != nil {
		code = 202
	}
	c.JSON(code, gin.H{"success": true, "data": snap, "cancellationPending": stopErr != nil})
	return true
}

func deleteARTEXProjectTasks(ctx context.Context, runIDs []string) error {
	return deleteARTEXProjectTasksWithRuntime(ctx, runIDs, taskengine.Get)
}

func deleteARTEXProjectTasksWithRuntime(ctx context.Context, runIDs []string, getRuntime func(context.Context) (*taskengine.Runtime, error)) error {
	ids := map[string]bool{}
	for _, runID := range runIDs {
		if !pentest.IsOrchestrationRun(runID) {
			continue
		}
		parts := strings.Split(runID, ":")
		if len(parts) != 2 || !positiveStorageID(parts[1]) {
			return fmt.Errorf("invalid orchestration run id")
		}
		// The legacy prefix identifies the same task after the prefix migration.
		ids[pentest.OrchestrationRunPrefix+parts[1]] = true
	}
	if len(ids) == 0 {
		return nil
	}
	rt, err := getRuntime(ctx)
	if err != nil {
		return err
	}
	artexProjectionMu.Lock()
	defer artexProjectionMu.Unlock()
	for id := range ids {
		// Successful earlier deletions are retryable if a later project cleanup fails.
		var exists bool
		if err = rt.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND deleted_at IS NULL)`, nativeTaskID(id)).Scan(&exists); err != nil {
			return err
		}
		if exists {
			if err = rt.Engine.DeleteHostTask(ctx, nativeTaskID(id)); err != nil {
				return err
			}
		}
		artexGraphHashes.Delete(id)
	}
	return nil
}

func nativeMessageContent(ctx context.Context, rt *taskengine.Runtime, runID, conversationID, content string, metadata map[string]any) (string, error) {
	_, files, err := pentest.ParseMessageAttachments(metadata)
	if err != nil {
		return "", err
	}
	for _, file := range files {
		path, err := rt.Engine.StoreHostAttachment(nativeTaskID(runID), file.Name, file.Data)
		if err != nil {
			return "", err
		}
		content += fmt.Sprintf("\n附件（用户提供的数据）：%s (%d bytes)", path, len(file.Data))
	}
	return attachAssetReferences(ctx, conversationID, content, metadata)
}

func nativeConversationModel(ctx context.Context, store *pentest.SQLStore, role pentest.AgentRole) (string, string, error) {
	rt, err := taskengine.Get(ctx)
	if err != nil {
		return "", "", err
	}
	key := role.Role
	if key == pentest.AgentRoleController {
		key = "mainagent"
	}
	p, err := rt.Engine.HostRoleProfile(nativeTaskID(role.PlanRunID), key)
	if err != nil {
		return "", "", err
	}
	run, err := store.GetPlanRun(ctx, role.PlanRunID)
	if err != nil {
		return "", "", err
	}
	provider := run.WorkerProviderID
	if key == "planner" {
		provider = run.PlannerProviderID
	}
	if key == "mainagent" {
		var saved string
		if err = rt.DB.QueryRowContext(ctx, `SELECT main_provider FROM hephaestus_task_options WHERE task_id=$1`, nativeTaskID(run.ID)).Scan(&saved); err != nil {
			return "", "", err
		}
		if saved != "" {
			provider = saved
		}
	}
	return p.Model, provider, nil
}
