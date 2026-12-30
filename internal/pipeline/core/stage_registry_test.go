package core

import (
	"testing"
)

func TestValidateRegistry_ValidStages(t *testing.T) {
	ResetComponentRegistry()

	RegisterComponentStage(ComponentDescriptor{
		Name:          "test_input_valid",
		Category:      string(CategoryInput),
		SchemaVersion: 1,
		RequiresData:  []DataKey{},
		ProvidesData:  []DataKey{DataDetections},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	RegisterComponentStage(ComponentDescriptor{
		Name:          "test_process_valid",
		Category:      string(CategoryProcessing),
		SchemaVersion: 1,
		RequiresData:  []DataKey{DataDetections},
		ProvidesData:  []DataKey{DataTracks},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	// Should return no error-level issues
	issues := ValidateRegistry()
	for _, iss := range issues {
		if iss.Severity == "error" && (iss.Target == "test_input_valid" || iss.Target == "test_process_valid") {
			t.Errorf("unexpected error for %s: %s", iss.Target, iss.Detail)
		}
	}
}

func TestRegisterComponentStage_IdempotentRegistration(t *testing.T) {
	ResetComponentRegistry()

	desc := ComponentDescriptor{
		Name:          "idem_stage_new",
		Category:      string(CategoryInput),
		SchemaVersion: 1,
		RequiresData:  []DataKey{},
		ProvidesData:  []DataKey{DataDetections},
	}
	factory := func(sc StageConfig, deps StageDeps) PipelineStage { return nil }

	RegisterComponentStage(desc, factory)
	RegisterComponentStage(desc, factory) // second call should be silently skipped (idempotent)

	// Verify only one entry exists
	components := ListComponents(ComponentStage)
	count := 0
	for _, c := range components {
		if c.Name == "idem_stage_new" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 1 registration, got %d", count)
	}
}

func TestGetCatalog(t *testing.T) {
	ResetComponentRegistry()

	RegisterComponentStage(ComponentDescriptor{
		Name:          "cat_test_new",
		Category:      string(CategoryInput),
		SchemaVersion: 1,
		RequiresData:  []DataKey{},
		ProvidesData:  []DataKey{DataDetections},
		Label:         "Test Stage",
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	catalog := GetCatalog()
	if len(catalog.Stages) < 1 {
		t.Errorf("catalog has %d stages, want >= 1", len(catalog.Stages))
	}

	found := false
	for _, s := range catalog.Stages {
		if s.Name == "cat_test_new" {
			found = true
			if s.Label != "Test Stage" {
				t.Errorf("label = %q, want %q", s.Label, "Test Stage")
			}
		}
	}
	if !found {
		t.Error("cat_test_new not found in catalog")
	}
}
