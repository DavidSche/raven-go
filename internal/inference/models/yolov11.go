package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	yolov11 "github.com/DavidSche/raven-onnxruntime/vision/yolov11"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── YOLOv11 Det ──────────────────────────────────────

type yolov11DetPredictor struct{ e *yolov11.DetEngine }

func (p *yolov11DetPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
func (p *yolov11DetPredictor) Destroy() { p.e.Destroy() }

func newYolov11DetPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	detCfg := yolov11.DefaultDetConfig()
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
	engine, err := yolov11.NewDetEngine(detCfg)
	if err != nil {
		return nil, err
	}
	return &yolov11DetPredictor{e: engine}, nil
}

// ── YOLOv11 Seg ──────────────────────────────────────

type yolov11SegPredictor struct{ e *yolov11.SegEngine }

func (p *yolov11SegPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
func (p *yolov11SegPredictor) Destroy() { p.e.Destroy() }

func newYolov11SegPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	segCfg := yolov11.DefaultSegConfig()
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
	engine, err := yolov11.NewSegEngine(segCfg)
	if err != nil {
		return nil, err
	}
	return &yolov11SegPredictor{e: engine}, nil
}

// ── YOLOv11 Pose ─────────────────────────────────────

type yolov11PosePredictor struct{ e *yolov11.PoseEngine }

func (p *yolov11PosePredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
func (p *yolov11PosePredictor) Destroy() { p.e.Destroy() }

func newYolov11PosePredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	poseCfg := yolov11.DefaultPoseConfig()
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
	engine, err := yolov11.NewPoseEngine(poseCfg)
	if err != nil {
		return nil, err
	}
	return &yolov11PosePredictor{e: engine}, nil
}

// ── YOLOv11 OBB（旋转框检测）──────────────────────────

type yolov11OBBPredictor struct{ e *yolov11.OBBEngine }

func (p *yolov11OBBPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
			Box:     image.Rect(minX, minY, maxX, maxY), // 外接水平框（与 yolo26-obb 一致）
			Corners: corners,                            // 旋转框四顶点
		}
	}
	return out, nil
}
func (p *yolov11OBBPredictor) Destroy() { p.e.Destroy() }

func newYolov11OBBPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	obbCfg := yolov11.DefaultOBBConfig()
	obbCfg.ModelPath = cfg.ModelPath
	obbCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	obbCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	obbCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	obbCfg.NumThreads = cfg.NumThreads
	obbCfg.ConfThreshold = cfg.ConfThreshold
	obbCfg.IOUThreshold = cfg.IOUThreshold
	obbCfg.InputSize = cfg.InputSize
	// NumClasses: 仅当显式配置时才覆盖引擎默认（15）。scanner 默认 80 是
	// 检测模型约定，OBB 模型通道数（类数+角度）远小于 80，若直接覆盖会导致
	// parseCandidates 越界读取 output tensor → panic。0 表示使用引擎默认。
	if cfg.NumClasses > 0 {
		obbCfg.NumClasses = cfg.NumClasses
	}
	obbCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	obbCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, obbCfg.PreprocessConfig)
	engine, err := yolov11.NewOBBEngine(obbCfg)
	if err != nil {
		return nil, err
	}
	return &yolov11OBBPredictor{e: engine}, nil
}

// ── YOLOv11 Cls（图像分类） ───────────────────────────
//
// 与 yolo26-cls 同模式：CNN 分类模型输出单类别标签 + 置信度，
// 包装为单个整图范围 vision.Detection，无缝流入现有 Pipeline。

type yolov11ClsPredictor struct {
	e    *yolov11.ClsEngine
	topK int
}

func (p *yolov11ClsPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	results, err := p.e.Predict(img, p.topK)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, nil
	}
	bounds := img.Bounds()
	out := make([]vision.Detection, 0, len(results))
	for _, r := range results {
		out = append(out, vision.Detection{
			ClassID: r.ClassID,
			Score:   r.Score,
			Box:     image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Max.Y), // 整图框
		})
	}
	return out, nil
}

func (p *yolov11ClsPredictor) PredictBatch(imgs []image.Image, prompt vision.Prompt) ([][]vision.Detection, error) {
	out := make([][]vision.Detection, len(imgs))
	for i, img := range imgs {
		dets, err := p.Predict(img, prompt)
		if err != nil {
			return nil, err
		}
		out[i] = dets
	}
	return out, nil
}

func (p *yolov11ClsPredictor) MaxBatch() int { return 1 }
func (p *yolov11ClsPredictor) Destroy()      { p.e.Destroy() }

func newYolov11ClsPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	clsCfg := yolov11.DefaultClsConfig()
	clsCfg.ModelPath = cfg.ModelPath
	clsCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	clsCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	clsCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	clsCfg.NumThreads = cfg.NumThreads
	clsCfg.InputSize = cfg.InputSize
	clsCfg.NumClasses = cfg.NumClasses
	clsCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	clsCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, clsCfg.PreprocessConfig)

	engine, err := yolov11.NewClsEngine(clsCfg)
	if err != nil {
		return nil, err
	}

	// topK 默认为 1，复用 MaxTextLen 字段传递（与 yolo26-cls 同约定）
	topK := 1
	if cfg.MaxTextLen > 0 {
		topK = cfg.MaxTextLen
		if topK > 10 {
			topK = 10
		}
	}
	return &yolov11ClsPredictor{e: engine, topK: topK}, nil
}

func init() {
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolov11", Label: "YOLOv11", Task: "detect",
			Description: "YOLOv11 object detection", Order: 10},
		newYolov11DetPredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolov11-seg", Label: "YOLOv11 Seg", Task: "segmentation",
			Description: "YOLOv11 instance segmentation", Order: 11},
		newYolov11SegPredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolov11-pose", Label: "YOLOv11 Pose", Task: "pose",
			Description: "YOLOv11 pose estimation", Order: 12},
		newYolov11PosePredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolov11-obb", Label: "YOLOv11 OBB", Task: "obb",
			Description: "YOLOv11 oriented bounding box", Order: 13},
		newYolov11OBBPredictor,
	)
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolov11-cls", Label: "YOLOv11 Cls", Task: "classify",
			Description: "YOLOv11 image classification (CNN)", Order: 14},
		newYolov11ClsPredictor,
	)
}
