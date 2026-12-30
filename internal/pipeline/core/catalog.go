package core

import "sort"

// ─── Catalog ─────────────────────────────────────────────────────────────
// Unified catalog for all components and templates, with filtering and pagination.

// CatalogQuery specifies filtering and pagination for catalog queries.
type CatalogQuery struct {
	Kind   ComponentKind `json:"kind,omitempty"`   // Filter by component kind (stage/trigger/fact/action)
	Type   TemplateType  `json:"type,omitempty"`   // Filter by template type (rule/scene/pipeline)
	Offset int           `json:"offset,omitempty"` // Pagination offset (shared fallback for both lists)
	Limit  int           `json:"limit,omitempty"`  // Pagination limit (0 = all; shared fallback for both lists)

	// m20: 各列表独立分页——当以下字段非零时覆盖 Offset/Limit 的共享值，
	// 解决 components 与 templates 长度不同时共用 offset/limit 的语义问题。
	ComponentOffset int `json:"component_offset,omitempty"` // Component-specific offset (overrides Offset)
	ComponentLimit  int `json:"component_limit,omitempty"`  // Component-specific limit (overrides Limit)
	TemplateOffset  int `json:"template_offset,omitempty"`  // Template-specific offset (overrides Offset)
	TemplateLimit   int `json:"template_limit,omitempty"`   // Template-specific limit (overrides Limit)
}

// Catalog is the unified response structure for GET /api/v1/catalog.
type Catalog struct {
	Version      string                `json:"version"`
	Components   []ComponentDescriptor `json:"components,omitempty"`
	Templates    []TemplateDescriptor  `json:"templates,omitempty"`
	Capabilities []CapabilityEntry     `json:"capabilities,omitempty"`
	Relations    []Relation            `json:"relations,omitempty"`
	Total        CatalogTotal          `json:"total"`
}

// CatalogTotal holds total counts for pagination (before offset/limit applied).
type CatalogTotal struct {
	Components   int `json:"components"`
	Templates    int `json:"templates"`
	Capabilities int `json:"capabilities"`
}

// CapabilityEntry describes a capability and its provider/consumer components.
type CapabilityEntry struct {
	ID        CapabilityID `json:"id"`
	Providers []string     `json:"providers,omitempty"` // Component names that provide this capability
	Consumers []string     `json:"consumers,omitempty"` // Component names that require this capability
}

// Relation describes a data-flow or capability dependency between components.
type Relation struct {
	Source string `json:"source"` // Provider component name
	Target string `json:"target"` // Consumer component name
	Key    string `json:"key"`    // DataKey or CapabilityID
	Type   string `json:"type"`   // "data" or "capability"
}

// BuildComponentCatalog builds a unified catalog from ComponentRegistry + TemplateRegistry.
// Supports filtering by kind/type and pagination.
// M11/DEPRECATED: 函数名前缀 "BuildComponent" 为兼容期避免冲突保留，删除于 2026-10-15。
// 迁移目标：legacy BuildCatalog 移除后本函数重命名为 BuildCatalog。
// P0: Named BuildComponentCatalog to avoid conflict with existing BuildCatalog in stage_registry.go.
// P1: Will be renamed to BuildCatalog after old code is removed.
func BuildComponentCatalog(query CatalogQuery) *Catalog {
	// Collect components
	components := filterComponents(query.Kind)
	componentsTotal := len(components)

	// Collect templates
	templates := filterTemplates(query.Type)
	templatesTotal := len(templates)

	// Build capability index
	capabilities := buildCapabilityIndex()

	// Build relation graph
	relations := buildRelations()

	// Apply pagination — m20: 各列表独立分页，解决共用 offset/limit 语义问题
	compOffset, compLimit := resolvePagination(query.Offset, query.Limit, query.ComponentOffset, query.ComponentLimit)
	tmplOffset, tmplLimit := resolvePagination(query.Offset, query.Limit, query.TemplateOffset, query.TemplateLimit)
	components = paginateSlice(components, compOffset, compLimit)
	templates = paginateSlice(templates, tmplOffset, tmplLimit)

	return &Catalog{
		Version:      "2.0.0",
		Components:   components,
		Templates:    templates,
		Capabilities: capabilities,
		Relations:    relations,
		Total: CatalogTotal{
			Components:   componentsTotal,
			Templates:    templatesTotal,
			Capabilities: len(capabilities),
		},
	}
}

// filterComponents returns component descriptors filtered by kind.
// If kind is empty, returns all components.
func filterComponents(kind ComponentKind) []ComponentDescriptor {
	if kind != "" {
		return ListComponents(kind)
	}
	return AllComponents()
}

