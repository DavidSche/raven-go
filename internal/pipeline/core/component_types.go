package core

// ─── Stage Extension ──────────────────────────────────────────────────────
// Inputs/Outputs have been removed; use ComponentDescriptor.ProvidesData/RequiresData
// + ProvidesCapability/RequiresCapability instead.
// e.g.: tracker ProvidesData=["tracks"], speed_estimator RequiresData=["tracks"] ProvidesData=["speed"]

// StageExt holds Stage-specific metadata.
type StageExt struct {
	Kind string   `json:"kind"` // Stage functional type, e.g. "tracking" | "filtering" | "rendering" | "depth_estimation"
	Tags []string `json:"tags,omitempty"`
}

// ─── Trigger Extension ────────────────────────────────────────────────────
// Trigger directly declares the facts it produces, no intermediate Event layer needed.
// Event is reserved as a future extension point (Event Bus / CEP / Kafka / Rule Chaining).

// FactRef is a reference to a Fact component produced by a Trigger.
type FactRef struct {
	Name string `json:"name"` // Fact component name, e.g. "speed", "class"
}

// TriggerExt holds Trigger-specific metadata.
type TriggerExt struct {
	Facts    []FactRef `json:"facts"` // Facts produced by this trigger
	NeedsROI bool      `json:"needs_roi"`
	ROIType  string    `json:"roi_type,omitempty"` // "polygon" | "line" | "circle"
}

// ─── Fact Extension ───────────────────────────────────────────────────────
// Fact declares data dependencies via ComponentDescriptor.RequiresData.
// Fact is an accessor — it depends on data fields existing, not capabilities existing.

// FactExt holds Fact-specific metadata.
type FactExt struct {
	ValueType string   `json:"value_type"`     // "string" | "number" | "class_array" | "roi_array" | "boolean"
	Unit      string   `json:"unit,omitempty"` // "km/h" | "s" | "%" | "px" | ""
	Operators []string `json:"operators"`      // ["eq", "ne", "gt", "ge", "lt", "le", "in", "contains"]
	NeedsROI  bool     `json:"needs_roi"`
	Source    string   `json:"source,omitempty"` // Data source field, e.g. "Track.Speed", optional
}

// ─── Action Extension ─────────────────────────────────────────────────────

// ActionExt holds Action-specific metadata.
// Action's Data/Capability dependencies are declared via ComponentDescriptor.RequiresData/RequiresCapability.
// Action's param Schema is auto-generated via ComponentDescriptor.ConfigZero.
type ActionExt struct{}

// ActionFactory creates an action executor from params.
// Returns any to avoid circular dependency — the actual type is dsl.ActionExecutor.
// The caller should type-assert the result to the expected interface.
type ActionFactory func(params map[string]any) (any, error)
