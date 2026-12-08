// Package capabilities is the host-side registry shared by the standalone AI
// dialogue and the embedded ARTEX task engine. It exposes one entry per
// capability and keeps MCP/native tool details out of the runtimes: a new MCP
// server is configuration, not a code change in either runtime.
package capabilities

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/pkg/mcpclient"
	"hephaestus-backend/pkg/mcpscope"
	"hephaestus-backend/pkg/mcptools"
	"hephaestus-backend/pkg/toolpolicy"
)

// Runtime identifies the consumer that will present the tool to a model.
type Runtime string

const (
	RuntimeEngine     Runtime = "engine"
	RuntimeStandalone Runtime = "standalone"
)

// Kind identifies where the capability comes from.
type Kind string

const (
	KindNative Kind = "native"
	KindMCP    Kind = "mcp"
)

// ToolDisabled resolves the tool names hidden from a role. The second result is
// false when no per-role policy is configured (every tool visible). It is
// installed by the host MCP layer; nil keeps the default.
var ToolDisabled func(ctx context.Context, role string) (map[string]bool, bool, error)

// RoleTools, when installed by the host tool registry, returns the tools the
// visibility matrix grants to one role: global enablement (per-tool switch,
// external MCP server/tool state, runtime availability) intersected with that
// role's binding, i.e. the checkboxes on the agent tool visibility sheet. It is
// the single authorization source for the standalone agent loop; nil keeps the
// static fallback used by the CLI and package tests.
var RoleTools func(ctx context.Context, role string) ([]string, error)

// NoToolsSentinel keeps an intentionally empty role binding restrictive: the
// standalone kernel treats an empty allowlist as "no policy" and would otherwise
// allow every tool once the operator hides them all.
const NoToolsSentinel = "__no_enabled_capabilities__"

// NormalizeRole maps engine and standalone role names onto the four agent
// management roles. An empty role is the standalone dialogue.
func NormalizeRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "planner":
		return "planner"
	case "worker":
		return "worker"
	case "controller", "mainagent":
		return "controller"
	default:
		return "pentest"
	}
}

// DisabledTools returns the names a role must not see, or nil when the default
// (all tools visible) applies.
func DisabledTools(ctx context.Context, role string) map[string]bool {
	if ToolDisabled == nil {
		return nil
	}
	policyRole := strings.TrimSpace(toolpolicy.Key(ctx))
	if policyRole == "" {
		policyRole = NormalizeRole(role)
	}
	disabled, restricted, err := ToolDisabled(ctx, policyRole)
	if err != nil || !restricted {
		return nil
	}
	return disabled
}

// RoleToolAllowlist returns the tools one role may execute in the standalone
// agent loop. The role binding is authoritative: whatever the operator ticked
// for that role, provided the tool is enabled globally and available in this
// runtime. The result is never empty — NoToolsSentinel keeps the kernel's
// "empty allowlist means unrestricted" rule from widening a role whose operator
// hid every tool.
func RoleToolAllowlist(ctx context.Context, role string) []string {
	if RoleTools != nil {
		if names, err := RoleTools(ctx, role); err == nil {
			out := make([]string, 0, len(names)+1)
			out = append(out, NoToolsSentinel)
			return append(out, names...)
		}
	}
	// Host registry not wired (CLI, package tests): keep the historical default
	// set plus the MCP tools that are visibly enabled.
	names := append(pentest.DefaultPentestToolAllowlist(), visibleMCPToolNames(ctx, role)...)
	return append([]string{NoToolsSentinel}, names...)
}

// visibleMCPToolNames lists the aliases of enabled external MCP tools that the
// role's visibility policy does not hide. It is the dynamic half of the role
// tool allowlist.
func visibleMCPToolNames(ctx context.Context, role string) []string {
	servers, err := mcptools.LoadServers()
	if err != nil {
		return nil
	}
	disabled := DisabledTools(ctx, role)
	seen := make(map[string]bool, len(servers))
	out := make([]string, 0, len(servers))
	for _, server := range servers {
		if !mcpServerVisible(ctx, server) {
			continue
		}
		for _, tool := range server.Tools {
			if !server.ToolEnabled(tool.Name) {
				continue
			}
			alias := mcpclient.Alias(server.ID, tool.Name)
			if disabled[alias] || seen[alias] {
				continue
			}
			seen[alias] = true
			out = append(out, alias)
		}
	}
	sort.Strings(out)
	return out
}

// Host carries the execution context a capability needs. Missing fields are
// tolerated by capabilities that do not use them.
type Host struct {
	TaskID         int64
	AgentKey       string
	ConversationID string
	ProjectID      string
	WorkDir        string
	Store          *pentest.SQLStore
}

