package mcphandlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/pkg/capabilities"
	"hephaestus-backend/pkg/mcpclient"

	"github.com/gin-gonic/gin"
)

func TestAgentToolVisibilityByRole(t *testing.T) {
	oldRead, oldWrite := agentToolReadSetting, agentToolWriteSetting
	defer func() { agentToolReadSetting, agentToolWriteSetting = oldRead, oldWrite }()
	stored := map[string]any{
		agentToolVisibilityKey: map[string]any{
			"planner":    []string{"nuclei"},
			"worker":     []string{},
			"controller": []string{"external_mcp_demo_search"},
			"pentest":    []string{"Bash", "nuclei"},
		},
	}
	agentToolReadSetting = func(key string) (any, error) { return stored[key], nil }

	cases := []struct {
		role   string
		want   []string
		absent []string
	}{
		{"planner", []string{"nuclei"}, []string{"Bash"}},
		{"worker", nil, []string{"Bash", "add_intent"}},
		{"mainagent", []string{"external_mcp_demo_search"}, []string{"Bash"}},
		{"", []string{"Bash", "nuclei"}, nil},
	}
	for _, tc := range cases {
		disabled, restricted, err := AgentToolDisabled(tc.role)
		if err != nil || !restricted {
			t.Fatalf("role %q restricted=%v err=%v", tc.role, restricted, err)
		}
		for _, name := range tc.want {
			if !disabled[name] {
				t.Fatalf("role %q missing disabled %q: %v", tc.role, name, disabled)
			}
		}
		for _, name := range tc.absent {
			if disabled[name] {
				t.Fatalf("role %q unexpectedly disabled %q: %v", tc.role, name, disabled)
			}
		}
	}
}

func TestAgentToolVisibilityDefaultsApplyLeastPrivilege(t *testing.T) {
	oldRead, oldWrite := agentToolReadSetting, agentToolWriteSetting
	defer func() { agentToolReadSetting, agentToolWriteSetting = oldRead, oldWrite }()
	agentToolReadSetting = func(string) (any, error) { return nil, nil }

	planner, restricted, err := AgentToolDisabled("planner")
	if err != nil || !restricted || !planner["Bash"] {
		t.Fatalf("planner defaults: restricted=%v disabled=%v err=%v", restricted, planner, err)
	}
	worker, _, err := AgentToolDisabled("worker")
	if err != nil || worker["Bash"] {
		t.Fatalf("worker should keep exec: disabled=%v err=%v", worker, err)
	}
	if !worker["add_intent"] {
		t.Fatalf("worker default should hide planning tools: %v", worker)
	}
	pentest, _, err := AgentToolDisabled("")
	if err != nil {
		t.Fatalf("pentest defaults: %v", err)
	}
	// MCP is opt-in for every role, including the standalone pentest role.
	// Native tools remain allowed by default.
	catalog, err := agentToolCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range catalog {
		if tool.Source == "mcp" && !pentest[tool.Name] {
			t.Fatalf("pentest default should disable MCP tool %q", tool.Name)
		}
	}
	for _, name := range []string{"Bash", "nuclei"} {
		if pentest[name] {
			t.Fatalf("pentest default should keep %q: %v", name, pentest)
		}
	}
}

func TestAgentToolCatalogMatchesAICapabilityCatalog(t *testing.T) {
	tools, err := agentToolCatalog()
	if err != nil {
		t.Fatal(err)
	}
	base, err := aiCapabilityCatalog()
	if err != nil {
		t.Fatal(err)
	}
	visible := map[string]bool{}
	for _, tool := range tools {
		if tool.Source == "mcp" {
			continue
		}
		visible[tool.Name] = true
	}
	want := map[string]bool{}
	for _, item := range base {
		name, _ := item["name"].(string)
		want[name] = true
	}
	for name := range want {
		if !visible[name] {
			t.Fatalf("visibility catalog missing %q", name)
		}
	}
	for name := range visible {
		if !want[name] {
			t.Fatalf("visibility catalog has an extra tool %q", name)
		}
	}
}

