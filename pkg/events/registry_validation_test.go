package events

import (
	"strings"
	"testing"
)

func TestSubscriberRegistryValidatesWebhookParams(t *testing.T) {
	tests := []struct {
		name    string
		config  map[string]any
		wantErr string
	}{
		{name: "missing url", config: map[string]any{}, wantErr: `parameter "url" is required`},
		{name: "empty url", config: map[string]any{"url": ""}, wantErr: `parameter "url" is required`},
		{name: "non http url", config: map[string]any{"url": "file:///etc/passwd"}, wantErr: `parameter "url" must be an absolute HTTP(S) URL`},
		{name: "invalid method", config: map[string]any{"url": "https://example.com/hook", "method": "DELETE"}, wantErr: `parameter "method" must be one of [POST PUT]`},
		{name: "retry below minimum", config: map[string]any{"url": "https://example.com/hook", "retry_count": -1}, wantErr: `parameter "retry_count" must be >= 0`},
		{name: "retry above maximum", config: map[string]any{"url": "https://example.com/hook", "retry_count": 11}, wantErr: `parameter "retry_count" must be <= 10`},
		{name: "timeout below minimum", config: map[string]any{"url": "https://example.com/hook", "timeout_sec": 0}, wantErr: `parameter "timeout_sec" must be >= 1`},
		{name: "timeout above maximum", config: map[string]any{"url": "https://example.com/hook", "timeout_sec": 31}, wantErr: `parameter "timeout_sec" must be <= 30`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := GlobalSubscriberRegistry().ValidateSubscriberConfig("webhook", tt.config)
			if err == nil {
				t.Fatal("ValidateSubscriberConfig returned nil error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestSubscriberRegistryValidatesSnapshotQuality(t *testing.T) {
	tests := []struct {
		quality float64
		wantErr string
	}{
		{quality: 0, wantErr: `parameter "quality" must be >= 1`},
		{quality: 101, wantErr: `parameter "quality" must be <= 100`},
	}
	for _, tt := range tests {
		err := GlobalSubscriberRegistry().ValidateSubscriberConfig("snapshot", map[string]any{
			"save_path": t.TempDir(),
			"quality":   tt.quality,
		})
		if err == nil {
			t.Fatalf("ValidateSubscriberConfig quality %v returned nil error", tt.quality)
		}
		if !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("quality %v error = %q", tt.quality, err.Error())
		}
	}
}

func TestSubscriberRegistryValidateSubscriberConfig_ValidDefaults(t *testing.T) {
	if err := GlobalSubscriberRegistry().ValidateSubscriberConfig("webhook", map[string]any{
		"url": "https://collector.example/hooks",
	}); err != nil {
		t.Fatalf("valid webhook config rejected: %v", err)
	}
	if err := GlobalSubscriberRegistry().ValidateSubscriberConfig("snapshot", nil); err != nil {
		t.Fatalf("snapshot defaults rejected: %v", err)
	}
}
