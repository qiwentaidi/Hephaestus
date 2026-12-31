package mcphandlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine/agent"
	"hephaestus-backend/pkg/capabilities"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/mcpclient"
	"hephaestus-backend/pkg/mcptools"
	"hephaestus-backend/pkg/toolruntime"

	"github.com/gin-gonic/gin"
)

// agentToolVisibilityKey stores role -> disabled tool names. A missing key means
// every tool is visible to every role (the default policy). Disabled lists are
// used instead of allowlists so newly added tools stay visible by default.
const agentToolVisibilityKey = "ai.agent_tool_visibility"

// agentMCPVisibilityKey is the previous server-level setting. It is read once
// for migration when no tool-level policy exists yet.
const agentMCPVisibilityKey = "ai.agent_mcp_visibility"

var agentMCPRoles = []string{
	"planner", "worker", "controller", "pentest",
	"codeaudit_planner", "codeaudit_worker", "codeaudit_mainagent",
	"apkaudit_planner", "apkaudit_worker", "apkaudit_mainagent",
}

// visibilityKey preserves the scenario-prefixed agent keys while keeping the
// legacy aliases stable. The stored map is keyed by this value, so pentest,
// code-audit and mobile each own an independent tool set.
func visibilityKey(role string) string {
	trimmed := strings.ToLower(strings.TrimSpace(role))
	switch trimmed {
	case "":
		return "pentest"
	case "controller", "mainagent":
		return "controller"
	}
	return trimmed
}

// baseVisibilityRole maps a scenario key back to the operational role used for
// the least-privilege defaults.
func baseVisibilityRole(key string) string {
	switch {
	case strings.HasSuffix(key, "_planner"):
		return "planner"
	case strings.HasSuffix(key, "_worker"):
		return "worker"
	case strings.HasSuffix(key, "_mainagent"):
		return "controller"
	}
	return key
}

var agentToolReadSetting = database.GetSetting
var agentToolWriteSetting = database.SetSetting

func init() {
	capabilities.ToolDisabled = func(_ context.Context, role string) (map[string]bool, bool, error) {
		return AgentToolDisabled(role)
	}
	// The per-role binding (the checkboxes on the visibility sheet) is the
	// authorization source for the standalone agent loop: a tool bound to a role
	// is callable once it is enabled globally and available in this runtime.
	capabilities.RoleTools = func(ctx context.Context, role string) ([]string, error) {
		return enabledVisibleToolNames(ctx, role)
	}
}

type agentTool struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Enabled     bool   `json:"enabled"`
	// Available mirrors the runtime feature gate (background tasks / interactive
	// shell). A tool that is enabled but unavailable in this build cannot be
	// granted, so the sheet renders it disabled instead of letting the operator
	// tick a binding that would never take effect.
	Available  bool   `json:"available"`
	ServerID   string `json:"serverId,omitempty"`
	ServerName string `json:"serverName,omitempty"`
}

