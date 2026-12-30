package pipeline

import "github.com/DavidSche/raven-go/internal/pipeline/core"

// RegisterBuiltins registers all built-in stage factories and rule types,
// then validates the registry for consistency.
// Call this once during application startup before constructing pipelines.
// Panics on inconsistency — fail fast at startup.
func RegisterBuiltins() {
	RegisterBuiltinStages()
	RegisterBuiltinRuleTypes()
	core.ValidateRegistry()
}
