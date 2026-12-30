package core

import (
	"sort"
)

// ─── StageCatalog (API response structure) ──────────────────────────────
// m14: 删除与下方重复的注释，确保注释与声明紧邻。
// StageCatalog is the response structure for GET /api/v1/pipeline/stages.
// It wraps ComponentRegistry data in the legacy response format for API compatibility.
// M11/DEPRECATED: StageCatalog 与 StageDescriptor 为 API 兼容保留的 legacy 类型，
// 删除于 2026-10-15。迁移目标：API 直接返回 ComponentDescriptor 列表。
type StageCatalog struct {
	Version string            `json:"version"`
	Stages  []StageDescriptor `json:"stages"`
}

// Find returns the StageDescriptor with the given name, or nil.
func (c *StageCatalog) Find(name string) *StageDescriptor {
	for i := range c.Stages {
		if c.Stages[i].Name == name {
			return &c.Stages[i]
		}
	}
	return nil
}

// StageDescriptor is the legacy descriptor type, kept for API response compatibility.
// New code should use ComponentDescriptor instead.
type StageDescriptor struct {
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	SchemaVersion int      `json:"schema_version"`
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	Kind          string   `json:"kind"`
	Category      string   `json:"category"`
	Tags          []string `json:"tags,omitempty"`
	Inputs        []string `json:"inputs,omitempty"`
	Outputs       []string `json:"outputs,omitempty"`
	Capabilities  []string `json:"capabilities,omitempty"`
}

// GetCatalog returns the StageCatalog, building and caching it on first call.
// M2: Legacy registry removed — always builds from ComponentRegistry.
func GetCatalog() *StageCatalog {
	catalog := &StageCatalog{Version: "1.0.0"}

	components := ListComponents(ComponentStage)
	for _, c := range components {
		catalog.Stages = append(catalog.Stages, StageDescriptor{
			Name:          c.Name,
			Version:       c.Version,
			SchemaVersion: c.SchemaVersion,
			Label:         c.Label,
			Description:   c.Description,
			Kind:          string(c.Kind),
			Category:      c.Category,
			Inputs:        dataKeysToStrings(c.RequiresData),
			Outputs:       dataKeysToStrings(c.ProvidesData),
			Capabilities:  capabilityIDsToStrings(c.ProvidesCapability),
		})
	}

	sort.Slice(catalog.Stages, func(i, j int) bool {
		ci := categoryOrder(catalog.Stages[i].Category)
		cj := categoryOrder(catalog.Stages[j].Category)
		if ci != cj {
			return ci < cj
		}
		return catalog.Stages[i].Name < catalog.Stages[j].Name
	})

	return catalog
}

func categoryOrder(cat string) int {
	switch StageCategory(cat) {
	case CategoryInput:
		return 0
	case CategoryProcessing:
		return 1
	case CategoryAnalytics:
		return 2
	case CategoryOutput:
		return 3
	default:
		return 99
	}
}
