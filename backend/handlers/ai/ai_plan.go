package ai

import (
	"errors"
	"net/http"
	"strings"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	aipkg "hephaestus-backend/pkg/ai"

	"github.com/gin-gonic/gin"
)

type createPlanRunRequest struct {
	ProjectID string `json:"projectId"`
	Objective string `json:"objective"`
	// Targets and Scope are optional for a pentest run: the native goal
	// decomposer lifts the test scope out of Objective via add_task_scope, so an
	// objective that names a finding or a system is enough to start. Callers that
	// already have an asset list (asset center) still pass one.
	Targets           []string `json:"targets"`
	ProjectName       string   `json:"projectName"`
	Scope             []string `json:"scope"`
	PlannerProviderID string   `json:"plannerProviderId"`
	PlannerModel      string   `json:"plannerModel"`
	WorkerProviderID  string   `json:"workerProviderId"`
	WorkerModel       string   `json:"workerModel"`
	MaxWorkers        int      `json:"maxWorkers"`
	MaxTotalWorkers   int      `json:"maxTotalWorkers"`
	// SourceTaskIDs are native orchestration task ids whose read-only blackboard
	// this run inherits (decimal strings; legacy runs have no native task and are
	// rejected). Bounded by db.MaxTaskSourceCount.
	SourceTaskIDs []string `json:"sourceTaskIds"`
	// Scenario selects the task's tool surface and prompts: pentest (default),
	// codeaudit or apkaudit. A code-audit run needs SourcePath — an absolute
	// directory on the server — instead of targets; an APK review needs an uploaded
	// package (or MaterialURL) and no targets.
	Scenario    string `json:"scenario"`
	SourcePath  string `json:"sourcePath"`
	MaterialURL string `json:"materialURL"`
}

func CreateAIPlanRunHandler(c *gin.Context) { createARTEXPlan(c) }

