package integration

import (
	"context"
	"errors"
	"testing"
)

func TestManager_Create_RejectsInvalidConfigBeforeStore(t *testing.T) {
	mgr, mockStore, registry := newTestManager()
	registry.RegisterConfigValidator("mock", func(config map[string]any) error {
		return errors.New("mock config is invalid")
	})

	err := mgr.Create(context.Background(), newTestIntegrationWithStatus("int-1", "inactive"))
	if err == nil {
		t.Fatal("Create returned nil error")
	}
	if !errors.Is(err, ErrInvalidIntegrationConfig) {
		t.Fatalf("error = %v, want ErrInvalidIntegrationConfig", err)
	}
	if len(mockStore.integrations) != 0 {
		t.Fatalf("store integrations = %d, want 0", len(mockStore.integrations))
	}
}

func TestManager_Update_RejectsInvalidConfigBeforeRuntimeAndStore(t *testing.T) {
	mgr, mockStore, registry := newTestManager()
	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})
	registry.RegisterConfigValidator("mock", func(config map[string]any) error {
		if config["invalid"] == "yes" {
			return errors.New("mock config is invalid")
		}
		return nil
	})

	integrationItem := newTestIntegrationWithStatus("int-1", "active")
	mockStore.integrations["int-1"] = integrationItem
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	invalidUpdate := newTestIntegrationWithStatus("int-1", "active")
	invalidUpdate.Config = map[string]any{"invalid": "yes"}
	if err := mgr.Update(context.Background(), invalidUpdate); err == nil {
		t.Fatal("Update returned nil error")
	} else if !errors.Is(err, ErrInvalidIntegrationConfig) {
		t.Fatalf("error = %v, want ErrInvalidIntegrationConfig", err)
	}
	if mockStore.updateCalls != 0 {
		t.Fatalf("UpdateIntegration calls = %d, want 0", mockStore.updateCalls)
	}
	runtime, ok := mgr.GetRuntime("int-1")
	if !ok {
		t.Fatal("runtime not found")
	}
	runtimeIntegration := runtime.Integration()
	if runtimeIntegration.Config["invalid"] != nil {
		t.Fatalf("runtime config = %+v, want unchanged", runtimeIntegration.Config)
	}
}
