package ai

import (
	"context"
	"database/sql"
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

// AIPlanScopeRow is one asset row of a run's test scope. The native engine
// registers these rows from the objective (goalsScopeTail/add_task_scope), from
// assets it inserts, and from the operator through the task UI; they are the
// run's authorization boundary and the coverage denominator, so the UI shows
// them instead of a create-time target list.
type AIPlanScopeRow struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Source string `json:"source"`
	Reason string `json:"reason,omitempty"`
}

// planScopeRow projects a stored row onto the value the UI displays. Company
// rows carry a resolved name; ICP and keyword rows live in Value.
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
	for _, row := range stored {
		rows = append(rows, planScopeRow(row))
	}
	return rows, nil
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
