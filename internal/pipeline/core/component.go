package core

// ComponentKind identifies the kind of an atomic pipeline/rule component.
// Template is NOT a ComponentKind — templates are compositions, not atomic units.
type ComponentKind string

const (
	ComponentStage   ComponentKind = "stage"
	ComponentTrigger ComponentKind = "trigger"
	ComponentFact    ComponentKind = "fact"
	ComponentAction  ComponentKind = "action"
	// Future extensions: ComponentModel, ComponentIntegration, ...
)

// ComponentDescriptor is the ONE AND ONLY descriptor for atomic components.
// There is no separate StageDescriptor — RegisterComponentStage() is syntax sugar.
type ComponentDescriptor struct {
	// ── Identity ──
	Kind ComponentKind `json:"kind"`
	Name string        `json:"name"`

	// ── Common metadata ──
	Version       string `json:"version"`        // Component version, e.g. "1.0.0"
	SchemaVersion int    `json:"schema_version"` // Schema version, used as SchemaRegistry index
	Label         string `json:"label"`
	Description   string `json:"description"`
	Category      string `json:"category"`
	Icon          string `json:"icon"`

	// ── Data Layer (Pipeline Graph) ──
	// DataKey = data artifact, used for Pipeline stage data flow connection
	// Pipeline Graph looks at Data, Marketplace looks at Capability
	ProvidesData []DataKey `json:"provides_data,omitempty"`
	RequiresData []DataKey `json:"requires_data,omitempty"`

	// ── Capability Layer (Marketplace) ──
	// CapabilityID = capability declaration, used for Marketplace compatibility
	// e.g.: tracking, speed_estimation, depth_estimation
	ProvidesCapability []CapabilityID `json:"provides_capability,omitempty"`
	RequiresCapability []CapabilityID `json:"requires_capability,omitempty"`

	// ── Schema ──
	ConfigZero any `json:"-"` // Config zero value, for GenerateSchema; nil = no params

	// ── Kind-specific extensions (only one populated per Kind) ──
	Stage   *StageExt   `json:"stage,omitempty"`
	Trigger *TriggerExt `json:"trigger,omitempty"`
	Fact    *FactExt    `json:"fact,omitempty"`
	Action  *ActionExt  `json:"action,omitempty"`
}
