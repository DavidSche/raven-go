package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
)

type roiErrorStore struct {
	store.Store
	saveErr   error
	saveCalls int
}

func (s *roiErrorStore) GetChannel(_ context.Context, id string) (*store.ChannelRecord, error) {
	return &store.ChannelRecord{ID: id}, nil
}

func (s *roiErrorStore) SaveChannel(_ context.Context, _ *store.ChannelRecord) error {
	s.saveCalls++
	return s.saveErr
}

func TestChannelROIMutations_ReturnPersistenceErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fakeStore := &roiErrorStore{saveErr: errors.New("disk full")}
	channelService := channel.NewService(
		channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 1}),
		nil,
		fakeStore,
		nil,
		&config.Config{},
	)
	handler := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)
	handler.SetChannelService(channelService)

	router := gin.New()
	router.PUT("/api/v1/channels/:id/roi", handler.SetChannelROI)
	router.DELETE("/api/v1/channels/:id/roi", handler.ClearChannelROI)

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "set roi", method: http.MethodPut, path: "/api/v1/channels/camera-1/roi", body: `{"polygons":[]}`},
		{name: "clear roi", method: http.MethodDelete, path: "/api/v1/channels/camera-1/roi"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeStore.saveCalls = 0
			request := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
			}
			if fakeStore.saveCalls != 1 {
				t.Fatalf("SaveChannel calls = %d, want 1", fakeStore.saveCalls)
			}
			if strings.Contains(recorder.Body.String(), `"success":true`) {
				t.Fatalf("failed mutation reported success: %s", recorder.Body.String())
			}
		})
	}
}

func TestSetChannelROI_ResponseUsesPolygonCount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fakeStore := &roiErrorStore{}
	channelService := channel.NewService(
		channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 1}),
		nil,
		fakeStore,
		nil,
		&config.Config{},
	)
	handler := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)
	handler.SetChannelService(channelService)
	router := gin.New()
	router.PUT("/api/v1/channels/:id/roi", handler.SetChannelROI)

	request := httptest.NewRequest(http.MethodPut, "/api/v1/channels/camera-1/roi", strings.NewReader(`{"polygons":[]}`))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"count":0`) {
		t.Fatalf("response count should use polygon count, body=%s", recorder.Body.String())
	}
}