// filterTemplates returns template descriptors filtered by type.
// If typ is empty, returns all templates.
func filterTemplates(typ TemplateType) []TemplateDescriptor {
	if typ != "" {
		return ListTemplates(typ)
	}
	return AllTemplates()
}

// buildCapabilityIndex builds the capability index from all registered components and templates.
func buildCapabilityIndex() []CapabilityEntry {
	index := make(map[CapabilityID]*CapabilityEntry)

	// Scan components for capabilities
	for _, comp := range AllComponents() {
		for _, cap := range comp.ProvidesCapability {
			if _, ok := index[cap]; !ok {
				index[cap] = &CapabilityEntry{ID: cap}
			}
			index[cap].Providers = append(index[cap].Providers, comp.Name)
		}
		for _, cap := range comp.RequiresCapability {
			if _, ok := index[cap]; !ok {
				index[cap] = &CapabilityEntry{ID: cap}
			}
			index[cap].Consumers = append(index[cap].Consumers, comp.Name)
		}
	}

	// Scan templates for capabilities
	for _, tmpl := range AllTemplates() {
		for _, cap := range tmpl.ProvidesCapability {
			if _, ok := index[cap]; !ok {
				index[cap] = &CapabilityEntry{ID: cap}
			}
			index[cap].Providers = append(index[cap].Providers, tmpl.Name)
		}
		for _, cap := range tmpl.RequiresCapability {
			if _, ok := index[cap]; !ok {
				index[cap] = &CapabilityEntry{ID: cap}
			}
			index[cap].Consumers = append(index[cap].Consumers, tmpl.Name)
		}
	}

	// Sort by capability ID
	result := make([]CapabilityEntry, 0, len(index))
	for _, entry := range index {
		result = append(result, *entry)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

// buildRelations builds the data-flow and capability dependency graph.
// m20: 已优化——预构建 dataKey→[]provider 与 capabilityID→[]provider 反向索引，
// 将查找从 O(n²~n³) 降为 O(n×k)（k 为平均 Requires 条目数）。
func buildRelations() []Relation {
	allComps := AllComponents()
	allTmpls := AllTemplates()

	// ── 预构建反向索引 ──
	dataProviders := make(map[DataKey][]string)     // dataKey → provider names
	capProviders := make(map[CapabilityID][]string) // capabilityID → provider names

	for _, comp := range allComps {
		for _, d := range comp.ProvidesData {
			dataProviders[d] = append(dataProviders[d], comp.Name)
		}
		for _, c := range comp.ProvidesCapability {
			capProviders[c] = append(capProviders[c], comp.Name)
		}
	}

	var relations []Relation

	// ── 组件侧：O(n×k) 查找 ──
	for _, comp := range allComps {
		for _, reqData := range comp.RequiresData {
			for _, providerName := range dataProviders[reqData] {
				relations = append(relations, Relation{
					Source: providerName,
					Target: comp.Name,
					Key:    string(reqData),
					Type:   "data",
				})
			}
		}
		for _, reqCap := range comp.RequiresCapability {
			for _, providerName := range capProviders[reqCap] {
				relations = append(relations, Relation{
					Source: providerName,
					Target: comp.Name,
					Key:    string(reqCap),
					Type:   "capability",
				})
			}
		}
	}

	// ── 模板侧：O(m×k) 查找 ──
	for _, tmpl := range allTmpls {
		for _, reqData := range tmpl.RequiresData {
			for _, providerName := range dataProviders[reqData] {
				relations = append(relations, Relation{
					Source: providerName,
					Target: tmpl.Name,
					Key:    string(reqData),
					Type:   "data",
				})
			}
		}
		for _, reqCap := range tmpl.RequiresCapability {
			for _, providerName := range capProviders[reqCap] {
				relations = append(relations, Relation{
					Source: providerName,
					Target: tmpl.Name,
					Key:    string(reqCap),
					Type:   "capability",
				})
			}
		}
	}

	return relations
}

// resolvePagination resolves per-list pagination overrides against the shared fallback.
// m20: 当 specific 字段非零时覆盖 shared 字段，实现各列表独立分页。
func resolvePagination(sharedOffset, sharedLimit, specificOffset, specificLimit int) (offset, limit int) {
	offset = sharedOffset
	if specificOffset != 0 {
		offset = specificOffset
	}
	limit = sharedLimit
	if specificLimit != 0 {
		limit = specificLimit
	}
	return offset, limit
}

// paginateSlice applies offset/limit pagination to a slice.
func paginateSlice[T any](items []T, offset, limit int) []T {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(items) {
		return nil
	}
	items = items[offset:]
	if limit > 0 && limit < len(items) {
		items = items[:limit]
	}
	return items
}
