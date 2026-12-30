package models

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"
	yolo26 "github.com/DavidSche/raven-onnxruntime/vision/yolo26"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ── YOLO26 Cls（图像分类） ────────────────────────────
//
// P1-5: classify Task 支持
//
// CNN 图像分类模型（如 YOLO26-cls）输出单个类别标签 + 置信度，
// 而非检测框列表。本适配器将分类结果包装为单个 vision.Detection：
//   - Box = 整图范围（0, 0, imgW, imgH），表示分类作用于全图
//   - ClassID = 预测类别 ID
//   - Score = 置信度
//
// 这样分类结果可以无缝流入现有 Pipeline（class_counter、规则引擎等），
// 同时通过 DataClassification DataKey 暴露结构化分类结果。
//
// 适用场景：血液细胞分类、乳腺癌检测、皮肤癌检测、阿尔茨海默病检测等
// 5+ 个医疗 CNN 分类方案。

type yolo26ClsPredictor struct {
	e    *yolo26.ClsEngine
	topK int // 返回 top-K 分类结果（默认 1，仅返回最佳类别）
}

// Predict 实现 vision.Predictor 接口。
// 将分类结果转换为 Detection 列表（全图框）。
func (p *yolo26ClsPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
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
			// 分类任务的 Box 为整图范围，表示分类作用于全图而非局部区域
			Box: image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Max.Y),
		})
	}
	return out, nil
}

// PredictBatch 逐帧降级（分类模型通常 batch=1）。
func (p *yolo26ClsPredictor) PredictBatch(imgs []image.Image, prompt vision.Prompt) ([][]vision.Detection, error) {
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

func (p *yolo26ClsPredictor) MaxBatch() int { return 1 }
func (p *yolo26ClsPredictor) Destroy()      { p.e.Destroy() }

func newYolo26ClsPredictor(cfg *config.ModelConfig) (vision.Predictor, error) {
	clsCfg := yolo26.DefaultClsConfig()
	clsCfg.ModelPath = cfg.ModelPath
	clsCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	clsCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	clsCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	clsCfg.NumThreads = cfg.NumThreads
	clsCfg.InputSize = cfg.InputSize
	clsCfg.NumClasses = cfg.NumClasses
	clsCfg.ApiVersion = inference.ResolveApiVersion(cfg)
	clsCfg.PreprocessConfig = inference.ResolvePreprocessConfig(cfg, clsCfg.PreprocessConfig)

	engine, err := yolo26.NewClsEngine(clsCfg)
	if err != nil {
		return nil, err
	}

	// topK 默认为 1（仅返回最佳类别），可通过 cfg 的扩展参数调整
	topK := 1
	if cfg.MaxTextLen > 0 {
		// 复用 MaxTextLen 字段传递 topK（避免扩展 ModelConfig 结构体）
		topK = cfg.MaxTextLen
		if topK > 10 {
			topK = 10 // 上限保护
		}
	}

	return &yolo26ClsPredictor{e: engine, topK: topK}, nil
}

func init() {
	// 注册 YOLO26-cls 分类模型
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "yolo26-cls", Label: "YOLO26 Cls", Task: "classify",
			Description: "YOLO26 image classification (CNN)", Order: 24},
		newYolo26ClsPredictor,
		// 别名：通用 classify 类型，支持非 YOLO 的 CNN 分类模型
		"classify", "yolo-cls",
	)
}
