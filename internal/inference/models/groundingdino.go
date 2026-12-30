package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	gdino "github.com/DavidSche/raven-onnxruntime/vision/groundingdino"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// groundingDINOPredictor 包装 GroundingDINO 检测引擎。
// captions 通过 vision.Prompt.Texts 传递（由 adapter 层从 cfg.Captions 注入）。
type groundingDINOPredictor struct{ e *gdino.DetEngine }

func (p *groundingDINOPredictor) Predict(img image.Image, prompt vision.Prompt) ([]vision.Detection, error) {
	captions := prompt.Texts
	if len(captions) == 0 {
		captions = []string{"object"} // 默认提示词
	}
	results, err := p.e.Predict(img, captions)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		out[i] = vision.Detection{
			ClassID:   r.ClassID,
			ClassName: r.ClassName, // 开放词汇模型直接填充
			Score:     r.Score,
			Box:       r.Box,
		}
	}
	return out, nil
}
func (p *groundingDINOPredictor) Destroy() { p.e.Destroy() }

func newGroundingDINOPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	dinoCfg := gdino.DefaultConfig()
	dinoCfg.ModelPath = cfg.ModelPath
	dinoCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	dinoCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	dinoCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	dinoCfg.NumThreads = cfg.NumThreads
	dinoCfg.ConfThreshold = cfg.ConfThreshold
	dinoCfg.InputSize = cfg.InputSize
	dinoCfg.MaxTextLen = cfg.MaxTextLen
	dinoCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	dinoCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, dinoCfg.PreprocessConfig)
	engine, err := gdino.NewDetEngine(dinoCfg)
	if err != nil {
		return nil, err
	}
	return &groundingDINOPredictor{e: engine}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "groundingdino", Label: "GroundingDINO", Task: "detect",
			Description: "GroundingDINO open-vocabulary object detection", Order: 50},
		newGroundingDINOPredictor,
		"grounding-dino", "gdino",
	)
}
