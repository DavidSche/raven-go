package core

import (
	"fmt"
	"sort"
	"sync"
)

// ─── Component Registry ──────────────────────────────────────────────────
// Single source of truth for ALL atomic components (Stage/Trigger/Fact/Action).
// RegisterComponentStage/RegisterComponentTrigger/RegisterComponentFact/RegisterComponentAction are syntax sugar.
//
// During P0, these functions use distinct names to avoid conflicts with the
// existing stage_registry.go. In P1, the old functions will be removed and
// these will be renamed to the canonical names (RegisterStage, etc.).

type componentEntry struct {
	Descriptor ComponentDescriptor
	Factory    any // kind-specific: StageFactory / ActionFactory / nil (for Trigger/Fact)
}

var (
	compRegistryMu sync.RWMutex
	compRegistry   = make(map[ComponentKind]map[string]componentEntry)
)

func init() {
	for _, kind := range []ComponentKind{
		ComponentStage, ComponentTrigger, ComponentFact, ComponentAction,
	} {
		compRegistry[kind] = make(map[string]componentEntry)
	}
}

// RegisterComponent is the ONE AND ONLY registration function.
// All convenience wrappers call this.
// Errors are accumulated internally and surfaced via PopRegistrationErrors() / ValidateRegistry().
func RegisterComponent(desc ComponentDescriptor, factory any) {
	if err := validateComponentFactory(desc.Kind, factory); err != nil {
		compRegistryMu.Lock()
		registrationErrors = append(registrationErrors, fmt.Errorf("component %q: %w", desc.Name, err))
		compRegistryMu.Unlock()
		return
	}

	compRegistryMu.Lock()
	defer compRegistryMu.Unlock()

	if _, exists := compRegistry[desc.Kind][desc.Name]; exists {
		return // idempotent
	}

	compRegistry[desc.Kind][desc.Name] = componentEntry{
		Descriptor: desc,
		Factory:    factory,
	}
}

// GetComponent retrieves a component descriptor by kind and name.
func GetComponent(kind ComponentKind, name string) (ComponentDescriptor, bool) {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	entry, ok := compRegistry[kind][name]
	if !ok {
		return ComponentDescriptor{}, false
	}
	return entry.Descriptor, true
}

// GetComponentFactory retrieves a component factory by kind and name.
func GetComponentFactory(kind ComponentKind, name string) (any, bool) {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	entry, ok := compRegistry[kind][name]
	if !ok {
		return nil, false
	}
	return entry.Factory, true
}

// ListComponents returns all component descriptors of a given kind.
func ListComponents(kind ComponentKind) []ComponentDescriptor {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	result := make([]ComponentDescriptor, 0, len(compRegistry[kind]))
	for _, entry := range compRegistry[kind] {
		result = append(result, entry.Descriptor)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})

	return result
}

// AllComponents returns all component descriptors across all kinds.
func AllComponents() []ComponentDescriptor {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	var result []ComponentDescriptor
	for _, kind := range []ComponentKind{
		ComponentStage, ComponentTrigger, ComponentFact, ComponentAction,
	} {
		for _, entry := range compRegistry[kind] {
			result = append(result, entry.Descriptor)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		return result[i].Name < result[j].Name
	})

	return result
}

// ComponentCount returns the number of registered components of a given kind.
func ComponentCount(kind ComponentKind) int {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()
	return len(compRegistry[kind])
}

// ─── Convenience wrappers (syntax sugar only) ────────────────────────────
// M11/DEPRECATED: 以下 wrapper 函数为兼容期语法糖，删除于 2026-10-15。
// 迁移目标：调用方直接使用 RegisterComponent(ComponentDescriptor{Kind: ComponentStage, ...}, factory)。
// P0: Use distinct names to avoid conflicts with stage_registry.go.
// P1: Will rename to RegisterStage, RegisterTrigger, etc. after old code is removed.

