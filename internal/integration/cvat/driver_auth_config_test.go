package cvat

import (
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/integration"
)

func TestNewCvatDriver_RejectsMissingAuthCredentials(t *testing.T) {
	tests := []struct {
		name       string
		authMode   string
		config     map[string]any
		wantFields []string
	}{
		{
			name:       "basic auth without credentials",
			authMode:   "basic",
			config:     map[string]any{},
			wantFields: []string{"basic_user", "basic_pass"},
		},
		{
			name:       "basic auth with empty credentials",
			authMode:   "basic",
			config:     map[string]any{"basic_user": "", "basic_pass": ""},
			wantFields: []string{"basic_user", "basic_pass"},
		},
		{
			name:       "token auth without token",
			authMode:   "token",
			config:     map[string]any{},
			wantFields: []string{"token"},
		},
		{
			name:       "pat auth without token",
			authMode:   "pat",
			config:     map[string]any{},
			wantFields: []string{"token"},
		},
		{
			name:       "login auth without username",
			authMode:   "login",
			config:     map[string]any{"password": "secret"},
			wantFields: []string{"username"},
		},
		{
			name:       "login auth without password",
			authMode:   "login",
			config:     map[string]any{"username": "operator"},
			wantFields: []string{"password"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := map[string]any{"auth_mode": tt.authMode}
			for key, value := range tt.config {
				config[key] = value
			}

			driver, err := NewCvatDriver(config, &integration.InferenceService{})
			if err == nil {
				t.Fatalf("NewCvatDriver(%s) succeeded, want credential validation error", tt.authMode)
			}
			if driver != nil {
				t.Fatalf("NewCvatDriver(%s) returned non-nil driver with error", tt.authMode)
			}
			for _, field := range tt.wantFields {
				if !strings.Contains(err.Error(), field) {
					t.Errorf("error = %q, want missing field %q", err.Error(), field)
				}
			}
		})
	}
}

func TestNewCvatDriver_AcceptsExplicitCredentials(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]any
	}{
		{name: "basic", config: map[string]any{"auth_mode": "basic", "basic_user": "service", "basic_pass": "secret"}},
		{name: "token", config: map[string]any{"auth_mode": "token", "token": "secret"}},
		{name: "pat", config: map[string]any{"auth_mode": "pat", "token": "secret"}},
		{name: "login", config: map[string]any{"auth_mode": "login", "username": "service", "password": "secret"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			driver, err := NewCvatDriver(tt.config, &integration.InferenceService{})
			if err != nil {
				t.Fatalf("NewCvatDriver(%s) failed: %v", tt.name, err)
			}
			if driver == nil {
				t.Fatalf("NewCvatDriver(%s) returned nil driver", tt.name)
			}
		})
	}
}
