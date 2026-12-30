package simulation

import (
	"image"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// ─── SimDepthProvider ────────────────────────────────────────────────────
//
// SimDepthProvider 为仿真提供模拟深度估计能力。
// 它不执行真正的深度推理，而是生成一个均匀深度值的深度图，
// 使得 ProximityStage 和 DepthStage 可以在仿真中正常运行。

// SimDepthProvider 实现 core.DepthEngineProvider 接口。
type SimDepthProvider struct{}

// NewSimDepthProvider 创建 SimDepthProvider。
func NewSimDepthProvider() *SimDepthProvider {
	return &SimDepthProvider{}
}

// GetDepthEngine 返回模拟深度引擎。
func (p *SimDepthProvider) GetDepthEngine(modelKey string) core.DepthEngine {
	return &SimDepthEngine{
		modelKey: modelKey,
	}
}

// ─── SimDepthEngine ──────────────────────────────────────────────────────

// SimDepthEngine 实现 core.DepthEngine 接口（仿真版本）。
type SimDepthEngine struct {
	modelKey string
}

// PredictDepth 生成模拟深度图。
// 它创建一张与输入图像同尺寸的深度图，所有像素使用统一的 depth = 0.5 值。
func (e *SimDepthEngine) PredictDepth(img image.Image) (*core.DepthResult, error) {
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	if w <= 0 || h <= 0 {
		w = 640
		h = 480
	}

	// 生成均匀深度图：所有像素 depth = 0.5，范围 [0, 1]
	depthMap := make([]float32, w*h)
	for i := range depthMap {
		depthMap[i] = 0.5
	}

	return &core.DepthResult{
		Depth:    depthMap,
		Width:    w,
		Height:   h,
		MinDepth: 0,
		MaxDepth: 1,
	}, nil
}
