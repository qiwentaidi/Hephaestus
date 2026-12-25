package mcp

import "testing"

func TestAPIDocTestMCPToolsExposed(t *testing.T) {
	for _, test := range []struct {
		name       string
		permission string
		readOnly   bool
	}{
		{name: "api_doc_test_create_task", permission: "write", readOnly: false},
		{name: "api_doc_test_get_task", permission: "read", readOnly: true},
		{name: "api_doc_test_list_tasks", permission: "read", readOnly: true},
		{name: "api_doc_test_list_results", permission: "read", readOnly: true},
		{name: "api_doc_test_get_result", permission: "read", readOnly: true},
		{name: "api_doc_test_retest_task", permission: "write", readOnly: false},
	} {
		tool := findMCPToolForTest(t, test.name)
		if tool.Permission != test.permission {
			t.Fatalf("%s permission = %q, want %q", test.name, tool.Permission, test.permission)
		}
		if got := tool.Annotations["readOnlyHint"]; got != test.readOnly {
			t.Fatalf("%s readOnlyHint = %v, want %v", test.name, got, test.readOnly)
		}
		if tool.ModuleKey != "api_doc_test" {
			t.Fatalf("%s moduleKey = %q, want api_doc_test", test.name, tool.ModuleKey)
		}
	}
}
