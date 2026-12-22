package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/pkg/airun"
)

// retestFindingReference is the small metadata payload sent with
// POST /ai/sessions when a new conversation is created specifically to retest
// one finding. It is also the shape accepted for AI-workbench independent
// retests; both paths create the same durable finding -> conversation link.
type retestFindingReference struct {
	Kind      string `json:"kind"`
	FindingID string `json:"findingId"`
	Source    string `json:"source,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
	Version   int    `json:"version,omitempty"`
}

// parseRetestFindingReference reads metadata.retestFinding. It returns present
// so malformed references can be rejected without affecting ordinary sessions.
func parseRetestFindingReference(metadata map[string]any) (ref retestFindingReference, present bool, err error) {
	if metadata == nil {
		return retestFindingReference{}, false, nil
	}
	raw, ok := metadata["retestFinding"]
	if !ok || raw == nil {
		return retestFindingReference{}, false, nil
	}
	encoded, marshalErr := json.Marshal(raw)
	if marshalErr != nil {
		return retestFindingReference{}, true, fmt.Errorf("无效的复测漏洞引用")
	}
	if unmarshalErr := json.Unmarshal(encoded, &ref); unmarshalErr != nil {
		return retestFindingReference{}, true, fmt.Errorf("无效的复测漏洞引用")
	}
	ref.Kind = strings.ToLower(strings.TrimSpace(ref.Kind))
	ref.FindingID = strings.TrimSpace(ref.FindingID)
	ref.Source = strings.ToLower(strings.TrimSpace(ref.Source))
	ref.TaskID = strings.TrimSpace(ref.TaskID)
	if ref.Kind != pentest.FindingRetestSessionKindAI && ref.Kind != pentest.FindingRetestSessionKindScan {
		return retestFindingReference{}, true, fmt.Errorf("复测漏洞类型无效")
	}
	if ref.FindingID == "" {
		return retestFindingReference{}, true, fmt.Errorf("复测漏洞 ID 不能为空")
	}
	return ref, true, nil
}

// resolveRetestFindingReference validates the reference against its source
// record and returns the normalized link plus the display title used for the
// retest conversation.
func resolveRetestFindingReference(ctx context.Context, store *pentest.SQLStore, ref retestFindingReference, projectID string) (pentest.FindingRetestSession, string, error) {
	switch ref.Kind {
	case pentest.FindingRetestSessionKindAI:
		finding, err := store.GetFinding(ctx, ref.FindingID)
		if errors.Is(err, sql.ErrNoRows) {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("要复测的漏洞不存在")
		}
		if err != nil {
			return pentest.FindingRetestSession{}, "", err
		}
		if projectID == "" || finding.ProjectID != projectID {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("要复测的漏洞不属于当前项目")
		}
		return pentest.FindingRetestSession{
			Kind:         pentest.FindingRetestSessionKindAI,
			ProjectID:    finding.ProjectID,
			FindingID:    finding.ID,
			FindingTitle: finding.Title,
		}, firstNonEmptyPentest(finding.Title, finding.ID), nil
	case pentest.FindingRetestSessionKindScan:
		db, err := openScanFindingDB()
		if err != nil {
			return pentest.FindingRetestSession{}, "", err
		}
		finding, err := loadScanFindingByID(ctx, db, ref.FindingID)
		if errors.Is(err, sql.ErrNoRows) {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("要复测的扫描漏洞不存在")
		}
		if err != nil {
			return pentest.FindingRetestSession{}, "", err
		}
		if ref.Source != "" && ref.Source != finding.Source {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("漏洞来源与记录不一致")
		}
		if ref.TaskID != "" && ref.TaskID != finding.TaskID {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("漏洞任务与记录不一致")
		}
		if ref.Version > 0 && ref.Version != finding.Version {
			return pentest.FindingRetestSession{}, "", fmt.Errorf("漏洞扫描版本与记录不一致")
		}
		title := firstNonEmptyPentest(finding.Title, finding.TaskName, finding.NativeID)
		return pentest.FindingRetestSession{
			Kind:         pentest.FindingRetestSessionKindScan,
			ProjectID:    projectID,
			FindingID:    finding.NativeID,
			FindingTitle: title,
			Source:       finding.Source,
			TaskID:       finding.TaskID,
			Version:      finding.Version,
		}, title, nil
	default:
		return pentest.FindingRetestSession{}, "", fmt.Errorf("复测漏洞类型无效")
	}
}

func retestConversationTitle(findingTitle string) string {
	return "复测 · " + strings.TrimSpace(findingTitle)
}

// findingRetestSessionViews enriches durable links with the current
// conversation state. completed comes from the link's retest_id, which is set
// only when a result is recorded and cleared when a new retest attempt begins.
func findingRetestSessionViews(ctx context.Context, store *pentest.SQLStore, sessions []pentest.FindingRetestSession) ([]gin.H, error) {
	views := make([]gin.H, 0, len(sessions))
	for _, session := range sessions {
		conversation, err := store.GetConversation(ctx, session.ConversationID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		status := reconcilePentestConversationStatus(ctx, store, conversation)
		views = append(views, gin.H{
			"id":                    session.ID,
			"kind":                  session.Kind,
			"findingId":             session.FindingID,
			"findingTitle":          session.FindingTitle,
			"source":                session.Source,
			"taskId":                session.TaskID,
			"version":               session.Version,
			"conversationId":        session.ConversationID,
			"conversationTitle":     conversation.Title,
			"conversationStatus":    status,
			"conversationUpdatedAt": conversation.UpdatedAt.Format(time.RFC3339),
			"createdAt":             session.CreatedAt.Format(time.RFC3339),
			"active":                airun.ConversationStatusIsActive(status),
			"completed":             strings.TrimSpace(session.RetestID) != "",
			"retestId":              session.RetestID,
			"standalone":            session.Standalone,
		})
	}
	return views, nil
}

// retestTaskView is the compact reference carried on a session task/summary so
// the workbench rail can mark retest conversations without a second request.
func retestTaskView(sessions []pentest.FindingRetestSession) gin.H {
	if len(sessions) == 0 {
		return nil
	}
	session := sessions[0]
	return gin.H{
		"id":           session.ID,
		"kind":         session.Kind,
		"findingId":    session.FindingID,
		"findingTitle": session.FindingTitle,
		"source":       session.Source,
		"taskId":       session.TaskID,
		"version":      session.Version,
		"standalone":   session.Standalone,
	}
}

func sessionRetestView(ctx context.Context, store *pentest.SQLStore, conversationID string) gin.H {
	links, err := store.ListFindingRetestSessionsByConversations(ctx, []string{conversationID})
	if err != nil {
		return nil
	}
	return retestTaskView(links[strings.TrimSpace(conversationID)])
}

func beginAIRetestSession(ctx context.Context, store *pentest.SQLStore, finding pentest.Finding, conversationID string) error {
	if err := linkAIRetestSession(ctx, store, finding, conversationID); err != nil {
		return err
	}
	return store.BeginFindingRetestSession(ctx, aiRetestSessionFilter(finding), conversationID)
}

func completeAIRetestSession(ctx context.Context, store *pentest.SQLStore, finding pentest.Finding, conversationID, retestID string) error {
	if err := linkAIRetestSession(ctx, store, finding, conversationID); err != nil {
		return err
	}
	filter := aiRetestSessionFilter(finding)
	if err := store.CompleteFindingRetestSession(ctx, filter, conversationID, retestID); err != nil {
		return err
	}
	return completeOrchestrationRetestSessions(ctx, store, filter, conversationID, retestID)
}

func beginScanRetestSession(ctx context.Context, store *pentest.SQLStore, finding scanFindingRecord, conversationID, projectID string) error {
	if err := linkScanFindingRetestSession(ctx, store, finding, conversationID, projectID); err != nil {
		return err
	}
	return store.BeginFindingRetestSession(ctx, scanRetestSessionFilter(finding), conversationID)
}

func completeScanRetestSession(ctx context.Context, store *pentest.SQLStore, finding scanFindingRecord, conversationID, projectID, retestID string) error {
	if err := linkScanFindingRetestSession(ctx, store, finding, conversationID, projectID); err != nil {
		return err
	}
	filter := scanRetestSessionFilter(finding)
	if err := store.CompleteFindingRetestSession(ctx, filter, conversationID, retestID); err != nil {
		return err
	}
	return completeOrchestrationRetestSessions(ctx, store, filter, conversationID, retestID)
}

// completeOrchestrationRetestSessions closes the other open links of the same
// orchestration run. A main-controller-initiated retest spans the controller
// conversation (which asks for the retest) and the Worker conversation (which
// records the conclusion). Only the Worker's link was marked completed before,
// so the finding detail kept showing the controller session as "ended without a
// result" after a conclusion already existed. Retest attempts in other runs or
// standalone conversations must stay untouched.
func completeOrchestrationRetestSessions(ctx context.Context, store *pentest.SQLStore, filter pentest.FindingRetestSessionFilter, conversationID, retestID string) error {
	role, err := store.GetAgentRole(ctx, conversationID)
	if err != nil {
		return err
	}
	if !pentest.IsOrchestrationRun(role.PlanRunID) {
		return nil
	}
	links, err := store.ListFindingRetestSessions(ctx, filter)
	if err != nil {
		return err
	}
	for _, link := range links {
		if strings.TrimSpace(link.RetestID) != "" || link.ConversationID == conversationID {
			continue
		}
		linkRole, roleErr := store.GetAgentRole(ctx, link.ConversationID)
		if roleErr != nil {
			return roleErr
		}
		if linkRole.PlanRunID != role.PlanRunID {
			continue
		}
		if err := store.CompleteFindingRetestSession(ctx, filter, link.ConversationID, retestID); err != nil {
			return err
		}
	}
	return nil
}

func scanRetestSessionFilter(finding scanFindingRecord) pentest.FindingRetestSessionFilter {
	return pentest.FindingRetestSessionFilter{
		Kind:      pentest.FindingRetestSessionKindScan,
		FindingID: finding.NativeID,
		Source:    finding.Source,
		TaskID:    finding.TaskID,
		Version:   finding.Version,
	}
}

func aiRetestSessionFilter(finding pentest.Finding) pentest.FindingRetestSessionFilter {
	return pentest.FindingRetestSessionFilter{
		Kind:      pentest.FindingRetestSessionKindAI,
		FindingID: finding.ID,
	}
}

// linkScanFindingRetestSession upserts the link for a scan finding. It is used
// when a retest tool runs so conversations created outside the prepare flow
// (for example a continued session) still become discoverable from the finding.
func linkScanFindingRetestSession(ctx context.Context, store *pentest.SQLStore, finding scanFindingRecord, conversationID, projectID string) error {
	if store == nil {
		return nil
	}
	title := firstNonEmptyPentest(finding.Title, finding.TaskName, finding.NativeID)
	_, err := store.UpsertFindingRetestSession(ctx, pentest.FindingRetestSession{
		Kind:           pentest.FindingRetestSessionKindScan,
		ProjectID:      projectID,
		FindingID:      finding.NativeID,
		FindingTitle:   title,
		Source:         finding.Source,
		TaskID:         finding.TaskID,
		Version:        finding.Version,
		ConversationID: conversationID,
	})
	return err
}

// linkAIRetestSession is the AI-finding counterpart. Standalone is false here:
// these links are created by a tool call inside an existing session, not by the
// session-creation flow that establishes a dedicated retest workspace.
func linkAIRetestSession(ctx context.Context, store *pentest.SQLStore, finding pentest.Finding, conversationID string) error {
	if store == nil {
		return nil
	}
	_, err := store.UpsertFindingRetestSession(ctx, pentest.FindingRetestSession{
		Kind:           pentest.FindingRetestSessionKindAI,
		ProjectID:      finding.ProjectID,
		FindingID:      finding.ID,
		FindingTitle:   firstNonEmptyPentest(finding.Title, finding.ID),
		ConversationID: conversationID,
	})
	return err
}
