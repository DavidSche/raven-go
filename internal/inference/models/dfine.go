package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/DavidSche/raven-onnxruntime/vision/dfine"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── D-FINE Det ──────────────────────────────────────

type dfineDetPredictor struct {
	e            *dfine.DetEngine
	dynamicBatch bool
}

func (p *dfineDetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *dfineDetPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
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

func (p *dfineDetPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}

func (p *dfineDetPredictor) Destroy() { p.e.Destroy() }

func newDfineDetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := dfine.DefaultDetConfig()
	detCfg.ModelPath = cfg.ModelPath
	detCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	detCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	detCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	detCfg.NumThreads = cfg.NumThreads
	detCfg.ConfThreshold = cfg.ConfThreshold
	detCfg.InputSize = cfg.InputSize
	detCfg.NumClasses = cfg.NumClasses
	detCfg.DynamicBatch = cfg.DynamicBatch
	detCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	detCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, detCfg.PreprocessConfig)
	engine, err := dfine.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &dfineDetPredictor{e: engine, dynamicBatch: detCfg.DynamicBatch}, nil
}

// ── D-FINE-seg Segmentation ─────────────────────────

type dfineSegPredictor struct {
	e            *dfine.SegEngine
	dynamicBatch bool
}

func (p *dfineSegPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *dfineSegPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
	results, err := p.e.PredictBatch(imgs)
	if err != nil {
		return nil, err
	}
	out := make([][]vision.Detection, len(results))
	for i, batch := range results {
		out[i] = make([]vision.Detection, len(batch))
		for j, r := range batch {
			out[i][j] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box, Mask: r.Mask}
		}
	}
	return out, nil
}

func (p *dfineSegPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}

func (p *dfineSegPredictor) Destroy() { p.e.Destroy() }

func newDfineSegPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := dfine.DefaultSegConfig()
	segCfg.ModelPath = cfg.ModelPath
	segCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	segCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	segCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	segCfg.NumThreads = cfg.NumThreads
	segCfg.ConfThreshold = cfg.ConfThreshold
	segCfg.MaskThreshold = resolveSegMaskThreshold(cfg, segCfg.MaskThreshold)
	segCfg.InputSize = cfg.InputSize
	segCfg.NumClasses = cfg.NumClasses
	segCfg.DynamicBatch = cfg.DynamicBatch
	segCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	segCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, segCfg.PreprocessConfig)
	engine, err := dfine.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &dfineSegPredictor{e: engine, dynamicBatch: segCfg.DynamicBatch}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{
			Value:       "dfine",
			Label:       "D-FINE",
			Task:        "detect",
			Description: "D-FINE detection (from D-FINE repo, supports 1-input and 2-input models)",
			Order:       40,
		},
		newDfineDetPredictor,
		"d-fine",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{
			Value:       "dfine-seg",
			Label:       "D-FINE-seg",
			Task:        "segmentation",
			Description: "D-FINE-seg instance segmentation with mask output",
			Order:       41,
		},
		newDfineSegPredictor,
		"d-fine-seg",
	)
}
