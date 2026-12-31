package scan

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCreateScanTemplateRejectsAIDialogue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/templates", CreateScanTemplateV2Handler)

	request := httptest.NewRequest(http.MethodPost, "/templates", strings.NewReader(
		`{"name":"legacy","taskType":"ai_dialogue","config":{"prompt":"{{.goal}}"}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "已停止创建") {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}