func loadAgentToolVisibility() (map[string][]string, error) {
	raw, err := agentToolReadSetting(agentToolVisibilityKey)
	if err != nil || raw == nil {
		return nil, err
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	visibility := map[string][]string{}
	if err = json.Unmarshal(data, &visibility); err != nil {
		return nil, err
	}
	changed := false
	for role, names := range visibility {
		migrated, update := toolruntime.MigrateDisabled(names)
		if update {
			visibility[role] = migrated
			changed = true
		}
	}
	if changed {
		if err := agentToolWriteSetting(agentToolVisibilityKey, visibility); err != nil {
			return nil, err
		}
	}
	return visibility, nil
}

func loadLegacyMCPVisibility() (map[string][]string, error) {
	raw, err := agentToolReadSetting(agentMCPVisibilityKey)
	if err != nil || raw == nil {
		return nil, err
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	visibility := map[string][]string{}
	if err = json.Unmarshal(data, &visibility); err != nil {
		return nil, err
	}
	return visibility, nil
}

// AgentToolDisabled returns the tools hidden from one role. The boolean is
// always true: an empty or missing role policy materializes the least-privilege
// default policy, so callers never fall back to "everything visible".
var agentToolCatalogMu sync.Mutex
var agentToolCatalogAt time.Time
var agentToolCatalogValue []agentTool

func agentToolCatalogCached() ([]agentTool, error) {
	agentToolCatalogMu.Lock()
	defer agentToolCatalogMu.Unlock()
	if agentToolCatalogValue != nil && time.Since(agentToolCatalogAt) < 30*time.Second {
		return agentToolCatalogValue, nil
	}
	tools, err := agentToolCatalog()
	if err != nil {
		return nil, err
	}
	agentToolCatalogValue = tools
	agentToolCatalogAt = time.Now()
	return tools, nil
}

func AgentToolDisabled(role string) (map[string]bool, bool, error) {
	key := visibilityKey(role)
	base := baseVisibilityRole(key)
	visibility, err := loadAgentToolVisibility()
	if err != nil {
		return nil, false, err
	}
	if visibility != nil {
		if names, ok := visibility[key]; ok {
			return nameSet(names), true, nil
		}
	}
	tools, err := agentToolCatalogCached()
	if err != nil {
		return nil, false, err
	}
	disabled := defaultAgentToolDisabled(base, tools)
	if legacy, legacyErr := loadLegacyMCPVisibility(); legacyErr == nil && legacy != nil {
		if _, ok := legacy[base]; ok {
			legacyDisabled, _, err := AgentToolDisabledForLegacy(base, legacy, tools)
			if err != nil {
				return nil, false, err
			}
			disabled = append(disabled, legacyDisabled...)
		}
	}
	return nameSet(disabled), true, nil
}

func nameSet(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

// enabledVisibleToolNames is the single authorization source for the standalone
// agent loop. A tool is granted to a role when all of the following hold:
//   - it is enabled globally (AI capability switch for built-ins, server + tool
//     switches for external MCP);
//   - it is available in this runtime (background tasks / interactive shell);
//   - the role's binding does not hide it (the per-role checkboxes).
//
// The code-seeded binding (defaultRoleBinding) keeps the historical
// least-privilege defaults, so an upgrade does not silently widen a role; after
// that only the operator's binding decides.
func enabledVisibleToolNames(ctx context.Context, role string) ([]string, error) {
	disabled, _, err := AgentToolDisabled(role)
	if err != nil {
		// A settings read failure must not silently freeze a role's toolset:
		// keep the global enablement half and treat the binding as open, matching
		// DisabledTools' own degrade-to-unrestricted behaviour.
		disabled = map[string]bool{}
	}
	preferences, err := loadAIToolPreferences()
	if err != nil {
		return nil, err
	}
	allowed := nameSet(pentest.DefaultPentestToolAllowlist())
	for name, enabled := range preferences {
		if enabled {
			allowed[name] = true
			continue
		}
		delete(allowed, name)
	}
	// The AI capability page keeps the command carriers behind the Bash switch.
	if !allowed["Bash"] {
		for _, name := range []string{"Monitor", "shell_open", "shell_send"} {
			delete(allowed, name)
		}
	}
	for name := range disabled {
		delete(allowed, name)
	}
	for name := range allowed {
		if !toolruntime.Available(name) {
			delete(allowed, name)
		}
	}
	// External MCP tools are bound per role exactly like built-ins. Server and
	// per-tool switches are the global half of the decision.
	servers, err := mcptools.LoadServers()
	if err != nil && !errors.Is(err, mcptools.ErrNotConfigured) {
		return nil, err
	}
	for _, server := range servers {
		if !server.Enabled {
			continue
		}
		for _, tool := range server.Tools {
			if !server.ToolEnabled(tool.Name) {
				continue
			}
			alias := mcpclient.Alias(server.ID, tool.Name)
			if disabled[alias] {
				continue
			}
			allowed[alias] = true
		}
	}
	names := make([]string, 0, len(allowed))
	for name := range allowed {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// planningOnlyTools belong to planning, steering, or goal management. Workers
// should execute assigned intent, not create new directions. The engine's own
// base tools reuse these names, so treating them as role-boundary defaults keeps
// the engine's planner/worker sets intact until an operator re-binds them.
var planningOnlyTools = map[string]bool{
	"add_intent": true, "update_intent": true, "get_exploration_graph": true,
	"expand_digest": true, "update_exploration_goal": true, "update_goal_progress": true,
	"delegate_tasks": true, "set_goals": true, "set_constraints": true,
	"steer_work": true, "kill_work": true, "add_hint": true,
	"block_plan": true, "finish_plan": true, "get_plan_status": true,
	"add_plan_directive": true, "archive_plan_directive": true, "steer_plan_item": true,
	"cancel_plan_item": true, "resume_plan_run": true,
}

func isExecutionTool(name string) bool {
	switch name {
	case "Bash", "Monitor", "shell_open", "shell_send", "execute-python-script", "install-python-package",
		"space_engine_search", "waybackurls", "http-framework-test", "dns_lookup",
		"subdomain_create_task", "nuclei", "retest_vulnerability",
		"record_vulnerability_retest":
		return true
	}
	if strings.HasPrefix(name, "attack_surface_create_") {
		return true
	}
	if name == "api_doc_test_create_task" || name == "api_doc_test_retest_task" {
		return true
	}
	return strings.HasPrefix(name, "jwt_")
}

// defaultRoleAllows is the code-seeded binding a role starts from — the
// equivalent of ARTEX's built-in tool seeding. It applies only until an operator
// saves the visibility sheet; afterwards the stored binding is authoritative and
// can add or drop any tool the runtime can host.
func defaultRoleAllows(role string, tool agentTool) bool {
	// External MCP stays opt-in for every role: enabling a server must never
	// silently widen every agent's toolset.
	if tool.Source == "mcp" {
		return false
	}
	switch capabilities.NormalizeRole(baseVisibilityRole(visibilityKey(role))) {
	case "pentest":
		return true
	case "worker":
		return !planningOnlyTools[tool.Name]
	case "planner", "controller":
		if tool.Source != "platform" {
			return false
		}
		return !isExecutionTool(tool.Name)
	default:
		return true
	}
}

func defaultAgentToolDisabled(role string, tools []agentTool) []string {
	disabled := make([]string, 0, len(tools))
	for _, tool := range tools {
		if !defaultRoleAllows(role, tool) {
			disabled = append(disabled, tool.Name)
		}
	}
	return disabled
}

// scenarioToolCatalog narrows the global catalog to what one scenario can
// actually inject. The runtime already removes shell/network/write tools from
// static scenarios; the sheet must show the same surface instead of inviting
// the operator to bind tools that will never be used.
func scenarioToolCatalog(scenario string, tools []agentTool) []agentTool {
	scene := strings.ToLower(strings.TrimSpace(scenario))
	if scene == "" || scene == "pentest" {
		return tools
	}
	out := make([]agentTool, 0, len(tools))
	seen := map[string]bool{}
	staticNames := map[string]bool{}
	for _, tool := range staticScenarioTools(scene) {
		staticNames[tool.Name] = true
	}
	for _, tool := range tools {
		// External MCP tools are operator-configured and scenario-agnostic: every
		// scenario may list and bind them. Built-in tools remain governed by the
		// scenario's own static surface below.
		if tool.Source != "mcp" && (agent.StaticToolDenied(tool.Name) || staticNames[tool.Name]) {
			// The static surface re-creates its file tools as always-enabled
			// entries; the global catalog's enablement does not apply to them.
			continue
		}
		out = append(out, tool)
		seen[tool.Name] = true
	}
	for _, tool := range staticScenarioTools(scene) {
		if seen[tool.Name] {
			continue
		}
		out = append(out, tool)
		seen[tool.Name] = true
	}
	return out
}

func staticScenarioTools(scenario string) []agentTool {
	tools := []agentTool{
		{Name: "Read", Title: "Read", Description: "读取任务材料中的文本文件，只读。", Source: "platform", Enabled: true, Available: true},
		{Name: "LS", Title: "LS", Description: "列出任务材料目录，只读。", Source: "platform", Enabled: true, Available: true},
		{Name: "Glob", Title: "Glob", Description: "按模式查找任务材料中的文件，只读。", Source: "platform", Enabled: true, Available: true},
		{Name: "Grep", Title: "Grep", Description: "在任务材料中搜索文本，只读。", Source: "platform", Enabled: true, Available: true},
	}
	if scenario == "apkaudit" {
		tools = append(tools,
			agentTool{Name: "ReadPlist", Title: "ReadPlist", Description: "读取任务材料中的二进制或 XML plist 并返回 JSON。", Source: "platform", Enabled: true, Available: true},
			agentTool{Name: "ReadStrings", Title: "ReadStrings", Description: "从 dex、arsc、so、iOS 可执行文件等二进制中提取字符串。", Source: "platform", Enabled: true, Available: true},
		)
	}
	return tools
}

func scenarioForVisibilityRole(role string) string {
	switch {
	case strings.HasPrefix(role, "codeaudit_"):
		return "codeaudit"
	case strings.HasPrefix(role, "apkaudit_"):
		return "apkaudit"
	}
	return "pentest"
}

func agentToolCatalog() ([]agentTool, error) {
	catalog, err := pentest.LoadSystemTools("")
	if err != nil {
		return nil, err
	}
	servers, err := mcptools.LoadServers()
	if err != nil && err != mcptools.ErrNotConfigured {
		return nil, err
	}
	preferences, err := loadAIToolPreferences()
	if err != nil {
		preferences = map[string]bool{}
	}
	defaults := nameSet(pentest.DefaultPentestToolAllowlist())
	globallyEnabled := func(name string) bool {
		if enabled, ok := preferences[name]; ok {
			return enabled
		}
		return defaults[name]
	}
	seen := map[string]bool{}
	items := []agentTool{}
	add := func(tool agentTool) {
		if tool.Name == "" || seen[tool.Name] {
			return
		}
		seen[tool.Name] = true
		tool.Available = toolruntime.Available(tool.Name)
		items = append(items, tool)
	}
	// JSScan tools are ordinary platform capabilities: they appear in the
	// global visibility matrix and the per-role binding decides who can call
	// them, exactly like every other native tool.
	for _, schema := range mcptools.NativeSchemas() {
		name := strings.TrimSpace(schema.Function.Name)
		add(agentTool{Name: name, Title: name, Description: schema.Function.Description, Source: "platform", Enabled: globallyEnabled(name)})
	}
	for _, schema := range pentest.BlackboardToolSchemas() {
		name := strings.TrimSpace(schema.Function.Name)
		add(agentTool{Name: name, Title: name, Description: schema.Function.Description, Source: "platform", Enabled: globallyEnabled(name)})
	}
	if schema := pentest.ToolOutputSchema(); schema.Function.Name != "" {
		add(agentTool{Name: schema.Function.Name, Title: schema.Function.Name, Description: schema.Function.Description, Source: "platform", Enabled: globallyEnabled(schema.Function.Name)})
	}
	for _, tool := range catalog.ListTools() {
		if tool.Name == "exec" {
			continue
		}
		add(agentTool{Name: tool.Name, Title: tool.Name, Description: mcptools.FirstNonEmpty(tool.ShortDescription, mcptools.FirstLine(tool.Description)), Source: "system", Enabled: globallyEnabled(tool.Name)})
	}
	for _, schema := range pentest.NormaToolSchemas() {
		name := schema.Function.Name
		add(agentTool{Name: name, Title: name, Description: schema.Function.Description, Source: "system", Enabled: globallyEnabled(name)})
	}
	for _, server := range servers {
		for _, tool := range server.Tools {
			name := mcpclient.Alias(server.ID, tool.Name)
			add(agentTool{
				Name: name, Title: server.Name + " / " + tool.Name,
				Description: tool.Description, Source: "mcp",
				Enabled:  server.Enabled && server.ToolEnabled(tool.Name),
				ServerID: server.ID, ServerName: server.Name,
			})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Source != items[j].Source {
			return sourceRank(items[i].Source) < sourceRank(items[j].Source)
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func sourceRank(source string) int {
	switch source {
	case "platform":
		return 0
	case "system":
		return 1
	default:
		return 2
	}
}

func GetAgentToolVisibilityHandler(c *gin.Context) {
	allTools, err := agentToolCatalog()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	scenario := strings.ToLower(strings.TrimSpace(c.Query("scenario")))
	tools := scenarioToolCatalog(scenario, allTools)
	visibility, err := loadAgentToolVisibility()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	if visibility == nil {
		visibility = map[string][]string{}
	}
	legacy, err := loadLegacyMCPVisibility()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	known := map[string]bool{}
	for _, tool := range allTools {
		known[tool.Name] = true
	}
	defaults := gin.H{}
	for _, role := range agentMCPRoles {
		roleTools := scenarioToolCatalog(scenarioForVisibilityRole(role), allTools)
		defaultNames, err := agentRoleDefaults(role, roleTools, legacy)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
			return
		}
		defaults[role] = defaultNames
		names, ok := visibility[role]
		if !ok {
			names = defaultNames
		}
		valid := make([]string, 0, len(names))
		for _, name := range dedupeStrings(names) {
			if known[name] {
				valid = append(valid, name)
			}
		}
		visibility[role] = valid
	}
	scenarios := gin.H{}
	for _, scene := range []string{"pentest", "codeaudit", "apkaudit"} {
		scenarios[scene] = scenarioToolCatalog(scene, allTools)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"roles": agentMCPRoles, "tools": tools, "scenarios": scenarios, "visibility": visibility, "defaults": defaults,
	}})
}

// agentRoleDefaults computes the seed binding a role falls back to when the
// operator has not saved an explicit tool policy: least-privilege defaults plus
// the migrated legacy server-level MCP selection.
func agentRoleDefaults(role string, roleTools []agentTool, legacy map[string][]string) ([]string, error) {
	base := baseVisibilityRole(role)
	names := defaultAgentToolDisabled(base, roleTools)
	if legacy != nil {
		if _, exists := legacy[base]; exists {
			extra, _, err := AgentToolDisabledForLegacy(base, legacy, roleTools)
			if err != nil {
				return nil, err
			}
			names = append(names, extra...)
		}
	}
	return dedupeStrings(names), nil
}

func AgentToolDisabledForLegacy(role string, legacy map[string][]string, tools []agentTool) ([]string, bool, error) {
	allowed := nameSet(legacy[role])
	disabled := []string{}
	for _, tool := range tools {
		if tool.Source == "mcp" && !allowed[tool.ServerID] {
			disabled = append(disabled, tool.Name)
		}
	}
	return disabled, true, nil
}

func SetAgentToolVisibilityHandler(c *gin.Context) {
	var req struct {
		Visibility map[string][]string `json:"visibility"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	tools, err := agentToolCatalog()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	known := map[string]bool{}
	for _, tool := range tools {
		known[tool.Name] = true
	}
	next := map[string][]string{}
	for _, role := range agentMCPRoles {
		names, ok := req.Visibility[role]
		if !ok {
			continue
		}
		valid := make([]string, 0, len(names))
		for _, name := range dedupeStrings(names) {
			if !known[name] {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "unknown tool " + name})
				return
			}
			valid = append(valid, name)
		}
		next[role] = valid
	}
	for role := range req.Visibility {
		if !isAgentMCPRole(role) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "unknown role " + role})
			return
		}
	}
	if err := agentToolWriteSetting(agentToolVisibilityKey, next); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"roles": agentMCPRoles, "visibility": next}})
}

func isAgentMCPRole(role string) bool {
	for _, known := range agentMCPRoles {
		if role == known {
			return true
		}
	}
	return false
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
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
