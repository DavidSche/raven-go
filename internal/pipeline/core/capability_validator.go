package core

import (
	"fmt"
)

// ─── Three-Level Validation (Data + Capability dual-layer) ───────────────
//
// Level 1: Registry — structural consistency (startup, fail-fast)
// Level 2: Package — cross-registry dependency completeness (scenario/pipeline save)
// Level 3: Runtime — actual data availability (per-frame)

// RegistryValidationIssue represents a single validation issue found during registry validation.
type RegistryValidationIssue struct {
	Severity string // "error" | "warning"
	Kind     string // "missing_data" | "missing_capability" | "missing_fact" | "missing_schema" | "duplicate" | "orphan"
	Target   string // component or template name
	Detail   string // human-readable detail
}

// ValidateRegistry performs extended registry-level validation.
// Level 1 (extended): structural consistency + schema completeness + duplicate detection.
// Returns issues instead of panicking, allowing callers to decide how to handle them.
func ValidateRegistry() []RegistryValidationIssue {
	regErrs := PopRegistrationErrors()
	issues := make([]RegistryValidationIssue, 0, len(regErrs))

	// 0. Registration errors — programming errors caught during RegisterComponent
	for _, regErr := range regErrs {
		issues = append(issues, RegistryValidationIssue{
			Severity: "error",
			Kind:     "registration_error",
			Target:   "component_registry",
			Detail:   regErr.Error(),
		})
	}

	// 1. Data dependency completeness
	issues = append(issues, validateDataDependenciesExtended()...)

	// 2. Capability dependency completeness
	issues = append(issues, validateCapabilityDependenciesExtended()...)

	// 3. Trigger → Fact reference integrity
	issues = append(issues, validateTriggerFactRefsExtended()...)

	// 4. Schema completeness — every component with ConfigZero should have a schema
	issues = append(issues, validateSchemaCompleteness()...)

	// M9: 删除 validateNoDuplicates 调用（RegisterComponent/RegisterTemplate 均幂等跳过重复注册，
	// 该函数遍历 AllComponents() 检测重复在逻辑上不可能命中，构成死代码）

	return issues
}

func validateDataDependenciesExtended() []RegistryValidationIssue {
	var issues []RegistryValidationIssue

	providedData := make(map[DataKey][]string)
	for _, comp := range AllComponents() {
		for _, dk := range comp.ProvidesData {
			providedData[dk] = append(providedData[dk], comp.Name)
		}
	}
	for _, tmpl := range AllTemplates() {
		for _, dk := range tmpl.ProvidesData {
			providedData[dk] = append(providedData[dk], tmpl.Name)
		}
	}

	for _, comp := range AllComponents() {
		for _, dk := range comp.RequiresData {
			if _, ok := providedData[dk]; !ok {
				issues = append(issues, RegistryValidationIssue{
					Severity: "error",
					Kind:     "missing_data",
					Target:   comp.Name,
					Detail:   fmt.Sprintf("requires data %q but no component provides it", dk),
				})
			}
		}
	}
	for _, tmpl := range AllTemplates() {
		for _, dk := range tmpl.RequiresData {
			if _, ok := providedData[dk]; !ok {
				issues = append(issues, RegistryValidationIssue{
					Severity: "error",
					Kind:     "missing_data",
					Target:   tmpl.Name,
					Detail:   fmt.Sprintf("requires data %q but no component provides it", dk),
				})
			}
		}
	}

	return issues
}

func validateCapabilityDependenciesExtended() []RegistryValidationIssue {
	var issues []RegistryValidationIssue

	providedCaps := make(map[CapabilityID][]string)
	for _, comp := range AllComponents() {
		for _, cap := range comp.ProvidesCapability {
			providedCaps[cap] = append(providedCaps[cap], comp.Name)
		}
	}
	for _, tmpl := range AllTemplates() {
		for _, cap := range tmpl.ProvidesCapability {
			providedCaps[cap] = append(providedCaps[cap], tmpl.Name)
		}
	}

	for _, comp := range AllComponents() {
		for _, reqCap := range comp.RequiresCapability {
			if !hasCapabilityProvider(reqCap, providedCaps) {
				issues = append(issues, RegistryValidationIssue{
					Severity: "error",
					Kind:     "missing_capability",
					Target:   comp.Name,
					Detail:   fmt.Sprintf("requires capability %q but no component provides it", reqCap),
				})
			}
		}
	}
	for _, tmpl := range AllTemplates() {
		for _, reqCap := range tmpl.RequiresCapability {
			if !hasCapabilityProvider(reqCap, providedCaps) {
				issues = append(issues, RegistryValidationIssue{
					Severity: "error",
					Kind:     "missing_capability",
					Target:   tmpl.Name,
					Detail:   fmt.Sprintf("requires capability %q but no component provides it", reqCap),
				})
			}
		}
	}

	return issues
}

func validateTriggerFactRefsExtended() []RegistryValidationIssue {
	var issues []RegistryValidationIssue

	factNames := make(map[string]bool)
	for _, comp := range ListComponents(ComponentFact) {
		factNames[comp.Name] = true
	}

	for _, comp := range ListComponents(ComponentTrigger) {
		if comp.Trigger == nil {
			continue
		}
		for _, ref := range comp.Trigger.Facts {
			if !factNames[ref.Name] {
				issues = append(issues, RegistryValidationIssue{
					Severity: "error",
					Kind:     "missing_fact",
					Target:   comp.Name,
					Detail:   fmt.Sprintf("references fact %q but no fact component with that name is registered", ref.Name),
				})
			}
		}
	}

	return issues
}

