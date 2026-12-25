package ai

import (
	"fmt"
	"strings"

	"hephaestus-backend/handlers/toolbox"
	"hephaestus-backend/lib/pentest"
)

func pentestAPIDocTestToolSchemas() []pentest.AgentToolSchema {
	return []pentest.AgentToolSchema{
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_create_task",
				Description: "为已授权的接口文档创建并后台执行接口测试任务。sourceUrl 是文档地址（OpenAPI/Swagger/WSDL/GraphQL/普通文本），任务会解析文档并逐接口发起真实 HTTP 请求。返回 taskId；用 api_doc_test_get_task 查询进度，完成后用 api_doc_test_list_results 分页读取结果，再用 api_doc_test_get_result 查看单条证据。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"sourceUrl":      map[string]any{"type": "string", "description": "已授权的接口文档 URL。"},
					"baseUrl":        map[string]any{"type": "string", "description": "可选，接口根地址；省略时从文档推断。"},
					"documentType":   map[string]any{"type": "string", "enum": []string{"auto", "openapi", "swagger", "wsdl", "graphql", "text"}, "default": "auto", "description": "文档类型，默认自动识别。"},
					"headers":        map[string]any{"type": "object", "description": "可选，测试请求使用的请求头对象，例如 Authorization、Cookie。"},
					"timeoutSeconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 30, "default": 10, "description": "单个接口请求的超时秒数，最大 30。"},
				}, "sourceUrl"),
			},
		},
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_get_task",
				Description: "查询接口文档测试任务的状态、进度、接口数和错误信息；只读。任务尚未完成时等待后重试此工具，完成后用 api_doc_test_list_results 读取结果。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"taskId": map[string]any{"type": "string", "description": "接口文档测试任务 ID。"},
				}, "taskId"),
			},
		},
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_list_tasks",
				Description: "分页列出接口文档测试任务，可按任务名称、文档 URL 关键词和状态筛选；只读。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"search":   map[string]any{"type": "string", "description": "可选，任务名称或文档 URL 关键词。"},
					"status":   map[string]any{"type": "string", "enum": []string{"pending", "running", "completed", "failed", "cancelled"}, "description": "可选，按任务状态筛选。"},
					"page":     map[string]any{"type": "integer", "minimum": 1, "default": 1},
					"pageSize": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
				}),
			},
		},
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_list_results",
				Description: "按 taskId 分页读取接口文档测试结果摘要（URL、方法、状态码、响应长度、耗时、标签、错误）。不包含完整请求或响应正文；读取单条证据请用 api_doc_test_get_result。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"taskId":     map[string]any{"type": "string", "description": "接口文档测试任务 ID。"},
					"search":     map[string]any{"type": "string", "description": "可选，接口 URL 或摘要关键词。"},
					"method":     map[string]any{"type": "string", "description": "可选，按 HTTP 请求方法筛选。"},
					"statusCode": map[string]any{"type": "integer", "minimum": 1, "description": "可选，按 HTTP 响应状态码筛选。"},
					"page":       map[string]any{"type": "integer", "minimum": 1, "default": 1},
					"pageSize":   map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
				}, "taskId"),
			},
		},
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_get_result",
				Description: "读取单条接口文档测试结果的请求/响应头与正文片段。正文按 Unicode 字符分段，使用返回的 bodyNextOffset 继续；field 省略时读取 response。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"taskId":   map[string]any{"type": "string", "description": "接口文档测试任务 ID。"},
					"resultId": map[string]any{"type": "string", "description": "api_doc_test_list_results 返回的结果 ID。"},
					"field":    map[string]any{"type": "string", "enum": []string{"request", "response"}, "default": "response", "description": "要读取正文的请求或响应字段；省略时读取响应体。"},
					"offset":   map[string]any{"type": "integer", "minimum": 0, "description": "正文字符偏移，默认 0；按上次返回的 bodyNextOffset 继续。"},
					"length":   map[string]any{"type": "integer", "minimum": 1, "maximum": 16000, "default": 8000, "description": "本次读取的最大字符数，默认 8000，最大 16000。"},
				}, "taskId", "resultId"),
			},
		},
		{
			Type: "function",
			Function: pentest.AgentToolFunction{
				Name:        "api_doc_test_retest_task",
				Description: "重新执行已有的接口文档测试任务，沿用其文档 URL、baseUrl、文档类型和请求头。正在运行的任务不会被重复提交。",
				Parameters: pentestNativeObjectSchema(map[string]any{
					"taskId": map[string]any{"type": "string", "description": "接口文档测试任务 ID。"},
				}, "taskId"),
			},
		},
	}
}

func runPentestAPIDocTestTool(call pentest.AgentToolCall) (any, bool, error) {
	name := strings.TrimSpace(call.Function.Name)
	switch name {
	case "api_doc_test_create_task":
		var input toolbox.APIDocTestTaskInput
		if err := decodePentestToolArgs(call.Function.Arguments, &input); err != nil {
			return nil, true, fmt.Errorf("解析接口文档测试参数失败: %w", err)
		}
		result, err := toolbox.StartAPIDocTestTask(input)
		return result, true, err
	case "api_doc_test_get_task":
		var args struct {
			TaskID string `json:"taskId"`
		}
		if err := decodePentestToolArgs(call.Function.Arguments, &args); err != nil {
			return nil, true, err
		}
		result, err := toolbox.GetAPIDocTestTask(args.TaskID)
		return result, true, err
	case "api_doc_test_list_tasks":
		var query toolbox.APIDocTestTaskQuery
		if err := decodePentestToolArgs(call.Function.Arguments, &query); err != nil {
			return nil, true, err
		}
		result, err := toolbox.ListAPIDocTestTasks(query)
		return result, true, err
	case "api_doc_test_list_results":
		var query toolbox.APIDocTestResultQuery
		if err := decodePentestToolArgs(call.Function.Arguments, &query); err != nil {
			return nil, true, err
		}
		result, err := toolbox.ListAPIDocTestResults(query)
		return result, true, err
	case "api_doc_test_get_result":
		var query toolbox.APIDocTestResultDetailQuery
		if err := decodePentestToolArgs(call.Function.Arguments, &query); err != nil {
			return nil, true, err
		}
		result, err := toolbox.GetAPIDocTestResult(query)
		return result, true, err
	case "api_doc_test_retest_task":
		var args struct {
			TaskID string `json:"taskId"`
		}
		if err := decodePentestToolArgs(call.Function.Arguments, &args); err != nil {
			return nil, true, err
		}
		result, err := toolbox.RetestAPIDocTestTask(args.TaskID)
		return result, true, err
	default:
		return nil, false, nil
	}
}
