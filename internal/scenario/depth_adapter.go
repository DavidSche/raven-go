package scenario

import (
	"image"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// M1: 将 inference.DepthEngine → core.DepthEngine 的适配器从 pipeline 根包移至此处，
// 使 pipeline 根包不再直接依赖 internal/inference。

// inferenceDepthProviderAdapter wraps *inference.Manager to satisfy core.DepthEngineProvider.
type inferenceDepthProviderAdapter struct {
	mgr *inference.Manager
}

// NewInferenceDepthProvider wraps an *inference.Manager as a core.DepthEngineProvider.
func NewInferenceDepthProvider(mgr *inference.Manager) core.DepthEngineProvider {
	if mgr == nil {
		return nil
	}
	return &inferenceDepthProviderAdapter{mgr: mgr}
}

func (a *inferenceDepthProviderAdapter) GetDepthEngine(modelKey string) core.DepthEngine {
	engine := a.mgr.GetDepthEngine(modelKey)
	if engine == nil {
		return nil
	}
	return &inferenceDepthEngineAdapter{engine: engine}
}

type inferenceDepthEngineAdapter struct {
	engine inference.DepthEngine
}

func (a *inferenceDepthEngineAdapter) PredictDepth(img image.Image) (*core.DepthResult, error) {
	result, err := a.engine.PredictDepth(img)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	return &core.DepthResult{
		Depth:    result.Depth,
		Width:    result.Width,
		Height:   result.Height,
		MinDepth: result.MinDepth,
		MaxDepth: result.MaxDepth,
	}, nil
}
