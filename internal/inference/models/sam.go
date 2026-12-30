package models

import (
	"fmt"
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/DavidSche/raven-onnxruntime/vision/efficientsam3"
	"github.com/DavidSche/raven-onnxruntime/vision/sam3"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── SAM3 ─────────────────────────────────────────────
//
// SAM3 是交互式分割模型（两阶段：EncodeImage + Decode(points)）。
// Predictor.Predict 用图像中心点作为默认提示，封装为单次调用。
// 交互式场景未来应使用独立接口（InteractiveSegmentor），此处仅为兼容现有 Engine 接口。

type sam3Predictor struct{ e *sam3.Engine }

func (p *sam3Predictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	ctx, err := p.e.EncodeImage(img)
	if err != nil {
		return nil, fmt.Errorf("SAM3 encode image failed: %w", err)
	}
	defer ctx.Destroy()

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	points := []sam3.Point{
		{X: float32(w) / 2, Y: float32(h) / 2, Label: sam3.LabelForeground},
	}
	maskImg, score, err := ctx.Decode(points)
	if err != nil {
		return nil, fmt.Errorf("SAM3 decode failed: %w", err)
	}
	var mask *image.Gray
	if g, ok := maskImg.(*image.Gray); ok {
		mask = g
	}
	return []vision.Detection{{
		ClassID: 0, ClassName: "segment", Score: score, Box: bounds, Mask: mask,
	}}, nil
}
func (p *sam3Predictor) Destroy() { p.e.Destroy() }

func newSam3Predictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	sam3Cfg := sam3.DefaultConfig()
	sam3Cfg.ModelPath = cfg.ModelPath
	sam3Cfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	sam3Cfg.UseCuda = inference.ResolveUseCUDA(cfg)
	sam3Cfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	sam3Cfg.NumThreads = cfg.NumThreads
	sam3Cfg.ApiVersion = inference.ResolveApiVersion(cfg)
	engine, err := sam3.NewEngine(sam3Cfg)
	if err != nil {
		return nil, err
	}
	return &sam3Predictor{e: engine}, nil
}

// ── EfficientSAM3 ────────────────────────────────────

type efficientSam3Predictor struct{ e *efficientsam3.Engine }

func (p *efficientSam3Predictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	ctx, err := p.e.EncodeImage(img)
	if err != nil {
		return nil, fmt.Errorf("EfficientSAM3 encode image failed: %w", err)
	}
	defer ctx.Destroy()

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	points := []efficientsam3.Point{
		{X: float32(w) / 2, Y: float32(h) / 2, Label: efficientsam3.LabelForeground},
	}
	maskImg, score, err := ctx.Decode(points)
	if err != nil {
		return nil, fmt.Errorf("EfficientSAM3 decode failed: %w", err)
	}
	var mask *image.Gray
	if g, ok := maskImg.(*image.Gray); ok {
		mask = g
	}
	return []vision.Detection{{
		ClassID: 0, ClassName: "segment", Score: score, Box: bounds, Mask: mask,
	}}, nil
}
func (p *efficientSam3Predictor) Destroy() { p.e.Destroy() }

func newEfficientSam3Predictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	esam3Cfg := efficientsam3.DefaultConfig()
	esam3Cfg.ModelPath = cfg.ModelPath
	esam3Cfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	esam3Cfg.UseCuda = inference.ResolveUseCUDA(cfg)
	esam3Cfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	esam3Cfg.NumThreads = cfg.NumThreads
	esam3Cfg.ApiVersion = inference.ResolveApiVersion(cfg)
	engine, err := efficientsam3.NewEngine(esam3Cfg)
	if err != nil {
		return nil, err
	}
	return &efficientSam3Predictor{e: engine}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "sam3", Label: "SAM3", Task: "segmentation",
			Description: "SAM3 interactive segmentation (RMP model package)", Order: 52},
		newSam3Predictor,
		"sam-3",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "efficientsam3", Label: "EfficientSAM3", Task: "segmentation",
			Description: "EfficientSAM3 lightweight interactive segmentation (RMP model package)", Order: 53},
		newEfficientSam3Predictor,
		"efficient-sam3", "esam3",
	)
}