// Tool is one model-facing capability.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
	Kind        Kind
	ServerID    string
	ServerName  string
	RemoteName  string
	ReadOnly    bool
	Concurrent  bool
	Deferred    bool
	// Client is the per-run persistent MCP session. Nil falls back to the
	// one-shot mcpclient.Call path (standalone consumers and tests).
	Client *mcpclient.Client
}

// Native tools that the engine may use. The list is deliberately curated:
// platform scan/discovery and finding retest tools, without the standalone shell tools
// (Bash already covers execution in the engine) and without platform
// shell_open/shell_send (removed).
var engineNativeTools = map[string]bool{
	"retest_vulnerability":                         true,
	"record_vulnerability_retest":                  true,
	"subdomain_create_task":                        true,
	"subdomain_get_task":                           true,
	"subdomain_list_results":                       true,
	"space_engine_search":                          true,
	"waybackurls":                                  true,
	"attack_surface_create_webscan_task":           true,
	"attack_surface_create_portscan_task":          true,
	"attack_surface_create_dirscan_task":           true,
	"attack_surface_create_crack_task":             true,
	"attack_surface_create_jsscan_task":            true,
	"attack_surface_get_scan_task":                 true,
	"attack_surface_list_scan_results":             true,
	"attack_surface_read_reference":                true,
	"attack_surface_get_jsscan_overview":           true,
	"attack_surface_search_jsscan_operations":      true,
	"attack_surface_search_jsscan_resources":       true,
	"attack_surface_search_jsscan_vulnerabilities": true,
	"attack_surface_get_jsscan_evidence":           true,
	"attack_surface_export_jsscan_openapi":         true,
	"nuclei_list_templates":                        true,
	"nuclei_read_template":                         true,
	"nuclei":                                       true,
	"dns_lookup":                                   true,
}