func ReopenAIPlanRunHandler(c *gin.Context) {
	var req struct {
		GoalIDs            []int64 `json:"goalIds"`
		IntentIDs          []int64 `json:"intentIds"`
		AcceptanceCriteria string  `json:"acceptanceCriteria"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	ctx := c.Request.Context()
	store, err := aipkg.StoreFromAppDB(ctx)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	run, err := store.GetPlanRun(ctx, c.Param("id"))
	if err != nil {
		nativeError(c, http.StatusNotFound, err)
		return
	}
	if !pentest.IsOrchestrationRun(run.ID) {
		nativeError(c, http.StatusConflict, pentest.ErrLegacyOrchestrationReadOnly)
		return
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		nativeError(c, http.StatusServiceUnavailable, err)
		return
	}
	if err = rt.Engine.ReopenHostTask(nativeTaskID(run.ID), req.GoalIDs, req.IntentIDs, req.AcceptanceCriteria); err != nil {
		nativeError(c, http.StatusConflict, err)
		return
	}
	projectionErr := syncARTEXRun(ctx, store, rt, run)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": run.ID, "paused": true, "projectionPending": projectionErr != nil}})
}

func ResumeAIPlanRunHandler(c *gin.Context) {
	ctx := c.Request.Context()
	store, err := aipkg.StoreFromAppDB(ctx)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	run, err := store.GetPlanRun(ctx, c.Param("id"))
	if err != nil {
		nativeError(c, http.StatusNotFound, err)
		return
	}
	if !pentest.IsOrchestrationRun(run.ID) {
		nativeError(c, http.StatusConflict, pentest.ErrLegacyOrchestrationReadOnly)
		return
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		nativeError(c, http.StatusServiceUnavailable, err)
		return
	}
	if err = rt.Engine.ResumeHostTask(nativeTaskID(run.ID)); err != nil {
		nativeError(c, http.StatusConflict, err)
		return
	}
	// Resume is committed independently of the UI projection. Returning an error
	// after admission would misleadingly suggest that the task never resumed.
	projectionErr := syncARTEXRun(ctx, store, rt, run)
	_, state, err := rt.Engine.HostTask(nativeTaskID(run.ID))
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	data := gin.H{"id": run.ID, "status": nativeRunState(state.Status)}
	if projectionErr != nil {
		data["projectionPending"] = true
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// PauseAIPlanRunHandler uses the native pause/acknowledgement chain.
func PauseAIPlanRunHandler(c *gin.Context) { cancelAIPlanRun(c) }

// CancelAIPlanRunHandler keeps the old endpoint as a compatibility alias.
func CancelAIPlanRunHandler(c *gin.Context) { cancelAIPlanRun(c) }

func cancelAIPlanRun(c *gin.Context) {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	run, err := store.GetPlanRun(ctx, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if pentest.IsOrchestrationRun(run.ID) {
		cancelARTEXPlan(c, store, run)
		return
	}
	nativeError(c, http.StatusConflict, pentest.ErrLegacyOrchestrationReadOnly)
	return
}

func ListAIPlanRunsHandler(c *gin.Context) {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	projectID := strings.TrimSpace(c.Query("projectId"))
	if c.Query("view") == "summary" {
		items, err := store.ListPlanRunSummaries(ctx, projectID, strings.TrimSpace(c.Query("search")), 100)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
			return
		}
		for i := range items {
			items[i].SourceTaskIDs = projectNativePlanTask(ctx, &items[i].Run)
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
		return
	}
	// Runs are newest-first and paged so long-running projects can reach every
	// run instead of only the newest API window.
	page := max(queryInt(c, "page", 1), 1)
	pageSize := min(max(queryInt(c, "pageSize", 20), 1), 100)
	offset := (page - 1) * pageSize
	total, err := store.CountPlanRuns(ctx, projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	runs, err := store.ListPlanRunsPage(ctx, projectID, pageSize, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	items := make([]map[string]any, 0, len(runs))
	for _, run := range runs {
		project, _ := store.GetProject(ctx, run.ProjectID)
		runItems, _ := store.ListPlanItems(ctx, run.ID)
		if controller, ok := planControllerConversation(ctx, store, run); ok {
			run.ControllerConversationID = controller.ID
		}
		sources := projectNativePlanTask(ctx, &run)
		items = append(items, map[string]any{"run": run, "project": planProjectDTO(project), "items": runItems, "sourceTaskIds": sources})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
		"hasMore":  offset+len(items) < total,
	}})
}

// ListAIPlanItemRowsHandler reads the background projection without requesting
// a synchronous engine snapshot or materializing every item's report.
func ListAIPlanItemRowsHandler(c *gin.Context) {
	ctx := c.Request.Context()
	store, err := aipkg.StoreFromAppDB(ctx)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	run, err := store.GetPlanRun(ctx, c.Param("id"))
	if err != nil {
		nativeError(c, http.StatusNotFound, err)
		return
	}
	search := strings.TrimSpace(c.Query("search"))
	items, err := store.ListPlanItemRows(ctx, run.ID, search)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	data := gin.H{"items": items}
	if search == "" {
		data["summary"] = run.Summary
		data["error"] = run.Error
		// 移动端测试的清单证据独立于 AI 复核结果：任务运行时也要能查看。
		if pentest.IsOrchestrationRun(run.ID) {
			if rt, rtErr := taskengine.Get(ctx); rtErr == nil && rt.Engine.HostTaskScenario(nativeTaskID(run.ID)) == taskengine.APKAuditScenario {
				if report, reportErr := rt.Engine.HostAPKReport(nativeTaskID(run.ID)); reportErr == nil {
					data["apkReport"] = report
				}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func GetAIPlanItemHandler(c *gin.Context) {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	item, err := store.GetPlanItem(c.Request.Context(), c.Param("itemId"))
	if err != nil || item.RunID != c.Param("id") {
		nativeError(c, http.StatusNotFound, errors.New("plan item not found"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": item})
}

func GetAIPlanRunHandler(c *gin.Context) {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	run, err := store.GetPlanRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if run.PlannerConversationID != "" {
		if err := syncARTEXConversation(c.Request.Context(), store, run.PlannerConversationID); err != nil {
			nativeError(c, 503, err)
			return
		}
		run, _ = store.GetPlanRun(c.Request.Context(), run.ID)
	}
	snapshot, err := planRunSnapshot(c.Request.Context(), store, run)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snapshot})
}

// EnsureAIPlanRunControllerHandler opens an existing controller; historical runs
// never acquire a new writable conversation.
func EnsureAIPlanRunControllerHandler(c *gin.Context) {
	store, err := aipkg.StoreFromAppDB(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	run, err := store.GetPlanRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	controller, ok := planControllerConversation(c.Request.Context(), store, run)
	if !ok {
		nativeError(c, 409, pentest.ErrLegacyOrchestrationReadOnly)
		return
	}
	run.ControllerConversationID = controller.ID
	snapshot, err := planRunSnapshot(c.Request.Context(), store, run)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snapshot})
}