// The per-role binding is the authorization source: a ticked tool is callable as
// long as it is enabled globally and available, and an unticked one is dropped
// even if the role had it before (ARTEX parity). There is no separate hard-coded
// role allowlist any more.
func TestRoleToolBindingIsTheAuthorizationSource(t *testing.T) {
	oldAgentRead, oldAgentWrite := agentToolReadSetting, agentToolWriteSetting
	oldExternalRead, oldExternalWrite := externalMCPReadSetting, externalMCPWriteSetting
	defer func() {
		agentToolReadSetting, agentToolWriteSetting = oldAgentRead, oldAgentWrite
		externalMCPReadSetting, externalMCPWriteSetting = oldExternalRead, oldExternalWrite
	}()
	server := mcpclient.Server{
		ID: "srv-first", Name: "First", Enabled: true,
		Tools: []mcpclient.Tool{{Name: "miniapp_get_info", Description: "info", InputSchema: map[string]any{"type": "object"}}},
	}
	alias := mcpclient.Alias(server.ID, "miniapp_get_info")
	state := map[string]any{
		externalMCPSettingKey:  []mcpclient.Server{server},
		aiToolsSettingKey:      map[string]bool{"nuclei": false},
		agentToolVisibilityKey: map[string][]string{"planner": {}, "worker": {}, "controller": {}, "pentest": {}},
	}
	read := func(key string) (any, error) { return state[key], nil }
	write := func(key string, value any) error { state[key] = value; return nil }
	agentToolReadSetting, agentToolWriteSetting = read, write
	externalMCPReadSetting, externalMCPWriteSetting = read, write

	worker := pentest.AgentLoopConfig{PromptRole: pentest.AgentRoleWorker}
	if err := RefreshPentestTools(&worker); err != nil {
		t.Fatal(err)
	}
	if !containsName(worker.ToolAllowlist, alias) {
		t.Fatalf("worker allowlist missing visible MCP tool %q: %v", alias, worker.ToolAllowlist)
	}
	if containsName(worker.ToolAllowlist, "nuclei") {
		t.Fatalf("globally disabled tool must not be granted: %v", worker.ToolAllowlist)
	}
	advertised := map[string]bool{}
	for _, schema := range pentest.BuildAgentToolSchemasForConfig(worker) {
		advertised[schema.Function.Name] = true
	}
	if !advertised[alias] {
		t.Fatal("worker model was not offered the visible MCP tool")
	}
	if advertised["nuclei"] {
		t.Fatal("globally disabled tool was still advertised")
	}

	// A planning role can be bound to execution/MCP tools too: the binding, not
	// the role, decides (ARTEX parity). This is what makes "ticked = usable" true
	// for every role.
	planner := pentest.AgentLoopConfig{PromptRole: pentest.AgentRolePlanner}
	if err := RefreshPentestTools(&planner); err != nil {
		t.Fatal(err)
	}
	if !containsName(planner.ToolAllowlist, alias) || !containsName(planner.ToolAllowlist, "Bash") {
		t.Fatalf("planner binding was not honored: %v", planner.ToolAllowlist)
	}

	// Unticking a tool for one role removes it from that role only.
	state[agentToolVisibilityKey] = map[string][]string{
		"planner": {alias, "Bash"}, "worker": {}, "controller": {}, "pentest": {},
	}
	planner = pentest.AgentLoopConfig{PromptRole: pentest.AgentRolePlanner}
	if err := RefreshPentestTools(&planner); err != nil {
		t.Fatal(err)
	}
	if containsName(planner.ToolAllowlist, alias) || containsName(planner.ToolAllowlist, "Bash") {
		t.Fatalf("hidden tools must stay hidden for the planner: %v", planner.ToolAllowlist)
	}
	if !containsName(worker.ToolAllowlist, alias) {
		t.Fatal("hiding a tool for one role changed another role")
	}
}

func TestRoleToolAllowlistStaysRestrictiveWhenEverythingIsHidden(t *testing.T) {
	oldAgentRead, oldAgentWrite := agentToolReadSetting, agentToolWriteSetting
	oldExternalRead := externalMCPReadSetting
	defer func() {
		agentToolReadSetting, agentToolWriteSetting = oldAgentRead, oldAgentWrite
		externalMCPReadSetting = oldExternalRead
	}()
	hidden := append(append([]string{}, pentest.DefaultPentestToolAllowlist()...), "Bash", "nuclei")
	state := map[string]any{
		agentToolVisibilityKey: map[string][]string{"planner": hidden, "worker": hidden, "controller": hidden, "pentest": hidden},
	}
	read := func(key string) (any, error) { return state[key], nil }
	write := func(key string, value any) error { state[key] = value; return nil }
	agentToolReadSetting, agentToolWriteSetting = read, write
	externalMCPReadSetting = read

	names := capabilities.RoleToolAllowlist(context.Background(), pentest.AgentRoleWorker)
	if len(names) != 1 || names[0] != capabilities.NoToolsSentinel {
		t.Fatalf("a fully hidden role must keep only the sentinel: %v", names)
	}
}

func containsName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