func validateSchemaCompleteness() []RegistryValidationIssue {
	var issues []RegistryValidationIssue

	for _, comp := range AllComponents() {
		if comp.ConfigZero != nil {
			// Has ConfigZero — schema should be generatable (no check needed, it auto-generates)
			continue
		}
		// No ConfigZero — warn if this component has no schema
		// This is a warning, not an error, since some components may not need config
		if len(comp.RequiresData) > 0 || len(comp.ProvidesData) > 0 {
			issues = append(issues, RegistryValidationIssue{
				Severity: "warning",
				Kind:     "missing_schema",
				Target:   comp.Name,
				Detail:   "component has data dependencies but no ConfigZero (schema will be empty)",
			})
		}
	}

	return issues
}

// hasCapabilityProvider checks if any provided capability matches the required one.
// "tracking.byte" satisfies "tracking" and "tracking.byte".
func hasCapabilityProvider(required CapabilityID, provided map[CapabilityID][]string) bool {
	for provCap := range provided {
		if provCap.Matches(required) {
			return true
		}
	}
	return false
}

// ValidateRegistryAndCheck runs ValidateRegistry and returns an error if any error-level issues are found.
// This is the non-panicking variant, preferred for all new code.
func ValidateRegistryAndCheck() error {
	issues := ValidateRegistry()
	for _, issue := range issues {
		if issue.Severity == "error" {
			return fmt.Errorf("registry validation failed: [%s] %s: %s", issue.Kind, issue.Target, issue.Detail)
		}
	}
	return nil
}

// ─── Level 2: Package Validation ─────────────────────────────────────────

// PackageValidationResult holds the result of a package-level validation.
type PackageValidationResult struct {
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// ValidatePackage validates that a specific set of components (a scenario/pipeline)
// satisfies all Data and Capability dependencies internally.
func ValidatePackage(componentNames []string) *PackageValidationResult {
	result := &PackageValidationResult{}

	providedData := make(map[DataKey]bool)
	providedCaps := make(map[CapabilityID]bool)

	for _, name := range componentNames {
		for _, kind := range []ComponentKind{ComponentStage, ComponentTrigger, ComponentFact, ComponentAction} {
			if desc, ok := GetComponent(kind, name); ok {
				for _, dk := range desc.ProvidesData {
					providedData[dk] = true
				}
				for _, cap := range desc.ProvidesCapability {
					providedCaps[cap] = true
				}
			}
		}
		for _, typ := range []TemplateType{TemplateTypeRule, TemplateTypeScene, TemplateTypePipeline} {
			if desc, ok := GetTemplate(typ, name); ok {
				for _, dk := range desc.ProvidesData {
					providedData[dk] = true
				}
				for _, cap := range desc.ProvidesCapability {
					providedCaps[cap] = true
				}
			}
		}
	}

	for _, name := range componentNames {
		for _, kind := range []ComponentKind{ComponentStage, ComponentTrigger, ComponentFact, ComponentAction} {
			if desc, ok := GetComponent(kind, name); ok {
				for _, dk := range desc.RequiresData {
					if !providedData[dk] {
						result.Errors = append(result.Errors,
							fmt.Sprintf("component %q requires data %q not provided by any selected component", name, dk))
					}
				}
				for _, cap := range desc.RequiresCapability {
					if !hasCapInSet(cap, providedCaps) {
						result.Errors = append(result.Errors,
							fmt.Sprintf("component %q requires capability %q not provided by any selected component", name, cap))
					}
				}
			}
		}
		for _, typ := range []TemplateType{TemplateTypeRule, TemplateTypeScene, TemplateTypePipeline} {
			if desc, ok := GetTemplate(typ, name); ok {
				for _, dk := range desc.RequiresData {
					if !providedData[dk] {
						result.Errors = append(result.Errors,
							fmt.Sprintf("template %q requires data %q not provided by any selected component", name, dk))
					}
				}
				for _, cap := range desc.RequiresCapability {
					if !hasCapInSet(cap, providedCaps) {
						result.Errors = append(result.Errors,
							fmt.Sprintf("template %q requires capability %q not provided by any selected component", name, cap))
					}
				}
			}
		}
	}

	return result
}

// hasCapInSet checks if any capability in the set matches the required one.
func hasCapInSet(required CapabilityID, provided map[CapabilityID]bool) bool {
	for provCap := range provided {
		if provCap.Matches(required) {
			return true
		}
	}
	return false
}

// ─── Level 3: Runtime Validation ─────────────────────────────────────────

// RuntimeDataAvailability checks if the currently available data satisfies
// the requirements of a component. Used per-frame at runtime.
func RuntimeDataAvailability(availableData []DataKey, requiredData []DataKey) []string {
	availSet := make(map[DataKey]bool, len(availableData))
	for _, dk := range availableData {
		availSet[dk] = true
	}

	var missing []string
	for _, dk := range requiredData {
		if !availSet[dk] {
			missing = append(missing, string(dk))
		}
	}
	return missing
}
