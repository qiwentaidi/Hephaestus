package mcp

import (
	"encoding/json"

	"github.com/gin-gonic/gin"

	"hephaestus-backend/handlers/toolbox"
)

func mcpAPIDocTestCreateTask(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var input toolbox.APIDocTestTaskInput
	if err := decodeMCPToolArgs(rawArgs, &input); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.StartAPIDocTestTask(input)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}

func mcpAPIDocTestGetTask(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var args struct {
		TaskID string `json:"taskId"`
	}
	if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.GetAPIDocTestTask(args.TaskID)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}

func mcpAPIDocTestListTasks(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var query toolbox.APIDocTestTaskQuery
	if err := decodeMCPToolArgs(rawArgs, &query); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.ListAPIDocTestTasks(query)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}

func mcpAPIDocTestListResults(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var query toolbox.APIDocTestResultQuery
	if err := decodeMCPToolArgs(rawArgs, &query); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.ListAPIDocTestResults(query)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}

func mcpAPIDocTestGetResult(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var query toolbox.APIDocTestResultDetailQuery
	if err := decodeMCPToolArgs(rawArgs, &query); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.GetAPIDocTestResult(query)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}

func mcpAPIDocTestRetestTask(_ *gin.Context, rawArgs json.RawMessage) (mcpToolCallResult, error) {
	var args struct {
		TaskID string `json:"taskId"`
	}
	if err := decodeMCPToolArgs(rawArgs, &args); err != nil {
		return mcpToolCallResult{}, err
	}
	result, err := toolbox.RetestAPIDocTestTask(args.TaskID)
	if err != nil {
		return mcpToolCallResult{}, err
	}
	return newMCPToolResult(result), nil
}