func TestScenarioCatalogIncludesExternalMCPForEveryScenario(t *testing.T) {
	oldAgentRead, oldAgentWrite := agentToolReadSetting, agentToolWriteSetting
	oldExternalRead, oldExternalWrite := externalMCPReadSetting, externalMCPWriteSetting
	defer func() {
		agentToolReadSetting, agentToolWriteSetting = oldAgentRead, oldAgentWrite
		externalMCPReadSetting, externalMCPWriteSetting = oldExternalRead, oldExternalWrite
	}()
	server := mcpclient.Server{
		ID: "srv-code", Name: "Code", Enabled: true,
		Tools: []mcpclient.Tool{{Name: "code_search", Description: "search source", InputSchema: map[string]any{"type": "object"}}},
	}
	alias := mcpclient.Alias(server.ID, "code_search")
	state := map[string]any{externalMCPSettingKey: []mcpclient.Server{server}}
	read := func(key string) (any, error) { return state[key], nil }
	write := func(key string, value any) error { state[key] = value; return nil }
	agentToolReadSetting, agentToolWriteSetting = read, write
	externalMCPReadSetting, externalMCPWriteSetting = read, write

	all, err := agentToolCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, scene := range []string{"pentest", "codeaudit", "apkaudit", "custom"} {
		var foundMCP, foundBash bool
		for _, tool := range scenarioToolCatalog(scene, all) {
			switch tool.Name {
			case alias:
				foundMCP = true
			case "Bash":
				foundBash = true
			}
		}
		if !foundMCP {
			t.Fatalf("%s scenario catalog missing external MCP tool %q", scene, alias)
		}
		if scene != "pentest" && foundBash {
			t.Fatalf("%s scenario catalog still exposes Bash", scene)
		}
	}

	// External MCP stays opt-in for the code-audit roles.
	agentToolCatalogMu.Lock()
	agentToolCatalogValue = nil
	agentToolCatalogMu.Unlock()
	defer func() {
		agentToolCatalogMu.Lock()
		agentToolCatalogValue = nil
		agentToolCatalogMu.Unlock()
	}()
	disabled, _, err := AgentToolDisabled("codeaudit_worker")
	if err != nil {
		t.Fatal(err)
	}
	if !disabled[alias] {
		t.Fatalf("code-audit worker default should hide external MCP tool %q: %v", alias, disabled)
	}
}

func TestScenarioToolVisibilityIsIndependent(t *testing.T) {
	oldRead, oldWrite := agentToolReadSetting, agentToolWriteSetting
	defer func() { agentToolReadSetting, agentToolWriteSetting = oldRead, oldWrite }()
	agentToolReadSetting = func(string) (any, error) {
		return map[string]any{
			"worker":          []string{"Bash"},
			"apkaudit_worker": []string{"add_intent"},
		}, nil
	}
	worker, _, err := AgentToolDisabled("worker")
	if err != nil || !worker["Bash"] || worker["add_intent"] {
		t.Fatalf("pentest worker policy leaked: %v %v", worker, err)
	}
	mobile, _, err := AgentToolDisabled("apkaudit_worker")
	if err != nil || mobile["Bash"] || !mobile["add_intent"] {
		t.Fatalf("mobile worker policy leaked: %v %v", mobile, err)
	}
}

func TestVisibilityResponseIncludesRoleDefaults(t *testing.T) {
	oldAgentRead, oldAgentWrite := agentToolReadSetting, agentToolWriteSetting
	oldExternalRead, oldExternalWrite := externalMCPReadSetting, externalMCPWriteSetting
	defer func() {
		agentToolReadSetting, agentToolWriteSetting = oldAgentRead, oldAgentWrite
		externalMCPReadSetting, externalMCPWriteSetting = oldExternalRead, oldExternalWrite
	}()
	server := mcpclient.Server{
		ID: "srv-defaults", Name: "Defaults", Enabled: true,
		Tools: []mcpclient.Tool{{Name: "code_search", Description: "search source", InputSchema: map[string]any{"type": "object"}}},
	}
	alias := mcpclient.Alias(server.ID, "code_search")
	state := map[string]any{externalMCPSettingKey: []mcpclient.Server{server}}
	read := func(key string) (any, error) { return state[key], nil }
	write := func(key string, value any) error { state[key] = value; return nil }
	agentToolReadSetting, agentToolWriteSetting = read, write
	externalMCPReadSetting, externalMCPWriteSetting = read, write

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/visibility", GetAgentToolVisibilityHandler)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/visibility?scenario=codeaudit", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Visibility map[string][]string `json:"visibility"`
			Defaults   map[string][]string `json:"defaults"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Success || len(response.Data.Defaults) != len(agentMCPRoles) {
		t.Fatalf("missing defaults: %s", recorder.Body.String())
	}
	for _, role := range agentMCPRoles {
		if _, ok := response.Data.Defaults[role]; !ok {
			t.Fatalf("defaults missing role %q", role)
		}
	}
	// External MCP is opt-in in the program defaults for every role, so the
	// default disabled list contains the alias.
	for _, role := range agentMCPRoles {
		if !containsName(response.Data.Defaults[role], alias) {
			t.Fatalf("%s defaults should hide external MCP tool %q", role, alias)
		}
	}
}
