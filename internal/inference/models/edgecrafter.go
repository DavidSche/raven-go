package models

import (
	"image"
	"strings"

	"github.com/DavidSche/raven-onnxruntime/vision"
	edgecrafter "github.com/DavidSche/raven-onnxruntime/vision/edgecrafter"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── EdgeCrafter Det ──────────────────────────────────

type edgecrafterDetPredictor struct {
	e            *edgecrafter.DetEngine
	dynamicBatch bool
}

func (p *edgecrafterDetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *edgecrafterDetPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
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

func (p *edgecrafterDetPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *edgecrafterDetPredictor) Destroy() { p.e.Destroy() }

func newEdgecrafterDetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := edgecrafter.DefaultDetConfig()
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
	engine, err := edgecrafter.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &edgecrafterDetPredictor{e: engine, dynamicBatch: detCfg.DynamicBatch}, nil
}

// ── EdgeCrafter Seg ──────────────────────────────────

type edgecrafterSegPredictor struct {
	e            *edgecrafter.SegEngine
	dynamicBatch bool
}

func (p *edgecrafterSegPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *edgecrafterSegPredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *edgecrafterSegPredictor) Destroy() { p.e.Destroy() }

func newEdgecrafterSegPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := edgecrafter.DefaultSegConfig()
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
	engine, err := edgecrafter.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &edgecrafterSegPredictor{e: engine, dynamicBatch: segCfg.DynamicBatch}, nil
}

// ── EdgeCrafter Pose ─────────────────────────────────

type edgecrafterPosePredictor struct {
	e            *edgecrafter.PoseEngine
	dynamicBatch bool
}

func (p *edgecrafterPosePredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		kps := make([]vision.KeyPoint, len(r.KeyPoints))
		for j, kp := range r.KeyPoints {
			kps[j] = vision.KeyPoint{X: kp.X, Y: kp.Y, Score: kp.Score}
		}
		out[i] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box, KeyPoints: kps}
	}
	return out, nil
}

func (p *edgecrafterPosePredictor) MaxBatch() int {
	if p.dynamicBatch {
		return 8
	}
	return 1
}
func (p *edgecrafterPosePredictor) Destroy() { p.e.Destroy() }

func newEdgecrafterPosePredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	poseCfg := edgecrafter.DefaultPoseConfig()
	poseCfg.ModelPath = cfg.ModelPath
	poseCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	poseCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	poseCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	poseCfg.NumThreads = cfg.NumThreads
	poseCfg.ConfThreshold = cfg.ConfThreshold
	poseCfg.IOUThreshold = cfg.IOUThreshold
	poseCfg.InputSize = cfg.InputSize
	poseCfg.NumClasses = cfg.NumClasses
	poseCfg.NumBodyPoints = cfg.NumBodyPoints
	poseCfg.NumSelect = cfg.NumSelect
	poseCfg.DynamicBatch = cfg.DynamicBatch
	poseCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	poseCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, poseCfg.PreprocessConfig)
	engine, err := edgecrafter.NewPoseEngine(poseCfg)
	if err != nil {
		return nil, err
	}
	return &edgecrafterPosePredictor{e: engine, dynamicBatch: poseCfg.DynamicBatch}, nil
}

// 路径嗅探 helper
func isEdgecrafterSegModel(modelPath string) bool {
	base := strings.ToLower(modelPath)
	return strings.Contains(base, "ecseg") || strings.Contains(base, "edgecrafter-seg")
}

func isEdgecrafterPoseModel(modelPath string) bool {
	base := strings.ToLower(modelPath)
	return strings.Contains(base, "ecpose") || strings.Contains(base, "edgecrafter-pose")
}

func init() {
	// EdgeCrafter（路径嗅探：含 pose/seg 走对应变体）
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "edgecrafter", Label: "EdgeCrafter", Task: "detect",
			Description: "EdgeCrafter object detection (auto-detect seg/pose variant by model path)", Order: 41},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			if isEdgecrafterPoseModel(cfg.ModelPath) {
				return newEdgecrafterPosePredictor(cfg)
			}
			if isEdgecrafterSegModel(cfg.ModelPath) {
				return newEdgecrafterSegPredictor(cfg)
			}
			return newEdgecrafterDetPredictor(cfg)
		},
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "edgecrafter-det", Label: "EdgeCrafter Det", Task: "detect",
			Description: "EdgeCrafter object detection", Order: 42},
		newEdgecrafterDetPredictor,
		"ecdet",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "edgecrafter-seg", Label: "EdgeCrafter Seg", Task: "segmentation",
			Description: "EdgeCrafter instance segmentation", Order: 43},
		newEdgecrafterSegPredictor,
		"ecseg",
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "edgecrafter-pose", Label: "EdgeCrafter Pose", Task: "pose",
			Description: "EdgeCrafter pose estimation", Order: 44},
		newEdgecrafterPosePredictor,
		"ecpose",
	)
}
