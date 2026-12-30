package labelstudio

import (
	"strings"
	"testing"
)

func TestValidateConfig(t *testing.T) {
	validConfig := map[string]any{"ls_url": "https://labelstudio.example", "ls_api_token": "secret"}
	if err := ValidateConfig(validConfig); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := ValidateConfig(nil); err == nil {
		t.Fatal("config without token returned nil error")
	}

	tests := []struct {
		name    string
		config  map[string]any
		wantErr string
	}{
		{name: "missing token", config: map[string]any{"ls_url": "https://labelstudio.example"}, wantErr: `ls_api_token is required`},
		{name: "empty token", config: map[string]any{"ls_api_token": ""}, wantErr: `ls_api_token is required`},
		{name: "unsupported auth mode", config: map[string]any{"ls_auth_mode": "legacy", "ls_api_token": "secret"}, wantErr: `ls_auth_mode must be "pat"`},
		{name: "non HTTP URL", config: map[string]any{"ls_url": "file:///etc/passwd", "ls_api_token": "secret"}, wantErr: "ls_url must be an absolute HTTP(S) URL"},
		{name: "URL without host", config: map[string]any{"ls_url": "https://", "ls_api_token": "secret"}, wantErr: "ls_url must be an absolute HTTP(S) URL"},
		{name: "push queue too small", config: map[string]any{"ls_api_token": "secret", "push_queue_size": 0}, wantErr: `push_queue_size must be >= 1`},
		{name: "push worker too small", config: map[string]any{"ls_api_token": "secret", "push_workers": 0}, wantErr: `push_workers must be >= 1`},
		{name: "mask scale too small", config: map[string]any{"ls_api_token": "secret", "mask_simplify_scale": 1}, wantErr: `mask_simplify_scale must be >= 2`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateConfig(tt.config)
			if err == nil {
				t.Fatal("ValidateConfig returned nil error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}
