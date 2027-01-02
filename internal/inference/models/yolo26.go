package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	yolo26 "github.com/DavidSche/raven-onnxruntime/vision/yolo26"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── YOLO26 Det ───────────────────────────────────────

type yolo26DetPredictor struct{ e *yolo26.DetEngine }

func (p *yolo26DetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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

func (p *yolo26DetPredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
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

func (p *yolo26DetPredictor) MaxBatch() int { return 1 }
func (p *yolo26DetPredictor) Destroy()      { p.e.Destroy() }

func newYolo26DetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := yolo26.DefaultDetConfig()
	detCfg.ModelPath = cfg.ModelPath
	detCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	detCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	detCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	detCfg.NumThreads = cfg.NumThreads
	detCfg.ConfThreshold = cfg.ConfThreshold
	detCfg.IOUThreshold = cfg.IOUThreshold
	detCfg.InputSize = cfg.InputSize
	detCfg.NumClasses = cfg.NumClasses
	detCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	detCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, detCfg.PreprocessConfig)
	engine, err := yolo26.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &yolo26DetPredictor{e: engine}, nil
}

// ── YOLO26 Seg ───────────────────────────────────────

type yolo26SegPredictor struct{ e *yolo26.SegEngine }

func (p *yolo26SegPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
func (p *yolo26SegPredictor) Destroy() { p.e.Destroy() }

func newYolo26SegPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := yolo26.DefaultSegConfig()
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
	segCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	segCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, segCfg.PreprocessConfig)
	engine, err := yolo26.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &yolo26SegPredictor{e: engine}, nil
}

// ── YOLO26 Pose ──────────────────────────────────────

type yolo26PosePredictor struct{ e *yolo26.PoseEngine }

func (p *yolo26PosePredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	return convertYolo26Pose(results), nil
}

func (p *yolo26PosePredictor) PredictBatch(imgs []image.Image, _ vision.Prompt) ([][]vision.Detection, error) {
	results, err := p.e.PredictBatch(imgs)
	if err != nil {
		return nil, err
	}
	out := make([][]vision.Detection, len(results))
	for i, batch := range results {
		out[i] = convertYolo26Pose(batch)
	}
	return out, nil
}

func (p *yolo26PosePredictor) MaxBatch() int { return 1 }
func (p *yolo26PosePredictor) Destroy()      { p.e.Destroy() }

func convertYolo26Pose(results []yolo26.PoseResult) []vision.Detection {
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		kps := make([]vision.KeyPoint, len(r.KeyPoints))
		for j, kp := range r.KeyPoints {
			kps[j] = vision.KeyPoint{X: kp.X, Y: kp.Y, Score: kp.Score}
		}
		out[i] = vision.Detection{ClassID: r.ClassID, Score: r.Score, Box: r.Box, KeyPoints: kps}
	}
	return out
}

func newYolo26PosePredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	poseCfg := yolo26.DefaultConfig()
	poseCfg.ModelPath = cfg.ModelPath
	poseCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	poseCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	poseCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	poseCfg.NumThreads = cfg.NumThreads
	poseCfg.ConfThreshold = cfg.ConfThreshold
	poseCfg.IOUThreshold = cfg.IOUThreshold
	poseCfg.InputSize = cfg.InputSize
	poseCfg.NumClasses = cfg.NumClasses
	poseCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	poseCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, poseCfg.PreprocessConfig)
	engine, err := yolo26.NewPoseEngine(poseCfg)
	if err != nil {
		return nil, err
	}
	return &yolo26PosePredictor{e: engine}, nil
}

// ── YOLO26 OBB ───────────────────────────────────────

type yolo26OBBPredictor struct{ e *yolo26.OBBEngine }

func (p *yolo26OBBPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img)
	if err != nil {
		return nil, err
	}
	out := make([]vision.Detection, len(results))
	for i, r := range results {
		corners := make([]vision.Corner, len(r.Corners))
		minX, minY := r.Corners[0].X, r.Corners[0].Y
		maxX, maxY := r.Corners[0].X, r.Corners[0].Y
		for j, c := range r.Corners {
			corners[j] = vision.Corner{X: c.X, Y: c.Y}
			if c.X < minX {
				minX = c.X
			}
			if c.Y < minY {
				minY = c.Y
			}
			if c.X > maxX {
				maxX = c.X
			}
			if c.Y > maxY {
				maxY = c.Y
			}
		}
		out[i] = vision.Detection{
			ClassID: r.ClassID, Score: r.Score,
			Box:     image.Rect(minX, minY, maxX, maxY),
			Corners: corners,
		}
	}
	return out, nil
}
func (p *yolo26OBBPredictor) Destroy() { p.e.Destroy() }

func newYolo26OBBPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	obbCfg := yolo26.DefaultConfig()
	obbCfg.ModelPath = cfg.ModelPath
	obbCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	obbCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	obbCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	obbCfg.NumThreads = cfg.NumThreads
	obbCfg.ConfThreshold = cfg.ConfThreshold
	obbCfg.IOUThreshold = cfg.IOUThreshold
	obbCfg.InputSize = cfg.InputSize
	// NumClasses: 仅当显式配置时才覆盖引擎默认。scanner 默认 80 是检测模型
	// 约定，OBB 模型通道数（类数+角度）远小于 80，直接覆盖会导致
	// parseCandidates 越界读取 output tensor → panic。0 表示使用引擎默认。
	if cfg.NumClasses > 0 {
		obbCfg.NumClasses = cfg.NumClasses
	}
	obbCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	obbCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, obbCfg.PreprocessConfig)
	engine, err := yolo26.NewOBBEngine(obbCfg)
	if err != nil {
		return nil, err
	}
	return &yolo26OBBPredictor{e: engine}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolo26", Label: "YOLO26", Task: "detect",
			Description: "YOLO26 object detection", Order: 20},
		newYolo26DetPredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolo26-seg", Label: "YOLO26 Seg", Task: "segmentation",
			Description: "YOLO26 instance segmentation", Order: 21},
		newYolo26SegPredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolo26-pose", Label: "YOLO26 Pose", Task: "pose",
			Description: "YOLO26 pose estimation", Order: 22},
		newYolo26PosePredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolo26-obb", Label: "YOLO26 OBB", Task: "obb",
			Description: "YOLO26 oriented bounding box", Order: 23},
		newYolo26OBBPredictor,
	)
}
