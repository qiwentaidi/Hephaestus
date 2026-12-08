package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	artexdb "hephaestus-backend/lib/pentest/taskengine/db"
	aipkg "hephaestus-backend/pkg/ai"

	"github.com/gin-gonic/gin"
)

// AIPlanScopeRow is one row of a run's test scope. The native engine registers
// live-target rows from the objective (goalsScopeTail/add_task_scope), from the
// assets it inserts, and from the operator through the task UI; a static review
// gets one repo/app row describing the material it was created with. They are
// the run's authorization boundary and the coverage denominator, so the UI shows
// them instead of a create-time target list.
type AIPlanScopeRow struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Source string `json:"source"`
	Reason string `json:"reason,omitempty"`
}

// staticScenario reports whether the run reviews material instead of live
// targets. Static review has no network boundary: its scope is the repository or
// package the operator supplied.
func staticScenario(scenario string) bool {
	return scenario == "codeaudit" || scenario == "apkaudit"
}

// materialScopeKind maps a static scenario to the kind that stores its material.
func materialScopeKind(scenario string) string {
	if scenario == "apkaudit" {
		return "app"
	}
	return "repo"
}

func isMaterialScopeKind(kind string) bool {
	return kind == "repo" || kind == "app"
}

// runScenario resolves the run's scenario from the native task row. Scenario is
// not persisted on the plan run and the scope read path does not run the
// list/detail projection, so an empty field must not be mistaken for a pentest
// run when the filter decides what counts as scope.
func runScenario(rt *taskengine.Runtime, run pentest.PlanRun) string {
	if run.Scenario != "" || rt == nil {
		return run.Scenario
	}
	taskID, err := nativeTaskInt64(run)
	if err != nil {
		return ""
	}
	task, err := rt.DB.GetTask(taskID)
	if err != nil || task == nil {
		return ""
	}
	return task.Scenario
}

// planScopeRow projects a stored row onto the value the UI displays. Company
// rows carry a resolved name; ICP, keyword, repository and app rows live in Value.
func planScopeRow(row artexdb.TaskScope) AIPlanScopeRow {
	value := row.Value
	switch row.Kind {
	case "root_domain", "subdomain":
		value = row.Domain
	case "ip", "cidr":
		value = row.Net
	case "company":
		if row.CompanyName != "" {
			value = row.CompanyName
		}
	}
	return AIPlanScopeRow{ID: row.ID, Kind: row.Kind, Value: value, Source: row.Source, Reason: row.Reason}
}

func nativeTaskInt64(run pentest.PlanRun) (int64, error) {
	taskID, err := strconv.ParseInt(nativeTaskID(run.ID), 10, 64)
	if err != nil || taskID <= 0 {
		return 0, fmt.Errorf("invalid orchestration task id: %s", run.ID)
	}
	return taskID, nil
}

func planScopeRows(rt *taskengine.Runtime, run pentest.PlanRun) ([]AIPlanScopeRow, error) {
	if rt == nil {
		return nil, fmt.Errorf("orchestration runtime unavailable")
	}
	taskID, err := nativeTaskInt64(run)
	if err != nil {
		return nil, err
	}
	stored, err := rt.DB.Assets().ListTaskScope(taskID)
	if err != nil {
		return nil, err
	}
	rows := make([]AIPlanScopeRow, 0, len(stored))
	static := staticScenario(runScenario(rt, run))
	for _, row := range stored {
		// Runs created before static review registered its material can still
		// carry asset-derived host rows. Nobody may be authorized for a whole
		// code-hosting domain, so they never reach the panel.
		if static && !isMaterialScopeKind(row.Kind) {
			continue
		}
		rows = append(rows, planScopeRow(row))
	}
	return rows, nil
}

// addMaterialScope registers the task material as the run's authorization
// boundary. A code audit is authorized for one repository or source tree and an
// APK review for one package; deriving a host from a repository URL would
// authorize every repository on that host.
func addMaterialScope(rt *taskengine.Runtime, taskID, kind, value, reason string) error {
	if rt == nil {
		return fmt.Errorf("orchestration runtime unavailable")
	}
	id, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("invalid orchestration task id: %s", taskID)
	}
	_, err = rt.DB.Assets().AddAgentScope(id, kind, value, reason, "auto")
	return err
}

