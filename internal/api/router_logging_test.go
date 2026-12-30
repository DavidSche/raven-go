package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSanitizedRequestLogger_RedactsWebSocketTokenQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	router := gin.New()
	router.Use(sanitizedRequestLoggerTo(&logs))
	router.GET("/api/v1/ws", func(c *gin.Context) {
		c.Status(http.StatusSwitchingProtocols)
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/ws?token=raw-jwt-token&channel=camera-1", nil))
	if recorder.Code != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusSwitchingProtocols)
	}

	logText := logs.String()
	if strings.Contains(logText, "raw-jwt-token") {
		t.Fatalf("request log leaked WebSocket token: %s", logText)
	}
	if !strings.Contains(logText, "token=%5BREDACTED%5D") || !strings.Contains(logText, "channel=camera-1") {
		t.Fatalf("request log missing sanitized token and preserved query: %s", logText)
	}
}
