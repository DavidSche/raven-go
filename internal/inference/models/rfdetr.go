package models

import (
	"image"
	"strings"

	"github.com/DavidSche/raven-onnxruntime/vision"
	rfdetr "github.com/DavidSche/raven-onnxruntime/vision/rfdetr"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── RF-DETR Det ──────────────────────────────────────

type rfdetrDetPredictor struct {
	e            *rfdetr.DetEngine
	dynamicBatch bool
}

func (p *rfdetrDetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		out[i] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box}
	}
	return out, nil
}

func (p *rfdetrDetPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
	results, err := p.e.PredictBatch(imgs)
	if err != nil {
		return nil, err
	}
	out := make([][]vision.Detection, len(results))
	for i, batch := range results {
		out[i] = make([]vision.Detection, len(batch))
		for j, r := range batch {
			out[i][j] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box}
		}
	}
	return out, nil
}

func (p *rfdetrDetPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *rfdetrDetPredictor) Destroy() { p.e.Destroy() }

func newRfdetrDetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := rfdetr.DefaultDetConfig()
	detCfg.ModelPath = cfg.ModelPath
	detCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	detCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	detCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	detCfg.NumThreads = cfg.NumThreads
	detCfg.ConfThreshold = cfg.ConfThreshold
	detCfg.IOUThreshold = cfg.IOUThreshold
	detCfg.InputSize = cfg.InputSize
	detCfg.NumClasses = cfg.NumClasses
	detCfg.DynamicBatch = cfg.DynamicBatch
	detCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	detCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, detCfg.PreprocessConfig)
	engine, err := rfdetr.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &rfdetrDetPredictor{e: engine, dynamicBatch: detCfg.DynamicBatch}, nil
}

// ── RF-DETR Seg ──────────────────────────────────────

type rfdetrSegPredictor struct {
	e            *rfdetr.SegEngine
	dynamicBatch bool
}

func (p *rfdetrSegPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		out[i] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box, Mask: r.Mask}
	}
	return out, nil
}

func (p *rfdetrSegPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *rfdetrSegPredictor) Destroy() { p.e.Destroy() }

func newRfdetrSegPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := rfdetr.DefaultSegConfig()
	segCfg.ModelPath = cfg.ModelPath
	segCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	segCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	segCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	segCfg.NumThreads = cfg.NumThreads
	segCfg.ConfThreshold = cfg.ConfThreshold
	segCfg.IOUThreshold = cfg.IOUThreshold
	segCfg.MaskThreshold = resolveSegMaskThreshold(cfg, segCfg.MaskThreshold)
	segCfg.InputSize = cfg.InputSize
	segCfg.NumClasses = cfg.NumClasses
	segCfg.DynamicBatch = cfg.DynamicBatch
	segCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	segCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, segCfg.PreprocessConfig)
	engine, err := rfdetr.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &rfdetrSegPredictor{e: engine, dynamicBatch: segCfg.DynamicBatch}, nil
}

// ── RF-DETR Keypoint ─────────────────────────────────

type rfdetrKpPredictor struct{ e *rfdetr.KpEngine }

func (p *rfdetrKpPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		kps := make([]vision.KeyPoint, 0, len(r.KeyPoints))
		for _, kp := range r.KeyPoints {
			if !kp.Findable {
				continue
			}
			kps = append(kps, vision.KeyPoint{X: kp.X, Y: kp.Y, Score: kp.Score})
		}
		out[i] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box, KeyPoints: kps}
	}
	return out, nil
}
func (p *rfdetrKpPredictor) Destroy() { p.e.Destroy() }

func newRfdetrKpPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	kpCfg := rfdetr.DefaultKpConfig()
	kpCfg.ModelPath = cfg.ModelPath
	kpCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	kpCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	kpCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	kpCfg.NumThreads = cfg.NumThreads
	kpCfg.ConfThreshold = cfg.ConfThreshold
	kpCfg.IOUThreshold = cfg.IOUThreshold
	kpCfg.InputSize = cfg.InputSize
	kpCfg.NumClasses = cfg.NumClasses
	kpCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	kpCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, kpCfg.PreprocessConfig)
	engine, err := rfdetr.NewKpEngine(kpCfg)
	if err != nil {
		return nil, err
	}
	return &rfdetrKpPredictor{e: engine}, nil
}

// isRfdetrSegModel 路径嗅探：含 "seg" 走 seg 变体。
func isRfdetrSegModel(modelPath string) bool {
	base := strings.ToLower(modelPath)
	return strings.Contains(base, "rf-detr-seg") || strings.Contains(base, "rfdetr-seg")
}

func init() {
	// RF-DETR Det（路径嗅探：含 "seg" 走 seg 变体）
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "rf-detr", Label: "RF-DETR", Task: "detect",
			Description: "RF-DETR object detection (auto-detect seg variant by model path)", Order: 30},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			if isRfdetrSegModel(cfg.ModelPath) {
				return newRfdetrSegPredictor(cfg)
			}
			return newRfdetrDetPredictor(cfg)
		},
		"rfdetr",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "rf-detr-seg", Label: "RF-DETR Seg", Task: "segmentation",
			Description: "RF-DETR instance segmentation", Order: 31},
		newRfdetrSegPredictor,
		"rfdetr-seg",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "rf-detr-kp", Label: "RF-DETR Keypoint", Task: "pose",
			Description: "RF-DETR keypoint detection", Order: 32},
		newRfdetrKpPredictor,
		"rfdetr-kp", "rf-detr-keypoint",
	)
}