// ensureStaticMaterialScope repairs runs created before the material scope was
// registered. Without it those runs show only stale host rows, which are hidden
// for static review, leaving the panel empty. The material is recovered from the
// run's declared scope, the stored APK report or the native task description;
// when it cannot be recovered the run is left alone rather than guessed.
func ensureStaticMaterialScope(rt *taskengine.Runtime, run pentest.PlanRun) {
	scenario := runScenario(rt, run)
	if rt == nil || !staticScenario(scenario) {
		return
	}
	taskID, err := nativeTaskInt64(run)
	if err != nil {
		return
	}
	stored, err := rt.DB.Assets().ListTaskScope(taskID)
	if err != nil {
		return
	}
	for _, row := range stored {
		if isMaterialScopeKind(row.Kind) {
			return
		}
	}
	kind := materialScopeKind(scenario)
	value := ""
	if scenario == "apkaudit" {
		if report, reportErr := rt.Engine.HostAPKReport(nativeTaskID(run.ID)); reportErr == nil {
			value = strings.TrimSpace(report.Package)
		}
	} else {
		// A code-audit run's declared scope is the repository URL or source
		// directory it was created with. Read it verbatim: NormalizeScope drops
		// local paths, and the value must stay whole either way.
		var declared []string
		if json.Unmarshal([]byte(strings.TrimSpace(run.ScopeJSON)), &declared) == nil {
			for _, candidate := range declared {
				if candidate = strings.TrimSpace(candidate); candidate != "" {
					value = candidate
					break
				}
			}
		}
		if value == "" {
			if task, _, taskErr := rt.Engine.HostTask(nativeTaskID(run.ID)); taskErr == nil {
				for _, prefix := range []string{"源码材料：", "源码目录："} {
					if spec := strings.TrimSpace(strings.TrimPrefix(task.Description, prefix)); spec != task.Description {
						value = spec
						break
					}
				}
			}
		}
	}
	if value == "" {
		return
	}
	_, _ = rt.DB.Assets().AddAgentScope(taskID, kind, value, "任务材料", "auto")
}

// addPlanScopeRow records an operator-authored scope row. source="manual" keeps
// it distinguishable from what the agent inferred, so the UI can label both.
func addPlanScopeRow(rt *taskengine.Runtime, run pentest.PlanRun, kind, value, reason string) ([]AIPlanScopeRow, error) {
	if rt == nil {
		return nil, fmt.Errorf("orchestration runtime unavailable")
	}
	taskID, err := nativeTaskInt64(run)
	if err != nil {
		return nil, err
	}
	if _, err = rt.DB.Assets().AddAgentScope(taskID, kind, value, reason, "manual"); err != nil {
		return nil, err
	}
	return planScopeRows(rt, run)
}

func deletePlanScopeRow(rt *taskengine.Runtime, run pentest.PlanRun, id int64) ([]AIPlanScopeRow, error) {
	if rt == nil {
		return nil, fmt.Errorf("orchestration runtime unavailable")
	}
	taskID, err := nativeTaskInt64(run)
	if err != nil {
		return nil, err
	}
	removed, err := rt.DB.Assets().DeleteTaskScope(taskID, id)
	if err != nil {
		return nil, err
	}
	if !removed {
		return nil, sql.ErrNoRows
	}
	return planScopeRows(rt, run)
}

// scopeHostValue keeps the project-level projection to real assets. Company, ICP
// and keyword rows describe the engagement, not an asset, so they stay in the
// run panel where their kind is visible.
func scopeHostValue(row AIPlanScopeRow) string {
	switch row.Kind {
	case "root_domain", "subdomain", "ip", "cidr":
		return row.Value
	}
	return ""
}

func dedupeNonEmpty(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// orchestrationRunScopeHosts returns the host values the engine registered for a
// single run. Legacy/absent runs and a closed runtime degrade to no extra scope.
func orchestrationRunScopeHosts(ctx context.Context, rt *taskengine.Runtime, store *pentest.SQLStore, runID string) []string {
	if rt == nil || store == nil || !pentest.IsOrchestrationRun(runID) {
		return nil
	}
	run, err := store.GetPlanRun(ctx, runID)
	if err != nil {
		return nil
	}
	rows, err := planScopeRows(rt, run)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if host := scopeHostValue(row); host != "" {
			out = append(out, host)
		}
	}
	return dedupeNonEmpty(out)
}

