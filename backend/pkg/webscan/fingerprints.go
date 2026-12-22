package webscan

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	rootfingers "github.com/qiwentaidi/fingers"
	fingerssdk "github.com/qiwentaidi/fingers/lib"

	"hephaestus-backend/pkg/config"
	"hephaestus-backend/pkg/logger"
)

const (
	// FingerprintFileName 是配置资源目录下的外置指纹文件名。
	FingerprintFileName    = "finger.yaml"
	builtinFingerprintName = "static/finger.yaml"
)

// 内置指纹仅作为首次启动时的初始副本和只读目录的回退来源，
// 正常运行和配置更新均以配置资源目录中的 finger.yaml 为准。
//
//go:embed static/finger.yaml
var builtinFingerprintFS embed.FS

// FingerprintFilePath 返回外置指纹文件路径。
// 默认位于 ~/.config/hephaestus/config/finger.yaml，同时兼容
// HEPHAESTUS_RESOURCE_DIR / HEPHAESTUS_CONFIG_DIR 与 Agent 的同级 config 布局。
func FingerprintFilePath() string {
	return filepath.Join(config.GetConfigResourceRoot(), FingerprintFileName)
}

// EnsureFingerprintFile 在首次运行时把内置指纹复制到外置指纹路径。
// 已存在的外置文件不会被覆盖，便于随配置包单独更新。
func EnsureFingerprintFile() (string, error) {
	path := FingerprintFilePath()
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	data, err := builtinFingerprintFS.ReadFile(builtinFingerprintName)
	if err != nil {
		return "", fmt.Errorf("读取内置指纹文件失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	// O_EXCL 避免并发首次加载或另一个进程同时写入时覆盖已有内容。
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// loadFingerprintData 优先读取外置指纹文件。文件缺失时从内置副本初始化；
// 若初始化失败（例如配置目录只读）则回退到内置指纹，保证服务仍可使用。
func loadFingerprintData() ([]byte, error) {
	path := FingerprintFilePath()
	data, err := os.ReadFile(path)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取指纹文件 %s 失败: %w", path, err)
	}

	if _, seedErr := EnsureFingerprintFile(); seedErr == nil {
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			return data, nil
		}
		return nil, fmt.Errorf("读取指纹文件 %s 失败: %w", path, readErr)
	} else {
		logger.Warning("[webscan] 初始化外置指纹文件 %s 失败，回退到内置指纹: %v", path, seedErr)
	}

	data, err = builtinFingerprintFS.ReadFile(builtinFingerprintName)
	if err != nil {
		return nil, fmt.Errorf("读取内置指纹文件失败: %w", err)
	}
	return data, nil
}

// FingerprintOption 在每次创建扫描引擎时读取当前外置指纹文件，
// 因此配置包更新 finger.yaml 后无需重启或升级二进制即可生效。
func FingerprintOption() (fingerssdk.FingersSDKOptions, error) {
	data, err := loadFingerprintData()
	if err != nil {
		return nil, err
	}
	return fingerssdk.WithFingerprintBytes(data), nil
}

// LoadFingerprints 读取当前外置指纹文件并解析为指纹实体。
func LoadFingerprints() ([]rootfingers.FingerEntity, error) {
	data, err := loadFingerprintData()
	if err != nil {
		return nil, err
	}
	return rootfingers.LoadFingerprintFromBytes(data)
}

// BuiltinFingerprintOption 保留旧调用名称；实际仍使用外置指纹文件，
// 新代码应优先使用 FingerprintOption。
func BuiltinFingerprintOption() fingerssdk.FingersSDKOptions {
	option, err := FingerprintOption()
	if err == nil {
		return option
	}
	logger.Warning("[webscan] 加载外置指纹文件失败，回退到内置指纹: %v", err)
	data, readErr := builtinFingerprintFS.ReadFile(builtinFingerprintName)
	if readErr != nil {
		return func(*fingerssdk.Options) error {
			return fmt.Errorf("读取内置指纹文件失败: %w", readErr)
		}
	}
	return fingerssdk.WithFingerprintBytes(data)
}

// LoadBuiltinFingerprints 保留旧调用名称；实际读取外置指纹文件。
func LoadBuiltinFingerprints() ([]rootfingers.FingerEntity, error) {
	return LoadFingerprints()
}
