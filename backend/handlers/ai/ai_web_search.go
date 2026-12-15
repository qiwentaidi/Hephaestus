package ai

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"hephaestus-backend/lib/pentest/taskengine"
)

func GetAIWebSearchSettingsHandler(c *gin.Context) {
	runtime, err := taskengine.Get(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": runtime.Engine.WebSearchSettings()})
}

func UpdateAIWebSearchSettingsHandler(c *gin.Context) {
	var payload taskengine.SearchInput
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "无效的请求参数: " + err.Error()})
		return
	}
	if payload.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "enabled 不能为空"})
		return
	}
	runtime, err := taskengine.Get(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err := runtime.Engine.UpdateWebSearchSettings(payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": runtime.Engine.WebSearchSettings()})
}

func TestAIWebSearchHandler(c *gin.Context) {
	var payload taskengine.SearchInput
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "无效的请求参数: " + err.Error()})
		return
	}
	runtime, err := taskengine.Get(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	results, err := runtime.Engine.TestWebSearch(c.Request.Context(), payload)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": results})
}
