package events

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/logger"
)

func TestWebhookSubscriber_LogsDoNotExposeURLCredentials(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "webhook.log")
	if err := logger.Init(&logger.Config{
		Level:            "info",
		Format:           "json",
		OutputPath:       logPath,
		RotateDaily:      false,
		SamplingEnabled:  false,
		SampleInitial:    0,
		SampleThereafter: 0,
	}); err != nil {
		t.Fatalf("initialize logger: %v", err)
	}
	defer logger.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	credentialURL := "http://alice:webhook-secret@" + strings.TrimPrefix(server.URL, "http://")
	subscriber := NewWebhookSubscriber(WebhookConfig{URL: credentialURL})
	subscriber.Handle(&Event{
		Type:      EventCustom,
		ChannelID: "channel-1",
		Timestamp: time.Now(),
	})

	logContent, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	logText := string(logContent)
	if strings.Contains(logText, "alice") || strings.Contains(logText, "webhook-secret") {
		t.Fatalf("webhook log leaked URL credentials: %s", logText)
	}
	if !strings.Contains(logText, "http://***@") {
		t.Fatalf("webhook log URL was not sanitized: %s", logText)
	}
}
