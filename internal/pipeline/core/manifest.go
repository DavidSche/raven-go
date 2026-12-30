package core

// ComponentManifest wraps a ComponentDescriptor with Marketplace publishing metadata.
// This is the unit of distribution for Marketplace — not the raw ComponentDescriptor.
type ComponentManifest struct {
	Descriptor       ComponentDescriptor `json:"descriptor"`
	MinEngineVersion string              `json:"min_engine_version,omitempty"`
	Author           string              `json:"author,omitempty"`
	License          string              `json:"license,omitempty"`
	Homepage         string              `json:"homepage,omitempty"`
	Changelog        string              `json:"changelog,omitempty"`
}

// TemplateManifest wraps a TemplateDescriptor with Marketplace publishing metadata.
type TemplateManifest struct {
	Descriptor       TemplateDescriptor `json:"descriptor"`
	MinEngineVersion string             `json:"min_engine_version,omitempty"`
	Author           string             `json:"author,omitempty"`
	License          string             `json:"license,omitempty"`
	Homepage         string             `json:"homepage,omitempty"`
	Changelog        string             `json:"changelog,omitempty"`
}
