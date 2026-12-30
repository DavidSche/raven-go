package dsl

import (
	"strings"
	"testing"
)

func TestActionRegistryValidatesWebhookParams(t *testing.T) {
	tests := []struct {
		name    string
		params  map[string]any
		wantErr string
	}{
		{
			name:    "missing url",
			params:  map[string]any{"method": "POST"},
			wantErr: `parameter "url" is required`,
		},
		{
			name:    "empty url",
			params:  map[string]any{"url": "", "method": "POST"},
			wantErr: `parameter "url" is required`,
		},
		{
			name:    "non http url",
			params:  map[string]any{"url": "file:///etc/passwd", "method": "POST"},
			wantErr: `parameter "url" must be an absolute HTTP(S) URL`,
		},
		{
			name:    "invalid method",
			params:  map[string]any{"url": "https://example.com/hook", "method": "DELETE"},
			wantErr: `parameter "method" must be one of [POST PUT]`,
		},
		{
			name:    "retry count below minimum",
			params:  map[string]any{"url": "https://example.com/hook", "retry_count": -1},
			wantErr: `parameter "retry_count" must be >= 0`,
		},
		{
			name:    "retry count above maximum",
			params:  map[string]any{"url": "https://example.com/hook", "retry_count": 11},
			wantErr: `parameter "retry_count" must be <= 10`,
		},
		{
			name:    "timeout below minimum",
			params:  map[string]any{"url": "https://example.com/hook", "timeout_sec": 0},
			wantErr: `parameter "timeout_sec" must be >= 1`,
		},
		{
			name:    "timeout above maximum",
			params:  map[string]any{"url": "https://example.com/hook", "timeout_sec": 31},
			wantErr: `parameter "timeout_sec" must be <= 30`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GlobalRegistry().CreateExecutor("webhook", tt.params)
			if err == nil {
				t.Fatal("CreateExecutor returned nil error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestParseActionExecutorValidatesWebhookURL(t *testing.T) {
	_, err := ParseActionExecutor(Action{Action: "webhook", Params: map[string]any{
		"url": "file:///etc/passwd",
	}})
	if err == nil {
		t.Fatal("ParseActionExecutor returned nil error")
	}
	if !strings.Contains(err.Error(), `parameter "url" must be an absolute HTTP(S) URL`) {
		t.Fatalf("error = %q, want absolute HTTP(S) URL validation", err.Error())
	}
}

func TestActionRegistryValidatesRequiredParams(t *testing.T) {
	tests := []struct {
		name       string
		actionType string
		params     map[string]any
	}{
		{name: "alert event type", actionType: "alert", params: map[string]any{}},
		{name: "count key", actionType: "count", params: map[string]any{}},
		{name: "tag key", actionType: "tag", params: map[string]any{"value": "blocked"}},
		{name: "tag value", actionType: "tag", params: map[string]any{"key": "state"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GlobalRegistry().CreateExecutor(tt.actionType, tt.params)
			if err == nil {
				t.Fatal("CreateExecutor returned nil error")
			}
			if !strings.Contains(err.Error(), "is required") {
				t.Fatalf("error = %q, want required parameter validation", err.Error())
			}
		})
	}
}
