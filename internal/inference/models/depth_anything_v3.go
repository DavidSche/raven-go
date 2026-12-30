package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	depth_anything3 "github.com/DavidSche/raven-onnxruntime/vision/depth_anything3"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// depthAnythingV3Predictor 包装 Depth-Anything-V3 深度估计引擎。
// 实现 vision.DepthPredictor 接口（独立于 Predictor）。
type depthAnythingV3Predictor struct {
	e         *depth_anything3.Engine
	inputSize int
}

func (p *depthAnythingV3Predictor) PredictDepth(img image.Image) (*vision.DepthMap, error) {
	result, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	var minDepth, maxDepth float32 = 1e10, -1e10
	for _, v := range result.Depth {
		if v < minDepth {
			minDepth = v
		}
		if v > maxDepth {
			maxDepth = v
		}
	}
	return &vision.DepthMap{
		Depth:      result.Depth,
		Confidence: result.Confidence,
		Width:      result.Width,
		Height:     result.Height,
		MinDepth:   minDepth,
		MaxDepth:   maxDepth,
	}, nil
}

func (p *depthAnythingV3Predictor) Destroy() { p.e.Destroy() }

func newDepthAnythingV3Predictor(cfg *config.ModelConfig) (vision.DepthPredictor, error) {
	inputSize := cfg.InputSize
	if inputSize == 0 {
		inputSize = 518
	}
	// 确保 inputSize 是 14 的倍数（DA3 ViT patch size）
	if inputSize%14 != 0 {
		inputSize = (inputSize / 14) * 14
		if inputSize == 0 {
			inputSize = 518
		}
	}
	da3Cfg := depth_anything3.Config{
		ModelPath:          cfg.ModelPath,
		OnnxRuntimeLibPath: cfg.OnnxLibPath,
		InputHeight:        inputSize,
		InputWidth:         inputSize,
	}
	if cfg.UseCUDA != nil {
		da3Cfg.UseCuda = *cfg.UseCUDA
	}
	if cfg.UseCoreML != nil {
		da3Cfg.UseCoreML = *cfg.UseCoreML
	}
	if cfg.NumThreads > 0 {
		da3Cfg.NumThreads = cfg.NumThreads
	}
	engine, err := depth_anything3.NewEngine(da3Cfg)
	if err != nil {
		return nil, err
	}
	return &depthAnythingV3Predictor{e: engine, inputSize: inputSize}, nil
}

func init() {
	inference.RegisterDepthPredictor(
		inference.ModelMeta{Value: "depth-anything-v3", Label: "Depth Anything V3",
			Task: "depth", Description: "Monocular depth estimation", Order: 60},
		newDepthAnythingV3Predictor,
		"depth_anything_v3", "da3", "da3-small", "da3-base", "da3-large", "da3-giant",
	)
}
