package mcp

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/gin-gonic/gin"

	"hephaestus-backend/pkg/config"
)

//go:embed tools.json
var embeddedToolCatalog []byte

var (
	toolCatalogOnce        sync.Once
	toolCatalogDefinitions []mcpToolDefinition
	toolCatalogErr         error
)

func mcpCatalogTools() []mcpTool {
	definitions := mcpCatalogToolDefinitions()
	tools := make([]mcpTool, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, definition.Tool)
	}
	return tools
}

func mcpToolsForProfile(profile mcpServerProfile) []mcpTool {
	definitions := mcpToolDefinitionsForProfile(profile)
	tools := make([]mcpTool, 0, len(definitions))
	for _, definition := range definitions {
		tools = append(tools, definition.Tool)
	}
	return tools
}

func mcpToolDefinitionsForProfile(profile mcpServerProfile) []mcpToolDefinition {
	definitions := mcpCatalogToolDefinitions()
	filtered := make([]mcpToolDefinition, 0, len(definitions))
	for _, definition := range definitions {
		if profile.Key == mcpSpaceEngineProfile.Key && definition.Tool.ModuleKey != "space_engine" {
			continue
		}
		// The screenshot tool needs the live Wails webview; do not advertise it
		// on server-only deployments where the desktop host is absent.
		if definition.Tool.Name == desktopScreenshotToolName && !hasDesktopScreenshotProvider() {
			continue
		}
		// Opening a Repeater tab drives the live webview; server-only
		// deployments advertise the send tool but not the UI navigation.
		if definition.Tool.Name == repeaterOpenToolName && !hasDesktopUIActions() {
			continue
		}
		// Mini-program decompile reads local WeChat caches; only desktop mode
		// can serve it.
		if isMiniProgramTool(definition.Tool.Name) && config.GetRuntimeMode() != config.RuntimeModeDesktop {
			continue
		}
		filtered = append(filtered, definition)
	}
	return filtered
}

func mcpCatalogToolDefinitions() []mcpToolDefinition {
	toolCatalogOnce.Do(func() {
		toolCatalogDefinitions, toolCatalogErr = loadMCPToolDefinitions()
	})
	if toolCatalogErr != nil {
		panic(toolCatalogErr)
	}
	return toolCatalogDefinitions
}

func loadMCPToolDefinitions() ([]mcpToolDefinition, error) {
	var tools []mcpTool
	if err := json.Unmarshal(embeddedToolCatalog, &tools); err != nil {
		return nil, fmt.Errorf("load MCP tool catalog: %w", err)
	}

	handlers := map[string]mcpToolHandler{
		repeaterSendToolName: func(c *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallRepeaterSend(c, rawArgs)
		},
		repeaterOpenToolName: func(c *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallRepeaterOpen(c, rawArgs)
		},
		repeaterDeleteToolName: func(c *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallRepeaterDelete(c, rawArgs)
		},
		"desktop_screenshot": func(c *gin.Context, _ json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallDesktopScreenshot(c.Request.Context())
		},
		miniProgramListToolName: func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallMiniProgramList(rawArgs)
		},
		miniProgramDecompileToolName: func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallMiniProgramDecompile(rawArgs)
		},
		"space_engine_search": func(c *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpSpaceSearchArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallSpaceEngineSearch(c, args)
		},
		"space_engine_native_search": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpSpaceNativeSearchArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallSpaceEngineNativeSearch(args)
		},
		"space_engine_get_quota": func(_ *gin.Context, _ json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallSpaceEngineQuota()
		},
		"space_engine_get_config_status": func(_ *gin.Context, _ json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallSpaceEngineConfigStatus()
		},
		"webscan_create_task":                 mcpCreateScanTaskHandler(""),
		"attack_surface_create_webscan_task":  mcpCreateScanTaskHandler("webscan"),
		"attack_surface_create_portscan_task": mcpCreateScanTaskHandler("portscan"),
		"attack_surface_create_dirscan_task":  mcpCreateScanTaskHandler("dirscan"),
		"attack_surface_create_crack_task":    mcpCreateScanTaskHandler("crack"),
		"attack_surface_create_jsscan_task":   mcpCreateScanTaskHandler("jsscan"),
		"jwt_bruteforce": func(c *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpJWTBruteforceArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallJWTBruteforce(c.Request.Context(), args)
		},
		"jwt_list_dictionaries": func(_ *gin.Context, _ json.RawMessage) (mcpToolCallResult, error) {
			return mcpCallJWTListDictionaries()
		},
		"webscan_get_task": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpTaskIDArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallWebScanGetTask(args)
		},
		"webscan_list_vulnerabilities": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpWebScanVulnerabilityArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallWebScanListVulnerabilities(args)
		},
		"webscan_list_results": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpWebScanResultsArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallWebScanListResults(args)
		},
		"subdomain_create_task": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpSubdomainCreateTaskArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallSubdomainCreateTask(args)
		},
		"subdomain_get_task": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpTaskIDArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallSubdomainGetTask(args)
		},
		"subdomain_list_results": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpSubdomainResultsArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallSubdomainListResults(args)
		},
		"company_create_task": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpCompanyCreateTaskArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallCompanyCreateTask(args)
		},
		"company_get_task": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpTaskIDArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallCompanyGetTask(args)
		},
		"company_get_results": func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
			var args mcpTaskIDArgs
			if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
				return mcpToolCallResult{}, err
			}
			return mcpCallCompanyGetResults(args)
		},
		"api_doc_test_create_task":  mcpAPIDocTestCreateTask,
		"api_doc_test_get_task":     mcpAPIDocTestGetTask,
		"api_doc_test_list_tasks":   mcpAPIDocTestListTasks,
		"api_doc_test_list_results": mcpAPIDocTestListResults,
		"api_doc_test_get_result":   mcpAPIDocTestGetResult,
		"api_doc_test_retest_task":  mcpAPIDocTestRetestTask,
	}

	definitions := make([]mcpToolDefinition, 0, len(tools))
	for _, tool := range tools {
		handler, ok := handlers[tool.Name]
		if !ok {
			return nil, fmt.Errorf("missing MCP handler for tool %q", tool.Name)
		}
		definitions = append(definitions, mcpToolDefinition{
			Tool:    tool,
			Handler: handler,
		})
	}

	return definitions, nil
}

func mcpCreateScanTaskHandler(scanType string) mcpToolHandler {
	return func(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
		var args mcpWebScanCreateTaskArgs
		if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
			return mcpToolCallResult{}, err
		}
		if scanType != "" {
			args.ScanType = scanType
		}
		return mcpCallWebScanCreateTask(args)
	}
}
