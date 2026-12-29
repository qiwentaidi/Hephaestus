package admin

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/execution"
	"hephaestus-backend/pkg/toolruntime"
)

type executionConfigRequest struct {
	ModeOnly      bool   `json:"modeOnly"`
	Mode          string `json:"mode"`
	ExecutorURL   string `json:"executorUrl"`
	ExecutorAuth  string `json:"executorAuth"`
	ExecutorToken string `json:"executorToken"`
}

type executionConfigResponse struct {
	Mode            string `json:"mode"`
	EffectiveMode   string `json:"effectiveMode"`
	ModeSource      string `json:"modeSource"`
	ExecutorURL     string `json:"executorUrl"`
	ExecutorAuth    string `json:"executorAuth"`
	TokenConfigured bool   `json:"tokenConfigured"`
	EndpointSource  string `json:"endpointSource"`
	EnvOverride     bool   `json:"envOverride"`
}

func executionConfigView() executionConfigResponse {
	effective := execution.EffectiveSettings()
	return executionConfigResponse{
		Mode:            string(effective.Mode),
		EffectiveMode:   string(effective.EffectiveMode),
		ModeSource:      effective.ModeSource,
		ExecutorURL:     effective.ExecutorURL,
		ExecutorAuth:    effective.ExecutorAuth,
		TokenConfigured: effective.ExecutorToken != "",
		EndpointSource:  effective.EndpointSource,
		EnvOverride:     effective.EndpointSource == execution.SourceEnv,
	}
}

func normalizeExecutionAuth(value string) (string, error) {
	value = strings.TrimSpace(value)
	switch value {
	case "", execution.AuthToken:
		return execution.AuthToken, nil
	case execution.AuthSocketSession:
		return execution.AuthSocketSession, nil
	default:
		return "", errors.New("执行器认证方式无效")
	}
}

func validateExecutionEndpoint(url, auth, token string) error {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	_, err := toolruntime.NewExecutorFromConfig(url, auth, token)
	return err
}

func GetExecutionConfigHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": executionConfigView()})
}

func UpdateExecutionConfigHandler(c *gin.Context) {
	deploymentMu.Lock()
	defer deploymentMu.Unlock()
	if deploymentActive() {
		c.JSON(409, gin.H{"error": "deployment_active"})
		return
	}
	var req executionConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "无效的执行环境配置: " + err.Error()})
		return
	}
	effective := execution.EffectiveSettings()
	next := execution.Stored()
	if effective.ModeSource == execution.SourceEnv {
		next.Mode = effective.Mode
	} else {
		next.Mode = execution.Mode(strings.TrimSpace(req.Mode))
		if next.Mode == "" {
			next.Mode = execution.ModeAuto
		}
	}
	if next.Mode != execution.ModeAuto && next.Mode != execution.ModeIsolated && next.Mode != execution.ModeLocal {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "执行模式无效"})
		return
	}

	// The environment owns the endpoint while HEPHAESTUS_EXECUTOR_URL is set;
	// changing the mode (including local) remains allowed from the UI.
	if req.ModeOnly && next.Mode == execution.ModeIsolated && effective.ExecutorURL == "" {
		c.JSON(400, gin.H{"error": "missing_executor"})
		return
	}
	if !req.ModeOnly && effective.EndpointSource != execution.SourceEnv && next.Mode != execution.ModeLocal {
		auth, err := normalizeExecutionAuth(req.ExecutorAuth)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
			return
		}
		url := strings.TrimSpace(req.ExecutorURL)
		token := strings.TrimSpace(req.ExecutorToken)
		if auth == execution.AuthSocketSession {
			token = ""
		} else if token == "" {
			token = next.ExecutorToken
		}
		if next.Mode == execution.ModeIsolated && url == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "隔离执行器模式需要配置执行器地址"})
			return
		}
		if url == "" {
			token = ""
		}
		if err := validateExecutionEndpoint(url, auth, token); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
			return
		}
		next.ExecutorURL = url
		next.ExecutorAuth = auth
		next.ExecutorToken = token
	}

	if err := persistExecution(next); err != nil {
		c.JSON(500, gin.H{"error": "保存执行环境配置失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "执行环境配置已保存", "data": executionConfigView()})
}

func TestExecutionConfigHandler(c *gin.Context) {
	var req executionConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "无效的执行环境配置: " + err.Error()})
		return
	}
	effective := execution.EffectiveSettings()
	auth, err := normalizeExecutionAuth(req.ExecutorAuth)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	url := strings.TrimSpace(req.ExecutorURL)
	token := strings.TrimSpace(req.ExecutorToken)
	if effective.EndpointSource == execution.SourceEnv {
		url = effective.ExecutorURL
		auth = effective.ExecutorAuth
		token = effective.ExecutorToken
	} else {
		if auth == execution.AuthSocketSession {
			token = ""
		} else if token == "" {
			token = execution.Stored().ExecutorToken
		}
	}
	if url == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "请先填写执行器地址"})
		return
	}
	executor, err := toolruntime.NewExecutorFromConfig(url, auth, token)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := executor.Ping(ctx); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "执行器连接成功"})
}

func persistExecution(next execution.Settings) error {
	previous := execution.Stored()
	if err := execution.Store(next); err != nil {
		return err
	}
	if err := database.SetSetting(database.SettingKeyExecution, next); err != nil {
		_ = execution.Store(previous)
		return err
	}
	return nil
}
