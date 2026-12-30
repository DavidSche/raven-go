package cvat

import (
	"strings"
	"testing"
)

func TestValidateConfig(t *testing.T) {
	validConfig := map[string]any{"cvat_url": "https://cvat.example", "token": "secret"}
	if err := ValidateConfig(validConfig); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	tests := []struct {
		name    string
		config  map[string]any
		wantErr string
	}{
		{name: "token auth without token", config: map[string]any{}, wantErr: "token is required"},
		{name: "basic auth without credentials", config: map[string]any{"auth_mode": "basic"}, wantErr: "basic_user and basic_pass are required"},
		{name: "pat auth without token", config: map[string]any{"auth_mode": "pat"}, wantErr: "token is required"},
		{name: "login auth without password", config: map[string]any{"auth_mode": "login", "username": "operator"}, wantErr: "username and password are required"},
		{name: "unsupported auth mode", config: map[string]any{"auth_mode": "digest", "token": "secret"}, wantErr: "auth_mode must be one of [basic login pat token]"},
		{name: "non HTTP URL", config: map[string]any{"cvat_url": "file:///etc/passwd", "token": "secret"}, wantErr: "cvat_url must be an absolute HTTP(S) URL"},
		{name: "cleanup policy", config: map[string]any{"cleanup": "delete", "token": "secret"}, wantErr: "cleanup must be one of [append replace_auto replace_all]"},
		{name: "threshold below zero", config: map[string]any{"threshold": -0.1, "token": "secret"}, wantErr: "threshold must be between 0 and 1"},
		{name: "threshold above one", config: map[string]any{"threshold": 1.1, "token": "secret"}, wantErr: "threshold must be between 0 and 1"},
		{name: "concurrent jobs too small", config: map[string]any{"max_concurrent_jobs": 0, "token": "secret"}, wantErr: "max_concurrent_jobs must be >= 1"},
		{name: "batch size too small", config: map[string]any{"frame_batch_size": 0, "token": "secret"}, wantErr: "frame_batch_size must be >= 1"},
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
