package integration

import (
	"errors"
	"testing"
)

func TestDriverRegistryValidateConfig(t *testing.T) {
	registry := NewDriverRegistry()
	if err := registry.ValidateConfig("label_studio", map[string]any{}); err == nil {
		t.Fatal("unknown type returned nil error")
	}

	registry.RegisterConfigValidator("label_studio", func(config map[string]any) error {
		if config["ls_api_token"] != "secret" {
			return errors.New("missing credential")
		}
		return nil
	})
	if err := registry.ValidateConfig("label_studio", map[string]any{"ls_api_token": "secret"}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := registry.ValidateConfig("label_studio", map[string]any{}); err == nil {
		t.Fatal("invalid config returned nil error")
	}
}
