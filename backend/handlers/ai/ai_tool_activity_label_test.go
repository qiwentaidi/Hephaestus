package ai

import (
	"context"
	"encoding/json"
	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine/db"
	"hephaestus-backend/pkg/toolruntime"
	"testing"
	"time"
)

func TestARTEXFailedOutcomeLabelsToolAsFailed(t *testing.T) {
	ctx := context.Background()
	store := openAIPentestHandlerTestStore(t)
	project, err := store.UpsertProject(ctx, pentest.Project{Name: "failed tool label"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := store.UpsertConversation(ctx, pentest.Conversation{ID: "orchestration:failed-label:worker", ProjectID: project.ID, Mode: pentest.SoloPentestMode})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreatePlanRun(ctx, pentest.PlanRun{ID: "orchestration:failed-label", ProjectID: project.ID, PlannerConversationID: conv.ID, Objective: "test"})
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	call := db.Activity{ID: 1, Kind: "tool_use", Tool: "Bash", ToolUseID: "call-failed", Detail: `{"command":"python3 missing.py"}`, CreatedAt: start}
	if err = projectARTEXActivity(ctx, store, run, conv.ID, call); err != nil {
		t.Fatal(err)
	}
	done := start.Add(time.Second)
	call.ID = 2
	call.Kind = "tool_result"
	call.CreatedAt = done
	call.Detail = toolruntime.Outcome{
		Runtime:     "norma",
		ToolName:    "Bash",
		ToolUseID:   "call-failed",
		Status:      "failed",
		Output:      "ModuleNotFoundError: No module named 'Crypto'",
		Error:       "command failed (exit 1)",
		StartedAt:   start,
		CompletedAt: &done,
	}.JSON()
	if err = projectARTEXActivity(ctx, store, run, conv.ID, call); err != nil {
		t.Fatal(err)
	}

	messages, err := store.ListMessages(ctx, conv.ID, -1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range messages {
		if message.Role != "progress" {
			continue
		}
		var payload pentestProgressPayload
		if err := json.Unmarshal([]byte(message.Content), &payload); err != nil || payload.Type != "tool_done" {
			continue
		}
		found = true
		if payload.Status != "failed" || payload.Label != "工具调用失败：Bash" {
			t.Fatalf("failed tool result stored with inconsistent label: %+v", payload)
		}
		item := pentestProgressChatItem(message)
		if item == nil || item["status"] != "failed" || item["label"] != "工具调用失败：Bash" {
			t.Fatalf("failed tool result projected with inconsistent label: %#v", item)
		}
	}
	if !found {
		t.Fatal("tool_done progress message was not stored")
	}
}

func TestPentestProgressChatItemRepairsMismatchedToolStatusLabel(t *testing.T) {
	content, err := json.Marshal(pentestProgressPayload{
		Type:     "tool_done",
		Label:    "工具调用完成：Bash",
		Detail:   "ModuleNotFoundError: No module named 'Crypto'",
		Status:   "failed",
		ToolName: "Bash",
	})
	if err != nil {
		t.Fatal(err)
	}
	item := pentestProgressChatItem(pentest.Message{
		ID:             "progress-1",
		ConversationID: "conversation-1",
		Role:           "progress",
		Content:        string(content),
		CreatedAt:      time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC),
	})
	if item == nil {
		t.Fatal("progress item was dropped")
	}
	if item["status"] != "failed" || item["label"] != "工具调用失败：Bash" {
		t.Fatalf("historical failed tool item still says it completed: %#v", item)
	}
}
