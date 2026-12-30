package core

import (
	"testing"
)

func TestComponentRegistry_RegisterAndGet(t *testing.T) {
	ResetComponentRegistry()

	desc := ComponentDescriptor{
		Kind:               ComponentStage,
		Name:               "test_tracker",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Test Tracker",
		Description:        "A test tracker",
		Category:           "input",
		ProvidesData:       []DataKey{"tracks"},
		ProvidesCapability: []CapabilityID{"tracking"},
		Stage:              &StageExt{Kind: "tracking"},
	}

	RegisterComponentStage(desc, func(sc StageConfig, deps StageDeps) PipelineStage {
		return nil
	})

	// Test GetComponent
	got, ok := GetComponent(ComponentStage, "test_tracker")
	if !ok {
		t.Fatal("expected to find test_tracker")
	}
	if got.Name != "test_tracker" {
		t.Errorf("got name %q, want %q", got.Name, "test_tracker")
	}
	if got.Kind != ComponentStage {
		t.Errorf("got kind %q, want %q", got.Kind, ComponentStage)
	}

	// Test GetComponentFactory
	factory, ok := GetComponentStageFactory("test_tracker")
	if !ok {
		t.Fatal("expected to find factory for test_tracker")
	}
	if factory == nil {
		t.Error("factory should not be nil")
	}
}

func TestComponentRegistry_Idempotent(t *testing.T) {
	ResetComponentRegistry()

	desc := ComponentDescriptor{
		Kind:          ComponentStage,
		Name:          "test_idem",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Test",
		Category:      "processing",
		Stage:         &StageExt{Kind: "test"},
	}

	count := 0
	factory := func(sc StageConfig, deps StageDeps) PipelineStage {
		count++
		return nil
	}

	RegisterComponentStage(desc, factory)
	RegisterComponentStage(desc, factory) // should be idempotent

	if ComponentCount(ComponentStage) != 1 {
		t.Errorf("expected 1 stage, got %d", ComponentCount(ComponentStage))
	}
}

func TestComponentRegistry_TriggerAndFact(t *testing.T) {
	ResetComponentRegistry()

	// Register a trigger
	triggerDesc := ComponentDescriptor{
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
	}
	RegisterComponentTrigger(triggerDesc)

	// Register a fact
	factDesc := ComponentDescriptor{
		Kind:          ComponentFact,
		Name:          "speed",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Speed",
		Category:      "metric",
		RequiresData:  []DataKey{"speed"},
		Fact: &FactExt{
			ValueType: "number",
			Unit:      "km/h",
			Operators: []string{"gt", "ge", "lt", "le"},
		},
	}
	RegisterComponentFact(factDesc)

	// Verify trigger
	gotTrigger, ok := GetComponent(ComponentTrigger, "enter_region")
	if !ok {
		t.Fatal("expected to find enter_region trigger")
	}
	if gotTrigger.Trigger == nil {
		t.Error("trigger extension should not be nil")
	}
	if len(gotTrigger.Trigger.Facts) != 1 || gotTrigger.Trigger.Facts[0].Name != "enter_region" {
		t.Errorf("unexpected facts: %v", gotTrigger.Trigger.Facts)
	}

	// Verify fact
	gotFact, ok := GetComponent(ComponentFact, "speed")
	if !ok {
		t.Fatal("expected to find speed fact")
	}
	if gotFact.Fact.ValueType != "number" {
		t.Errorf("expected number, got %q", gotFact.Fact.ValueType)
	}
}

func TestComponentRegistry_Action(t *testing.T) {
	ResetComponentRegistry()

	desc := ComponentDescriptor{
		Kind:          ComponentAction,
		Name:          "alert",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Alert",
		Category:      "notification",
		RequiresData:  []DataKey{},
		Action:        &ActionExt{},
	}

	factory := func(params map[string]any) (any, error) {
		return nil, nil
	}

	RegisterComponentAction(desc, factory)

	got, ok := GetComponent(ComponentAction, "alert")
	if !ok {
		t.Fatal("expected to find alert action")
	}
	if got.Name != "alert" {
		t.Errorf("got name %q, want %q", got.Name, "alert")
	}
}

func TestComponentRegistry_ListComponents(t *testing.T) {
	ResetComponentRegistry()

	// Register two stages
	for _, name := range []string{"beta_stage", "alpha_stage"} {
		RegisterComponentStage(ComponentDescriptor{
			Kind:          ComponentStage,
			Name:          name,
			Version:       "1.0.0",
			SchemaVersion: 1,
			Label:         name,
			Category:      "input",
			Stage:         &StageExt{Kind: "test"},
		}, func(sc StageConfig, deps StageDeps) PipelineStage { return nil })
	}

	stages := ListComponents(ComponentStage)
	if len(stages) != 2 {
		t.Fatalf("expected 2 stages, got %d", len(stages))
	}
	// Should be sorted by name
	if stages[0].Name != "alpha_stage" || stages[1].Name != "beta_stage" {
		t.Errorf("expected sorted order, got %q, %q", stages[0].Name, stages[1].Name)
	}
}

func TestCapabilityID_Matches(t *testing.T) {
	tests := []struct {
		provider CapabilityID
		required CapabilityID
		match    bool
	}{
		{"tracking", "tracking", true},
		{"tracking.byte", "tracking", true},      // namespaced satisfies generic
		{"tracking.byte", "tracking.byte", true}, // exact match
		{"tracking", "tracking.byte", false},     // generic does NOT satisfy specific
		{"speed_estimation.world", "speed_estimation", true},
		{"speed_estimation", "speed_estimation.pixel", false},
		{"tracking", "depth_estimation", false},
	}

	for _, tt := range tests {
		got := tt.provider.Matches(tt.required)
		if got != tt.match {
			t.Errorf("CapabilityID(%q).Matches(%q) = %v, want %v", tt.provider, tt.required, got, tt.match)
		}
	}
}

func TestParseCapabilityID(t *testing.T) {
	tests := []struct {
		input   string
		want    CapabilityID
		wantErr bool
	}{
		{"tracking", "tracking", false},
		{"Tracking", "tracking", false}, // case-insensitive
		{"tracking.byte", "tracking.byte", false},
		{"", "", true},              // empty
		{"tracking-byte", "", true}, // invalid char
		{"tracking byte", "", true}, // space
	}

	for _, tt := range tests {
		got, err := ParseCapabilityID(tt.input)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseCapabilityID(%q) expected error, got nil", tt.input)
			}
		} else {
			if err != nil {
				t.Errorf("ParseCapabilityID(%q) unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("ParseCapabilityID(%q) = %q, want %q", tt.input, got, tt.want)
			}
		}
	}
}
