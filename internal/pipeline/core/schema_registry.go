package core

import (
	"encoding/json"
	"fmt"
	"sync"
)

// ─── SchemaRegistry V2 — (domain, kind, name) 三键索引 ──────────────────
// 支持 Component 和 Template 的 Schema 独立管理
// domain: "component" | "template"
// kind:   "stage" | "trigger" | "fact" | "action" | "rule" | ...
// name:   component/template name

// SchemaEntry stores a JSON Schema with its indexing keys.
type SchemaEntry struct {
	Domain  string          `json:"domain"`  // "component" | "template"
	Kind    string          `json:"kind"`    // "stage" | "trigger" | "fact" | "action" | ...
	Name    string          `json:"name"`    // component/template name
	Version int             `json:"version"` // schema version
	Schema  json.RawMessage `json:"schema"`
}

// SchemaRegistry — 启动时预生成所有 Schema 并缓存
// API 请求直接返回缓存，零反射开销
// 使用 (domain, kind, name) 三键索引，避免同名跨 Kind 静默覆盖。
type SchemaRegistry struct {
	mu      sync.RWMutex
	entries map[SchemaKey]SchemaEntry // (domain, kind, name) → SchemaEntry
}

// SchemaKey is the composite key for schema lookup.
type SchemaKey struct {
	Domain string
	Kind   string
	Name   string
}

// NewSchemaRegistry — 启动时构建，遍历所有已注册 Config 类型生成 Schema
// configTypes: map[stageName]ConfigZeroValue，如 {"speed_estimator": SpeedEstimatorConfig{}}
func NewSchemaRegistry(configTypes map[string]any) (*SchemaRegistry, error) {
	r := &SchemaRegistry{
		entries: make(map[SchemaKey]SchemaEntry, len(configTypes)),
	}

	for name, cfgType := range configTypes {
		schema, err := GenerateSchema(cfgType)
		if err != nil {
			return nil, fmt.Errorf("failed to generate schema for %q: %w", name, err)
		}

		key := SchemaKey{Domain: "component", Kind: "stage", Name: name}
		r.entries[key] = SchemaEntry{
			Domain:  "component",
			Kind:    "stage",
			Name:    name,
			Version: 1,
			Schema:  schema,
		}
	}

	return r, nil
}

// GetByDomainKindName — V2 lookup by (domain, kind, name) three-key index.
func (r *SchemaRegistry) GetByDomainKindName(domain, kind, name string) (SchemaEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	key := SchemaKey{Domain: domain, Kind: kind, Name: name}
	entry, ok := r.entries[key]
	return entry, ok
}
