package configmigration

import (
	"context"
	"encoding/json"
	"fmt"

	"hephaestus-backend/lib/pentest/taskengine"
)

func exportWebSearch(ctx context.Context) (any, error) {
	runtime, err := taskengine.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取任务引擎失败: %w", err)
	}
	return toJSONValue(runtime.Engine.WebSearchMigrationSettings())
}

func decodeWebSearch(payload json.RawMessage) (taskengine.SearchInput, error) {
	var input taskengine.SearchInput
	if err := json.Unmarshal(payload, &input); err != nil {
		return input, fmt.Errorf("网络搜索配置格式无效: %w", err)
	}
	if input.Enabled == nil {
		return input, fmt.Errorf("网络搜索配置缺少 enabled")
	}
	return input, nil
}

func applyWebSearch(ctx context.Context, payload json.RawMessage) (ModuleResult, error) {
	input, err := decodeWebSearch(payload)
	if err != nil {
		return ModuleResult{}, err
	}
	runtime, err := taskengine.Get(ctx)
	if err != nil {
		return ModuleResult{}, fmt.Errorf("获取任务引擎失败: %w", err)
	}
	if err := runtime.Engine.UpdateWebSearchSettings(input); err != nil {
		return ModuleResult{}, err
	}
	return ModuleResult{Applied: 1}, nil
}