// RegisterComponentStage registers a Stage component.
// Internally calls RegisterComponent.
// M2: 不再回写 legacy stage_registry，消除双向桥接。
// GetCatalog() 已支持从 ComponentRegistry 构建，GetRegisteredFactory 无外部调用方。
func RegisterComponentStage(desc ComponentDescriptor, factory StageFactory) {
	if desc.Kind != ComponentStage {
		desc.Kind = ComponentStage
	}
	if desc.Stage == nil {
		desc.Stage = &StageExt{}
	}
	RegisterComponent(desc, factory)
}

// dataKeysToStrings converts []DataKey to []string.
func dataKeysToStrings(keys []DataKey) []string {
	if len(keys) == 0 {
		return nil
	}
	result := make([]string, len(keys))
	for i, k := range keys {
		result[i] = string(k)
	}
	return result
}

// capabilityIDsToStrings converts []CapabilityID to []string.
func capabilityIDsToStrings(ids []CapabilityID) []string {
	if len(ids) == 0 {
		return nil
	}
	result := make([]string, len(ids))
	for i, id := range ids {
		result[i] = string(id)
	}
	return result
}

// RegisterComponentTrigger registers a Trigger component (no factory).
func RegisterComponentTrigger(desc ComponentDescriptor) {
	if desc.Kind != ComponentTrigger {
		desc.Kind = ComponentTrigger
	}
	RegisterComponent(desc, nil)
}

// RegisterComponentFact registers a Fact component (no factory).
func RegisterComponentFact(desc ComponentDescriptor) {
	if desc.Kind != ComponentFact {
		desc.Kind = ComponentFact
	}
	RegisterComponent(desc, nil)
}

// RegisterComponentAction registers an Action component with a factory.
func RegisterComponentAction(desc ComponentDescriptor, factory ActionFactory) {
	if desc.Kind != ComponentAction {
		desc.Kind = ComponentAction
	}
	RegisterComponent(desc, factory)
}

// GetComponentStageFactory retrieves a Stage factory by name from ComponentRegistry.
func GetComponentStageFactory(name string) (StageFactory, bool) {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	entry, ok := compRegistry[ComponentStage][name]
	if !ok {
		return nil, false
	}
	factory, ok := entry.Factory.(StageFactory)
	if !ok {
		return nil, false
	}
	return factory, true
}

// ComponentStageNames returns all registered stage names from ComponentRegistry.
func ComponentStageNames() []string {
	compRegistryMu.RLock()
	defer compRegistryMu.RUnlock()

	names := make([]string, 0, len(compRegistry[ComponentStage]))
	for name := range compRegistry[ComponentStage] {
		names = append(names, name)
	}
	return names
}

// ─── Validation ──────────────────────────────────────────────────────────

// ResetComponentRegistry clears all registered components (test isolation helper).
func ResetComponentRegistry() {
	compRegistryMu.Lock()
	defer compRegistryMu.Unlock()

	for _, kind := range []ComponentKind{
		ComponentStage, ComponentTrigger, ComponentFact, ComponentAction,
	} {
		compRegistry[kind] = make(map[string]componentEntry)
	}
}

// registrationErrors 记录注册时发现的编程错误，由 ValidateRegistry 表面化。
var registrationErrors []error

// registrationErrors returns and clears the accumulated registration errors.
func PopRegistrationErrors() []error {
	mu := &compRegistryMu // reuse component registry lock
	mu.Lock()
	defer mu.Unlock()
	errs := registrationErrors
	registrationErrors = nil
	return errs
}

// validateComponentFactory checks that the factory type matches the component kind.
func validateComponentFactory(kind ComponentKind, factory any) error {
	switch kind {
	case ComponentStage:
		if factory == nil {
			return fmt.Errorf("stage component must have a non-nil factory")
		}
		if _, ok := factory.(StageFactory); !ok {
			return fmt.Errorf("stage component factory must be StageFactory, got %T", factory)
		}
	case ComponentAction:
		if factory == nil {
			return fmt.Errorf("action component must have a non-nil factory")
		}
		if _, ok := factory.(ActionFactory); !ok {
			return fmt.Errorf("action component factory must be ActionFactory, got %T", factory)
		}
	case ComponentTrigger, ComponentFact:
		// Trigger and Fact have no factory
		if factory != nil {
			return fmt.Errorf("%s component must not have a factory, got %T", kind, factory)
		}
	}
	return nil
}
