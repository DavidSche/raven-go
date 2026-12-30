package core

import "github.com/DavidSche/raven-go/pkg/types"

// TemplateType identifies the type of a template composition.
type TemplateType string

const (
	TemplateTypeRule     TemplateType = "rule"
	TemplateTypeScene    TemplateType = "scene"    // future
	TemplateTypePipeline TemplateType = "pipeline" // future
)

// TemplateDescriptor describes a composition of components.
// Templates are NOT atomic components — they live in a separate TemplateRegistry.
type TemplateDescriptor struct {
	Type TemplateType `json:"type"`
	Name string       `json:"name"`

	Version       string `json:"version"`        // Template version, e.g. "1.0.0"
	SchemaVersion int    `json:"schema_version"` // Schema version

	Label       string `json:"label"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Icon        string `json:"icon"`

	// ── Data Layer (Pipeline Graph) ──
	ProvidesData []DataKey `json:"provides_data,omitempty"`
	RequiresData []DataKey `json:"requires_data,omitempty"`

	// ── Capability Layer (Marketplace) ──
	ProvidesCapability []CapabilityID `json:"provides_capability,omitempty"`
	RequiresCapability []CapabilityID `json:"requires_capability,omitempty"`

	// ── Schema ──
	ConfigZero any `json:"-"` // Config zero value, for GenerateSchema; nil = no params

	// ── RuleTemplate specific ──
	Aliases       []string `json:"aliases,omitempty"`
	EventType     string   `json:"event_type,omitempty"`
	EventPriority string   `json:"event_priority,omitempty"`
	TriggerEvent  string   `json:"trigger_event,omitempty"`
}

// TemplateFactory creates a Rule from template config.
// Same signature as current RuleTypeDescriptor.Factory.
type TemplateFactory func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule
