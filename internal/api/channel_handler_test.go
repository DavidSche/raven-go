package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

type credentialChannelStore struct {
	store.Store
}

func (s *credentialChannelStore) ListScenarios(_ context.Context) ([]*model.Scenario, error) {
	return nil, nil
}

func (s *credentialChannelStore) GetChannel(_ context.Context, id string) (*store.ChannelRecord, error) {
	return &model.ChannelRecord{
		ID:     id,
		Source: "rtsp://alice:secret@stream.example/media",
		Status: "created",
	}, nil
}

func (s *credentialChannelStore) ListChannels(_ context.Context) ([]*store.ChannelRecord, error) {
	return []*store.ChannelRecord{
		{
			ID:     "camera-a",
			Source: "rtsp://alice:secret@stream.example/media",
			Status: "created",
		},
	}, nil
}

func TestChannelResponses_DoNotExposeSourceCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(&config.Config{}, channel.NewManager(&channel.ChannelConfig{}), nil, nil, &credentialChannelStore{}, nil, nil)
	router := gin.New()
	router.GET("/api/v1/channels", handler.ListChannels)
	router.GET("/api/v1/channels/:id", handler.GetChannel)

	tests := []struct {
		name string
		path string
	}{
		{name: "list channels", path: "/api/v1/channels"},
		{name: "get channel", path: "/api/v1/channels/camera-a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
			}

			var response APIResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			body := recorder.Body.String()
			if strings.Contains(body, "alice") || strings.Contains(body, "secret") {
				t.Fatalf("response leaked RTSP credentials: %s", body)
			}
			if !strings.Contains(body, "rtsp://***@stream.example/media") {
				t.Fatalf("response source = %s, want sanitized URL", body)
			}
			if !response.Success {
				t.Fatalf("response success = false, body=%s", body)
			}
		})
	}
}
