package models

import "github.com/DavidSche/raven-go/internal/config"

// resolveSegMaskThreshold returns the configured sigmoid-mask binarization
// threshold, falling back to the engine DefaultSegConfig value when the field
// is unset (zero). Grounded-SAM-2 is intentionally excluded: its engine applies
// a logit threshold with a 0.0 default rather than a probability threshold.
func resolveSegMaskThreshold(cfg *config.ModelConfig, fallback float32) float32 {
	if cfg != nil && cfg.MaskThreshold > 0 {
		return cfg.MaskThreshold
	}
	return fallback
}
