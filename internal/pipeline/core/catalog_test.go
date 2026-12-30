package core

import (
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

func setupTestRegistry(t *testing.T) {
	t.Helper()
	ResetComponentRegistry()
	ResetTemplateRegistry()

	// Register an inferencer stage (provides detections)
	RegisterComponentStage(ComponentDescriptor{
		Kind:               ComponentStage,
		Name:               "inferencer",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Inferencer",
		Category:           "input",
		ProvidesData:       []DataKey{"detections"},
		ProvidesCapability: []CapabilityID{"detection"},
		Stage:              &StageExt{Kind: "detection"},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	// Register a tracker stage
	RegisterComponentStage(ComponentDescriptor{
		Kind:               ComponentStage,
		Name:               "tracker",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Tracker",
		Category:           "input",
		ProvidesData:       []DataKey{"tracks"},
		RequiresData:       []DataKey{"detections"},
		ProvidesCapability: []CapabilityID{"tracking"},
		RequiresCapability: []CapabilityID{"detection"},
		Stage:              &StageExt{Kind: "tracking"},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	// Register a speed_estimator stage
	RegisterComponentStage(ComponentDescriptor{
		Kind:               ComponentStage,
		Name:               "speed_estimator",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Speed Estimator",
		Category:           "analytics",
		ProvidesData:       []DataKey{"speed"},
		RequiresData:       []DataKey{"tracks"},
		ProvidesCapability: []CapabilityID{"speed_estimation"},
		RequiresCapability: []CapabilityID{"tracking"},
		Stage:              &StageExt{Kind: "speed_estimation"},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	// Register a trigger
	RegisterComponentTrigger(ComponentDescriptor{
		Kind:          ComponentTrigger,
		Name:          "enter_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Enter Region",
		Category:      "roi",
		Trigger: &TriggerExt{
			Facts:    []FactRef{{Name: "enter_region"}},
			NeedsROI: true,
			ROIType:  "polygon",
		},
	})

	// Register a fact
	RegisterComponentFact(ComponentDescriptor{
		Kind:          ComponentFact,
		Name:          "enter_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Enter Region Fact",
		Category:      "roi",
		RequiresData:  []DataKey{"detections"},
		Fact: &FactExt{
			ValueType: "region",
			Operators: []string{"eq", "ne"},
			NeedsROI:  true,
		},
	})

	// Register a fact that speed_estimator provides data for
	RegisterComponentFact(ComponentDescriptor{
		Kind:          ComponentFact,
		Name:          "speed",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Speed Fact",
		Category:      "metric",
		RequiresData:  []DataKey{"speed"},
		Fact: &FactExt{
			ValueType: "number",
			Unit:      "km/h",
			Operators: []string{"gt", "ge", "lt", "le"},
			Source:    "Track.Speed",
		},
	})

	// Register an action
	RegisterComponentAction(ComponentDescriptor{
		Kind:          ComponentAction,
		Name:          "alert",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Alert",
		Category:      "notification",
		Action:        &ActionExt{},
	}, func(params map[string]any) (any, error) { return nil, nil })

	// Register a rule template
	RegisterTemplate(TemplateDescriptor{
		Type:               TemplateTypeRule,
		Name:               "intrusion",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Intrusion",
		Category:           "security",
		RequiresData:       []DataKey{"detections", "tracks"},
		RequiresCapability: []CapabilityID{"tracking"},
		Aliases:            []string{"intrude"},
		EventType:          "intrusion",
		EventPriority:      "critical",
		TriggerEvent:       "enter_region",
	}, func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule {
		return nil
	})
}

func TestBuildComponentCatalog_All(t *testing.T) {
	setupTestRegistry(t)

	catalog := BuildComponentCatalog(CatalogQuery{})
	if len(catalog.Components) != 7 { // 3 stages + 1 trigger + 2 facts + 1 action
		t.Errorf("expected 7 components, got %d", len(catalog.Components))
	}
	if len(catalog.Templates) != 1 {
		t.Errorf("expected 1 template, got %d", len(catalog.Templates))
	}
	if catalog.Total.Components != 7 {
		t.Errorf("expected total 6 components, got %d", catalog.Total.Components)
	}
	if catalog.Total.Templates != 1 {
		t.Errorf("expected total 1 template, got %d", catalog.Total.Templates)
	}
}

func TestBuildComponentCatalog_FilterByKind(t *testing.T) {
	setupTestRegistry(t)

	catalog := BuildComponentCatalog(CatalogQuery{Kind: ComponentStage})
	if len(catalog.Components) != 3 {
		t.Errorf("expected 3 stage components, got %d", len(catalog.Components))
	}
	for _, c := range catalog.Components {
		if c.Kind != ComponentStage {
			t.Errorf("expected only stage components, got %q", c.Kind)
		}
	}
}

func TestBuildComponentCatalog_FilterByType(t *testing.T) {
	setupTestRegistry(t)

	catalog := BuildComponentCatalog(CatalogQuery{Type: TemplateTypeRule})
	if len(catalog.Templates) != 1 {
		t.Errorf("expected 1 rule template, got %d", len(catalog.Templates))
	}
}

func TestBuildComponentCatalog_Pagination(t *testing.T) {
	setupTestRegistry(t)

	// Get page 1 (limit 2)
	catalog := BuildComponentCatalog(CatalogQuery{Offset: 0, Limit: 2})
	if len(catalog.Components) != 2 {
		t.Errorf("expected 2 components on page 1, got %d", len(catalog.Components))
	}
	if catalog.Total.Components != 7 {
		t.Errorf("expected total 7, got %d", catalog.Total.Components)
	}

	// Get page 2 (offset 2, limit 2)
	catalog2 := BuildComponentCatalog(CatalogQuery{Offset: 2, Limit: 2})
	if len(catalog2.Components) != 2 {
		t.Errorf("expected 2 components on page 2, got %d", len(catalog2.Components))
	}
}

func TestBuildComponentCatalog_CapabilityIndex(t *testing.T) {
	setupTestRegistry(t)

	catalog := BuildComponentCatalog(CatalogQuery{})
	if len(catalog.Capabilities) == 0 {
		t.Error("expected capabilities in catalog")
	}

	// Find tracking capability
	var trackingCap *CapabilityEntry
	for i := range catalog.Capabilities {
		if catalog.Capabilities[i].ID == "tracking" {
			trackingCap = &catalog.Capabilities[i]
			break
		}
	}
	if trackingCap == nil {
		t.Fatal("expected tracking capability")
	}
	if len(trackingCap.Providers) == 0 || trackingCap.Providers[0] != "tracker" {
		t.Errorf("expected tracker as provider, got %v", trackingCap.Providers)
	}
}

func TestBuildComponentCatalog_Relations(t *testing.T) {
	setupTestRegistry(t)

	catalog := BuildComponentCatalog(CatalogQuery{})
	if len(catalog.Relations) == 0 {
		t.Error("expected relations in catalog")
	}

	// Check that speed_estimator → tracker data relation exists
	foundDataRelation := false
	for _, r := range catalog.Relations {
		if r.Source == "tracker" && r.Target == "speed_estimator" && r.Key == "tracks" && r.Type == "data" {
			foundDataRelation = true
			break
		}
	}
	if !foundDataRelation {
		t.Error("expected data relation: tracker → speed_estimator (tracks)")
	}

	// Check that speed_estimator → tracker capability relation exists
	foundCapRelation := false
	for _, r := range catalog.Relations {
		if r.Source == "tracker" && r.Target == "speed_estimator" && r.Type == "capability" {
			foundCapRelation = true
			break
		}
	}
	if !foundCapRelation {
		t.Error("expected capability relation: tracker → speed_estimator (tracking)")
	}
}

func TestValidateRegistryDependencies(t *testing.T) {
	setupTestRegistry(t)

	// Should not return error — all dependencies are satisfied
	if err := ValidateRegistryAndCheck(); err != nil {
		t.Errorf("expected no validation errors, got: %v", err)
	}
}

func TestValidateRegistryDependencies_MissingData(t *testing.T) {
	ResetComponentRegistry()
	ResetTemplateRegistry()

	// Register a stage that requires data nobody provides
	RegisterComponentStage(ComponentDescriptor{
		Kind:          ComponentStage,
		Name:          "orphan",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Orphan",
		Category:      "processing",
		RequiresData:  []DataKey{"nonexistent_data"},
		Stage:         &StageExt{Kind: "test"},
	}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })

	err := ValidateRegistryAndCheck()
	if err == nil {
		t.Error("expected error for missing data dependency, got nil")
	}
}

func TestValidatePackage(t *testing.T) {
	setupTestRegistry(t)

	// A valid package: inferencer + tracker + speed_estimator
	result := ValidatePackage([]string{"inferencer", "tracker", "speed_estimator"})
	if len(result.Errors) != 0 {
		t.Errorf("expected no errors, got: %v", result.Errors)
	}
}

func TestValidatePackage_MissingDependency(t *testing.T) {
	setupTestRegistry(t)

	// speed_estimator requires tracks from tracker, but tracker is not in the package
	result := ValidatePackage([]string{"speed_estimator"})
	if len(result.Errors) == 0 {
		t.Error("expected errors for missing dependency")
	}
}

func TestRuntimeDataAvailability(t *testing.T) {
	available := []DataKey{"detections", "tracks"}
	required := []DataKey{"tracks", "speed"}

	missing := RuntimeDataAvailability(available, required)
	if len(missing) != 1 || missing[0] != "speed" {
		t.Errorf("expected missing [speed], got %v", missing)
	}
}
