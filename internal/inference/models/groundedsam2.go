package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	groundedsam2 "github.com/DavidSche/raven-onnxruntime/vision/groundedsam2"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// groundedSAM2Predictor 包装 Grounded-SAM-2 分割引擎。
// captions 通过 vision.Prompt.Texts 传递（由 adapter 层从 cfg.Captions 注入）。
type groundedSAM2Predictor struct{ e *groundedsam2.SegEngine }

func (p *groundedSAM2Predictor) Predict(img image.Image, prompt vision.Prompt) ([]vision.Detection, error) {
	captions := prompt.Texts
	if len(captions) == 0 {
		captions = []string{"object"}
	}
	results, err := p.e.Predict(img, captions)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		out[i] = vision.Detection{
			ClassID:   r.ClassID,
			ClassName: r.ClassName,
			Score:     r.Score,
			Box:       r.Box,
			Mask:      r.Mask,
		}
	}
	return out, nil
}
func (p *groundedSAM2Predictor) Destroy() { p.e.Destroy() }

func newGroundedSAM2Predictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := groundedsam2.DefaultSegConfig()
	segCfg.ModelPath = cfg.ModelPath
	segCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	segCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	segCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	segCfg.NumThreads = cfg.NumThreads
	segCfg.ConfThreshold = cfg.ConfThreshold
	segCfg.InputSize = cfg.InputSize
	segCfg.MaxTextLen = cfg.MaxTextLen
	segCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	segCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, segCfg.PreprocessConfig)
	engine, err := groundedsam2.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &groundedSAM2Predictor{e: engine}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "grounded-sam2", Label: "Grounded SAM 2", Task: "segmentation",
			Description: "Grounded-SAM-2 open-vocabulary instance segmentation (GroundingDINO + SAM-2)", Order: 51},
		newGroundedSAM2Predictor,
		"grounded-sam-2", "gsam2", "groundedsam2",
	)
}
