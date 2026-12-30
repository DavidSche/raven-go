package pipeline

import (
	"time"

	"github.com/DavidSche/raven-go/internal/config"
)

func runtimeOverlayMaxAge(pipeline *config.PipelineConfig) time.Duration {
	if pipeline != nil && pipeline.OverlayMaxAgeMs > 0 {
		return time.Duration(pipeline.OverlayMaxAgeMs) * time.Millisecond
	}
	return defaultOverlayMaxAge
}

func runtimePanicBreakerThreshold(pipeline *config.PipelineConfig) int32 {
	if pipeline != nil && pipeline.PanicBreakerThreshold > 0 {
		return int32(pipeline.PanicBreakerThreshold)
	}
	return defaultPanicBreakerThreshold
}
