package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

type channelUpdateStore struct {
	store.Store
	record      *model.ChannelRecord
	updateCalls int
}

func (s *channelUpdateStore) GetChannel(context.Context, string) (*model.ChannelRecord, error) {
	return s.record, nil
}

func (s *channelUpdateStore) UpdateChannel(_ context.Context, record *model.ChannelRecord) error {
	s.record = record
	s.updateCalls++
	return nil
}

func TestUpdateChannel_RejectsInvalidStatusAsBadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	storeStub := &channelUpdateStore{record: &model.ChannelRecord{
		ID:     "camera-1",
		Source: "rtsp://stream.example/media",
		Status: "running",
	}}
	channelManager := channel.NewManager(&channel.ChannelConfig{})
	channelService := channel.NewService(channelManager, nil, storeStub, nil, &config.Config{})
	handler := NewHandler(&config.Config{}, channelManager, nil, nil, storeStub, nil, nil)
	handler.SetChannelService(channelService)
	router := gin.New()
	router.PUT("/api/v1/channels/:id", handler.UpdateChannel)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/channels/camera-1", bytes.NewBufferString(
		`{"status":"archived"}`,
	))
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if !bytes.Contains(recorder.Body.Bytes(), []byte("INVALID_STATUS")) {
		t.Fatalf("body = %s, want INVALID_STATUS", recorder.Body.String())
	}
	if storeStub.updateCalls != 0 {
		t.Fatalf("update calls = %d, want 0", storeStub.updateCalls)
	}
}