// orchestrationProjectScope merges a project's declared scope with the hosts of
// every orchestration run it owns. New runs may start without a target list, so
// this keeps "N 个资产", report scope and retest inheritance accurate without a
// second, operator-maintained copy of the same boundary.
func orchestrationProjectScope(ctx context.Context, rt *taskengine.Runtime, store *pentest.SQLStore, project pentest.Project) []string {
	declared := parseScopeJSON(project.ScopeJSON)
	if rt == nil || store == nil {
		return declared
	}
	runs, err := store.ListPlanRunsByProject(ctx, project.ID, 200)
	if err != nil {
		return declared
	}
	values := append([]string(nil), declared...)
	for _, run := range runs {
		if !pentest.IsOrchestrationRun(run.ID) {
			continue
		}
		rows, err := planScopeRows(rt, run)
		if err != nil {
			continue
		}
		for _, row := range rows {
			if host := scopeHostValue(row); host != "" {
				values = append(values, host)
			}
		}
	}
	return dedupeNonEmpty(values)
}

// orchestrationConversationScopeHosts resolves the run behind an orchestration
// conversation (controller, planner or worker) and returns its registered hosts.
func orchestrationConversationScopeHosts(ctx context.Context, store *pentest.SQLStore, conversationID string) []string {
	if store == nil || conversationID == "" {
		return nil
	}
	role, err := store.GetAgentRole(ctx, conversationID)
	if err != nil || !pentest.IsOrchestrationRun(role.PlanRunID) {
		return nil
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		return nil
	}
	return orchestrationRunScopeHosts(ctx, rt, store, role.PlanRunID)
}

// planRunScopeTarget resolves the run and the native runtime shared by the scope
// handlers. Legacy runs have no native task, so they stay read-only exactly like
// the other orchestration mutations.
func planRunScopeTarget(c *gin.Context) (pentest.PlanRun, *taskengine.Runtime, bool) {
	ctx := c.Request.Context()
	store, err := aipkg.StoreFromAppDB(ctx)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return pentest.PlanRun{}, nil, false
	}
	run, err := store.GetPlanRun(ctx, c.Param("id"))
	if err != nil {
		nativeError(c, http.StatusNotFound, err)
		return pentest.PlanRun{}, nil, false
	}
	if !pentest.IsOrchestrationRun(run.ID) {
		nativeError(c, http.StatusConflict, pentest.ErrLegacyOrchestrationReadOnly)
		return pentest.PlanRun{}, nil, false
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		nativeError(c, http.StatusServiceUnavailable, err)
		return pentest.PlanRun{}, nil, false
	}
	return run, rt, true
}

func ListAIPlanScopeHandler(c *gin.Context) {
	run, rt, ok := planRunScopeTarget(c)
	if !ok {
		return
	}
	ensureStaticMaterialScope(rt, run)
	rows, err := planScopeRows(rt, run)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"scope": rows}})
}

func AddAIPlanScopeHandler(c *gin.Context) {
	var req struct {
		Kind   string `json:"kind"`
		Value  string `json:"value"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	run, rt, ok := planRunScopeTarget(c)
	if !ok {
		return
	}
	rows, err := addPlanScopeRow(rt, run, strings.ToLower(strings.TrimSpace(req.Kind)), strings.TrimSpace(req.Value), strings.TrimSpace(req.Reason))
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"scope": rows}})
}

func DeleteAIPlanScopeHandler(c *gin.Context) {
	run, rt, ok := planRunScopeTarget(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("scopeId"), 10, 64)
	if err != nil || id <= 0 {
		nativeError(c, http.StatusBadRequest, fmt.Errorf("测试范围记录 id 无效: %s", c.Param("scopeId")))
		return
	}
	rows, err := deletePlanScopeRow(rt, run, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			nativeError(c, http.StatusNotFound, fmt.Errorf("测试范围记录不存在或已删除"))
			return
		}
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"scope": rows}})
}
