package ai

import (
	"context"
	"strings"
	"testing"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/pkg/mcptools"
)

func TestAPIDocTestNativeToolsAreRegistered(t *testing.T) {
	want := []string{
		"api_doc_test_create_task",
		"api_doc_test_get_task",
		"api_doc_test_list_tasks",
		"api_doc_test_list_results",
		"api_doc_test_get_result",
		"api_doc_test_retest_task",
	}
	schemas := map[string]bool{}
	for _, schema := range PentestNativeMCPToolSchemas() {
		schemas[schema.Function.Name] = true
	}
	allowed := map[string]bool{}
	for _, name := range pentest.DefaultPentestToolAllowlist() {
		allowed[name] = true
	}
	for _, name := range want {
		if !schemas[name] {
			t.Fatalf("native schema missing %s", name)
		}
		if !allowed[name] {
			t.Fatalf("default allowlist missing %s", name)
		}
	}
}

func TestAPIDocTestNativeToolValidatesArgumentsBeforeDatabaseAccess(t *testing.T) {
	for _, test := range []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "api_doc_test_create_task", args: map[string]any{}, want: "sourceUrl"},
		{name: "api_doc_test_get_task", args: map[string]any{}, want: "taskId"},
		{name: "api_doc_test_get_result", args: map[string]any{}, want: "taskId"},
		{name: "api_doc_test_retest_task", args: map[string]any{}, want: "taskId"},
	} {
		_, handled, err := mcptools.RunNative(context.Background(), pentest.AgentLoopConfig{}, pentest.AgentToolCall{
			Function: pentest.AgentFunctionCall{Name: test.name, Arguments: test.args},
		})
		if !handled || err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: handled=%v err=%v, want error containing %q", test.name, handled, err, test.want)
		}
	}
}
