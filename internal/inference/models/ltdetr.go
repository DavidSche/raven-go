package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	ltdetr "github.com/DavidSche/raven-onnxruntime/vision/ltdetr"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

type ltdetrDetPredictor struct {
	e            *ltdetr.DetEngine
	dynamicBatch bool
}

func (p *ltdetrDetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *ltdetrDetPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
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

func (p *ltdetrDetPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *ltdetrDetPredictor) Destroy() { p.e.Destroy() }

func newLtdetrDetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := ltdetr.DefaultDetConfig()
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
	engine, err := ltdetr.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &ltdetrDetPredictor{e: engine, dynamicBatch: detCfg.DynamicBatch}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "ltdetr", Label: "LTDETR", Task: "detect",
			Description: "Lightly Train Tiny LTDETR object detection", Order: 40},
		newLtdetrDetPredictor,
		"ltdetr-vitt", "ltdetr-vittplus", "ltdetr-vits",
	)
}