// Tools returns the capabilities visible to one runtime role: the engine set
// filtered by the role's visibility binding. Roles differ only through that
// binding (and their own engine prompts), matching the tool page's per-agent
// checkboxes.
func Tools(ctx context.Context, runtime Runtime, agentKey string) []Tool {
	disabled := DisabledTools(ctx, agentKey)
	native := nativeTools(agentKey, disabled)
	mcp := mcpTools(ctx, agentKey, disabled)
	out := append(native, mcp...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OpenTools returns the tools for one agent run. Every visible MCP server is
// opened once and all of its tools share that persistent client; cleanup closes
// them. Tool names/descriptions/schemas come from the discovery cache, so this
// never calls tools/list. Per-server open failures skip only that server.
func OpenTools(ctx context.Context, runtime Runtime, agentKey string) ([]Tool, func(), error) {
	_ = runtime
	disabled := DisabledTools(ctx, agentKey)
	out := append([]Tool{}, nativeTools(agentKey, disabled)...)
	servers, err := mcptools.LoadServers()
	if err != nil {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out, func() {}, err
	}
	closers := make([]*mcpclient.Client, 0, len(servers))
	cleanup := func() {
		for _, client := range closers {
			_ = client.Close()
		}
	}
	for _, server := range servers {
		if !mcpServerVisible(ctx, server) {
			continue
		}
		visible := make([]mcpclient.Tool, 0, len(server.Tools))
		for _, remote := range server.Tools {
			if !server.ToolEnabled(remote.Name) {
				continue
			}
			if disabled[mcpclient.Alias(server.ID, remote.Name)] {
				continue
			}
			visible = append(visible, remote)
		}
		if len(visible) == 0 {
			continue
		}
		client, openErr := mcpclient.Open(ctx, server)
		if openErr != nil {
			continue
		}
		closers = append(closers, client)
		for _, remote := range visible {
			out = append(out, mcpTool(server, remote, client))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, cleanup, nil
}

func mcpTool(server mcpclient.Server, remote mcpclient.Tool, client *mcpclient.Client) Tool {
	return Tool{
		Name:        mcpclient.Alias(server.ID, remote.Name),
		Description: fmt.Sprintf("External MCP / %s / %s: %s", server.Name, remote.Name, remote.Description),
		Schema:      nonNilSchema(remote.InputSchema),
		Kind:        KindMCP,
		ServerID:    server.ID,
		ServerName:  server.Name,
		RemoteName:  remote.Name,
		Concurrent:  false,
		Client:      client,
	}
}

func nativeTools(agentKey string, disabled map[string]bool) []Tool {
	_ = agentKey
	schemas := mcptools.NativeSchemas()
	out := make([]Tool, 0, len(schemas))
	for _, schema := range schemas {
		name := strings.TrimSpace(schema.Function.Name)
		if name == "" || !engineNativeTools[name] {
			continue
		}
		if disabled[name] {
			continue
		}
		if err := mcptools.AuthorizeTool(name); err != nil {
			continue
		}
		out = append(out, Tool{
			Name:        name,
			Description: schema.Function.Description,
			Schema:      schema.Function.Parameters,
			Kind:        KindNative,
			ReadOnly:    nativeReadOnly(name),
			Concurrent:  nativeReadOnly(name),
		})
	}
	return out
}

func nativeReadOnly(name string) bool {
	switch name {
	case "retest_vulnerability", "subdomain_get_task", "subdomain_list_results", "attack_surface_get_scan_task",
		"attack_surface_read_reference",
		"attack_surface_list_scan_results", "attack_surface_get_jsscan_overview",
		"attack_surface_search_jsscan_operations", "attack_surface_search_jsscan_resources",
		"attack_surface_search_jsscan_vulnerabilities", "attack_surface_get_jsscan_evidence",
		"attack_surface_export_jsscan_openapi", "nuclei_list_templates", "nuclei_read_template",
		"dns_lookup":
		return true
	}
	return false
}

// mcpServerVisible applies the per-server scope: a "mobile" server (for example
// a jadx MCP) is only visible to the mobile-package review run.
func mcpServerVisible(ctx context.Context, server mcpclient.Server) bool {
	if !server.Enabled {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(server.Scope), "mobile") && !mcpscope.Mobile(ctx) {
		return false
	}
	return true
}

func mcpTools(ctx context.Context, agentKey string, disabled map[string]bool) []Tool {
	servers, err := mcptools.LoadServers()
	if err != nil {
		return nil
	}
	out := []Tool{}
	for _, server := range servers {
		if !mcpServerVisible(ctx, server) {
			continue
		}
		for _, remote := range server.Tools {
			if !server.ToolEnabled(remote.Name) {
				continue
			}
			name := mcpclient.Alias(server.ID, remote.Name)
			if disabled[name] {
				continue
			}
			out = append(out, Tool{
				Name:        name,
				Description: fmt.Sprintf("External MCP / %s / %s: %s", server.Name, remote.Name, remote.Description),
				Schema:      nonNilSchema(remote.InputSchema),
				Kind:        KindMCP,
				ServerID:    server.ID,
				ServerName:  server.Name,
				RemoteName:  remote.Name,
				Concurrent:  false,
			})
		}
	}
	return out
}

func nonNilSchema(schema map[string]any) map[string]any {
	if len(schema) == 0 {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return schema
}

// Call executes one capability. MCP services are re-read on every call so a
// disabled server or tool takes effect immediately in running tasks.
func Call(ctx context.Context, host Host, tool Tool, args map[string]any) (any, error) {
	switch tool.Kind {
	case KindMCP:
		if tool.Client != nil {
			return tool.Client.Call(ctx, tool.RemoteName, args)
		}
		return callMCP(ctx, tool, args)
	case KindNative:
		return callNative(ctx, host, tool, args)
	default:
		return nil, fmt.Errorf("unsupported capability kind %q", tool.Kind)
	}
}

// callMCPServer is a seam for tests; production always uses mcpclient.Call.
var callMCPServer = mcpclient.Call

func callMCP(ctx context.Context, tool Tool, args map[string]any) (any, error) {
	servers, err := mcptools.LoadServers()
	if err != nil {
		return nil, err
	}
	for _, server := range servers {
		if !server.Enabled || server.ID != tool.ServerID {
			continue
		}
		for _, remote := range server.Tools {
			if remote.Name != tool.RemoteName || !server.ToolEnabled(remote.Name) {
				continue
			}
			return callMCPServer(ctx, server, remote.Name, args)
		}
		return nil, fmt.Errorf("MCP tool %s/%s is disabled or unavailable", tool.ServerName, tool.RemoteName)
	}
	return nil, fmt.Errorf("MCP server %s is disabled or unavailable", tool.ServerName)
}

func callNative(ctx context.Context, host Host, tool Tool, args map[string]any) (any, error) {
	if err := mcptools.AuthorizeTool(tool.Name); err != nil {
		return nil, err
	}
	cfg := pentest.AgentLoopConfig{
		WorkDir:      host.WorkDir,
		Store:        host.Store,
		Conversation: pentest.Conversation{ID: host.ConversationID, ProjectID: host.ProjectID, Mode: pentest.SoloPentestMode},
		Project:      pentest.Project{ID: host.ProjectID},
	}
	if host.Store != nil {
		if host.ProjectID != "" {
			if project, err := host.Store.GetProject(ctx, host.ProjectID); err == nil {
				cfg.Project = project
			}
		}
		if host.ConversationID != "" {
			if conversation, err := host.Store.GetConversation(ctx, host.ConversationID); err == nil {
				cfg.Conversation = conversation
			}
		}
	}
	call := pentest.AgentToolCall{
		Type:     "function",
		Function: pentest.AgentFunctionCall{Name: tool.Name, Arguments: args},
	}
	out, _, err := mcptools.RunNative(ctx, cfg, call)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EncodeResult converts an arbitrary tool result into text for the engine's
// actool.Result and for standalone observations.
func EncodeResult(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(raw)
	}
}
