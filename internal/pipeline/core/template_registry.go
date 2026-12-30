package core

import (
	"sort"
	"sync"
)

// ─── Template Registry ───────────────────────────────────────────────────
// Templates are compositions (Rule/Scene/Pipeline), NOT atomic components.
// They live in a separate registry from ComponentRegistry.

type templateEntry struct {
	Descriptor TemplateDescriptor
	Factory    TemplateFactory
}

var (
	tmplRegistryMu sync.RWMutex
	tmplRegistry   = make(map[TemplateType]map[string]templateEntry)
	tmplAliases    = make(map[string]string) // alias → canonical name
)

func init() {
	for _, t := range []TemplateType{
		TemplateTypeRule, TemplateTypeScene, TemplateTypePipeline,
	} {
		tmplRegistry[t] = make(map[string]templateEntry)
	}
}

// RegisterTemplate registers a template with its descriptor and factory.
// If a template with the same type+name already exists, it is silently skipped (idempotent).
func RegisterTemplate(desc TemplateDescriptor, factory TemplateFactory) {
	tmplRegistryMu.Lock()
	defer tmplRegistryMu.Unlock()

	if _, exists := tmplRegistry[desc.Type][desc.Name]; exists {
		return // idempotent
	}

	tmplRegistry[desc.Type][desc.Name] = templateEntry{
		Descriptor: desc,
		Factory:    factory,
	}

	// Register aliases
	for _, alias := range desc.Aliases {
		if _, exists := tmplAliases[alias]; exists {
			continue
		}
		tmplAliases[alias] = desc.Name
	}
}

// GetTemplate retrieves a template descriptor by type and name (or alias).
func GetTemplate(typ TemplateType, name string) (TemplateDescriptor, bool) {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()

	// Try direct name lookup
	if entry, ok := tmplRegistry[typ][name]; ok {
		return entry.Descriptor, true
	}

	// Try alias lookup
	if canonical, ok := tmplAliases[name]; ok {
		if entry, ok := tmplRegistry[typ][canonical]; ok {
			return entry.Descriptor, true
		}
	}

	return TemplateDescriptor{}, false
}

// GetTemplateFactory retrieves a template factory by type and name (or alias).
func GetTemplateFactory(typ TemplateType, name string) (TemplateFactory, bool) {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()

	// Try direct name lookup
	if entry, ok := tmplRegistry[typ][name]; ok {
		return entry.Factory, true
	}

	// Try alias lookup
	if canonical, ok := tmplAliases[name]; ok {
		if entry, ok := tmplRegistry[typ][canonical]; ok {
			return entry.Factory, true
		}
	}

	return nil, false
}

// ListTemplates returns all template descriptors of a given type.
func ListTemplates(typ TemplateType) []TemplateDescriptor {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()

	result := make([]TemplateDescriptor, 0, len(tmplRegistry[typ]))
	for _, entry := range tmplRegistry[typ] {
		result = append(result, entry.Descriptor)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})

	return result
}

// TemplateCount returns the number of registered templates of a given type.
func TemplateCount(typ TemplateType) int {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()
	return len(tmplRegistry[typ])
}

// ResolveTemplateName resolves a name or alias to the canonical template name.
func ResolveTemplateName(typ TemplateType, name string) (string, bool) {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()

	if _, ok := tmplRegistry[typ][name]; ok {
		return name, true
	}
	if canonical, ok := tmplAliases[name]; ok {
		if _, ok := tmplRegistry[typ][canonical]; ok {
			return canonical, true
		}
	}
	return "", false
}

// ResetTemplateRegistry clears all registered templates (test isolation helper).
func ResetTemplateRegistry() {
	tmplRegistryMu.Lock()
	defer tmplRegistryMu.Unlock()

	for _, typ := range []TemplateType{
		TemplateTypeRule, TemplateTypeScene, TemplateTypePipeline,
	} {
		tmplRegistry[typ] = make(map[string]templateEntry)
	}
	tmplAliases = make(map[string]string)
}

// AllTemplates returns all template descriptors across all types.
func AllTemplates() []TemplateDescriptor {
	tmplRegistryMu.RLock()
	defer tmplRegistryMu.RUnlock()

	var result []TemplateDescriptor
	for _, typ := range []TemplateType{
		TemplateTypeRule, TemplateTypeScene, TemplateTypePipeline,
	} {
		for _, entry := range tmplRegistry[typ] {
			result = append(result, entry.Descriptor)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Type != result[j].Type {
			return result[i].Type < result[j].Type
		}
		return result[i].Name < result[j].Name
	})

	return result
}
