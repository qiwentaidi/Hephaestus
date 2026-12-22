package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hephaestus-backend/lib/pentest"
)

func TestParseRetestFindingReference(t *testing.T) {
	if _, present, err := parseRetestFindingReference(map[string]any{"entrypoint": "ai_penetration_workbench"}); present || err != nil {
		t.Fatalf("ordinary session metadata must not be a retest reference: present=%v err=%v", present, err)
	}
	ref, present, err := parseRetestFindingReference(map[string]any{"retestFinding": map[string]any{"kind": "AI", "findingId": " finding-1 "}})
	if err != nil || !present || ref.Kind != "ai" || ref.FindingID != "finding-1" {
		t.Fatalf("unexpected AI reference: %+v present=%v err=%v", ref, present, err)
	}
	if _, present, err := parseRetestFindingReference(map[string]any{"retestFinding": map[string]any{"kind": "other", "findingId": "x"}}); !present || err == nil {
		t.Fatal("invalid retest kind must be rejected")
	}
	if _, present, err := parseRetestFindingReference(map[string]any{"retestFinding": map[string]any{"kind": "scan"}}); !present || err == nil {
		t.Fatal("missing finding id must be rejected")
	}
}

func TestResolveRetestFindingReferenceStaysInProject(t *testing.T) {
	ctx := context.Background()
	store := openAIPentestHandlerTestStore(t)
	project, err := store.UpsertProject(ctx, pentest.Project{Name: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.UpsertProject(ctx, pentest.Project{Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	finding, err := store.RecordFinding(ctx, pentest.Finding{ProjectID: project.ID, Title: "SQL injection", Status: pentest.FindingStatusOpen})
	if err != nil {
		t.Fatal(err)
	}
	ref := retestFindingReference{Kind: "ai", FindingID: finding.ID}
	link, title, err := resolveRetestFindingReference(ctx, store, ref, project.ID)
	if err != nil || link.FindingID != finding.ID || link.FindingTitle != "SQL injection" || title != "SQL injection" || link.Kind != pentest.FindingRetestSessionKindAI {
		t.Fatalf("unexpected resolved AI link: %+v title=%q err=%v", link, title, err)
	}
	if _, _, err := resolveRetestFindingReference(ctx, store, ref, other.ID); err == nil {
		t.Fatal("a finding from another project must not be linkable")
	}
	if _, _, err := resolveRetestFindingReference(ctx, store, retestFindingReference{Kind: "ai", FindingID: "missing"}, project.ID); err == nil {
		t.Fatal("a missing finding must be rejected")
	}
	if got := retestConversationTitle(" SQL injection "); got != "复测 · SQL injection" {
		t.Fatalf("unexpected retest conversation title: %q", got)
	}
}

func TestOrchestrationRetestResultAlsoCompletesControllerSession(t *testing.T) {
	ctx := context.Background()
	store := openAIPentestHandlerTestStore(t)
	project, err := store.UpsertProject(ctx, pentest.Project{Name: "orchestrated retest"})
	if err != nil {
		t.Fatal(err)
	}
	run := pentest.PlanRun{ID: "orchestration:71", ProjectID: project.ID, PlannerConversationID: "planner", Objective: "fixture"}
	for _, entry := range []struct{ id, role, runID string }{
		{id: "main", role: pentest.AgentRoleController, runID: run.ID},
		{id: "worker", role: pentest.AgentRoleWorker, runID: run.ID},
		{id: "other-worker", role: pentest.AgentRoleWorker, runID: "orchestration:72"},
		{id: "standalone", role: "", runID: ""},
	} {
		if _, err = store.UpsertConversation(ctx, pentest.Conversation{ID: entry.id, ProjectID: project.ID, Mode: pentest.SoloPentestMode}); err != nil {
			t.Fatal(err)
		}
		if entry.role != "" {
			if err = store.SetAgentRole(ctx, entry.id, entry.role, "", entry.runID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = store.CreatePlanRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	finding, err := store.RecordFinding(ctx, pentest.Finding{ProjectID: project.ID, Title: "密文信道", Status: pentest.FindingStatusOpen})
	if err != nil {
		t.Fatal(err)
	}
	for _, conversationID := range []string{"main", "worker", "other-worker", "standalone"} {
		if _, err = store.UpsertFindingRetestSession(ctx, pentest.FindingRetestSession{
			Kind: pentest.FindingRetestSessionKindAI, ProjectID: project.ID, FindingID: finding.ID,
			FindingTitle: finding.Title, ConversationID: conversationID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := store.RecordFindingRetest(ctx, pentest.FindingRetest{
		FindingID: finding.ID, ConversationID: "worker", Result: "fixed", Summary: "verified fix",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = completeAIRetestSession(ctx, store, finding, "worker", result.ID); err != nil {
		t.Fatal(err)
	}
	links, err := store.ListFindingRetestSessions(ctx, aiRetestSessionFilter(finding))
	if err != nil {
		t.Fatal(err)
	}
	completed := map[string]string{}
	for _, link := range links {
		completed[link.ConversationID] = link.RetestID
	}
	if completed["main"] != result.ID || completed["worker"] != result.ID {
		t.Fatalf("orchestration retest did not complete the controller and worker sessions: %+v", completed)
	}
	if completed["other-worker"] != "" || completed["standalone"] != "" {
		t.Fatalf("retest result leaked to another run or standalone session: %+v", completed)
	}
}

func TestFindingDetailShowsRetestSessionBeforeOutcome(t *testing.T) {
	ctx := context.Background()
	store := openAIPentestHandlerTestStore(t)
	project, err := store.UpsertProject(ctx, pentest.Project{Name: "retest detail"})
	if err != nil {
		t.Fatal(err)
	}
	finding, err := store.RecordFinding(ctx, pentest.Finding{ProjectID: project.ID, Title: "SQL injection", Status: pentest.FindingStatusOpen})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := store.UpsertConversation(ctx, pentest.Conversation{ProjectID: project.ID, Title: "复测 · SQL injection", Mode: pentest.SoloPentestMode, Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	link, err := store.UpsertFindingRetestSession(ctx, pentest.FindingRetestSession{
		Kind: pentest.FindingRetestSessionKindAI, ProjectID: project.ID, FindingID: finding.ID,
		FindingTitle: finding.Title, ConversationID: conversation.ID, Standalone: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	detail, err := buildPentestFindingDetail(ctx, store, finding.ID)
	if err != nil {
		t.Fatal(err)
	}
	sessions, ok := detail["retestSessions"].([]gin.H)
	if !ok || len(sessions) != 1 {
		t.Fatalf("finding detail did not expose the linked session before any outcome: %#v", detail["retestSessions"])
	}
	view := sessions[0]
	if view["id"] != link.ID || view["conversationId"] != conversation.ID || view["conversationTitle"] != conversation.Title || view["completed"] != false {
		t.Fatalf("unexpected in-progress session view: %#v", view)
	}
	if len(detail["retests"].([]pentest.FindingRetest)) != 0 {
		t.Fatal("a session link must not fabricate an outcome record")
	}
	shared := sessionRetestView(ctx, store, conversation.ID)
	if shared == nil || shared["findingId"] != finding.ID || shared["standalone"] != true {
		t.Fatalf("session snapshot loses its retest context: %#v", shared)
	}

	result, err := store.RecordFindingRetest(ctx, pentest.FindingRetest{FindingID: finding.ID, ConversationID: conversation.ID, Result: "fixed", Summary: "parameterized query works"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteFindingRetestSession(ctx, aiRetestSessionFilter(finding), conversation.ID, result.ID); err != nil {
		t.Fatal(err)
	}
	detail, err = buildPentestFindingDetail(ctx, store, finding.ID)
	if err != nil {
		t.Fatal(err)
	}
	sessions = detail["retestSessions"].([]gin.H)
	if len(sessions) != 1 || sessions[0]["completed"] != true {
		t.Fatalf("recorded outcome did not finish the linked session: %#v", sessions)
	}
}

func TestScanFindingRetestSessionsHandlerIncludesInProgress(t *testing.T) {
	ctx := context.Background()
	db := openScanRetestTestDB(t)
	web := seedWebScanFinding(t, db)
	withScanRetestDB(t, db)
	store := openAIPentestHandlerTestStore(t)
	previousStore := openScanRetestStore
	openScanRetestStore = func(context.Context) (*pentest.SQLStore, error) { return store, nil }
	t.Cleanup(func() { openScanRetestStore = previousStore })

	project, err := store.UpsertProject(ctx, pentest.Project{Name: "scan retest"})
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := store.UpsertConversation(ctx, pentest.Conversation{ProjectID: project.ID, Title: "复测 · PHP2Shell Active Crash Detection", Mode: pentest.SoloPentestMode, Status: "running"})
	if err != nil {
		t.Fatal(err)
	}
	finding := scanFindingFromWeb(ctx, db, web)
	if _, err := store.UpsertFindingRetestSession(ctx, pentest.FindingRetestSession{
		Kind: pentest.FindingRetestSessionKindScan, ProjectID: project.ID, FindingID: web.ID,
		FindingTitle: web.VulnName, Source: finding.Source, TaskID: finding.TaskID, Version: finding.Version,
		ConversationID: conversation.ID, Standalone: true,
	}); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/ai/scan-findings/retest-sessions?id="+web.ID, nil)
	ListScanFindingRetestSessionsHandler(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("retest sessions status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Success bool `json:"success"`
		Data    []struct {
			ConversationID    string `json:"conversationId"`
			ConversationTitle string `json:"conversationTitle"`
			Completed         bool   `json:"completed"`
			Standalone        bool   `json:"standalone"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Success || len(response.Data) != 1 || response.Data[0].ConversationID != conversation.ID || response.Data[0].Completed || !response.Data[0].Standalone {
		t.Fatalf("unexpected scan retest session response: %s", recorder.Body.String())
	}
	if !strings.Contains(response.Data[0].ConversationTitle, "复测 ·") {
		t.Fatalf("retest conversation title was not exposed: %q", response.Data[0].ConversationTitle)
	}

	result, err := recordScanFindingRetest(ctx, db, finding, conversation.ID, scanRetestResultFixed, "the endpoint now returns 404", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteFindingRetestSession(ctx, scanRetestSessionFilter(finding), conversation.ID, result.ID); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/ai/scan-findings/retest-sessions?id="+web.ID, nil)
	ListScanFindingRetestSessionsHandler(c)
	response.Data = nil
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 1 || !response.Data[0].Completed {
		t.Fatalf("scan outcome did not mark the linked session completed: %s", recorder.Body.String())
	}
}
