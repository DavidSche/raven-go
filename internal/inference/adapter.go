package inference

import (
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/pkg/types"
)

// predictorEngine 把 vision.Predictor 包装为 inference.Engine。
//
// 这是消除 detector.go 中重复包装代码的核心（Anti-Corruption Layer）：
// raven-go 永远不直接依赖 rfdetr.DetResult / yolo.Result 等底层结果类型，
// 而只依赖 vision.Detection。
type predictorEngine struct {
	p             vision.Predictor
	defaultPrompt vision.Prompt // 注册时设定的默认 Prompt（如 GroundingDINO 的默认 captions）
	getClassName  func(int) string
}

// newPredictorEngine 创建 predictorEngine。
//   - p: vision.Predictor 实例
//   - defaultPrompt: 默认提示（GroundingDINO 传 TextPrompt(captions...)，其余传 NoPrompt()）
//   - getClassName: COCO 类标签查表函数（开放词汇模型结果已有 ClassName，不调用此函数）
func newPredictorEngine(p vision.Predictor, defaultPrompt vision.Prompt, getClassName func(int) string) *predictorEngine {
	if getClassName == nil {
		getClassName = func(int) string { return "" }
	}
	return &predictorEngine{p: p, defaultPrompt: defaultPrompt, getClassName: getClassName}
}

// Predict 实现 Engine 接口。
func (e *predictorEngine) Predict(img image.Image) ([]*types.Detection, error) {
	results, err := e.p.Predict(img, e.defaultPrompt)
	if err != nil {
		return nil, err
	}
	return convertDetections(results, e.getClassName), nil
}

// PredictBatch 实现 BatchEngine 接口。
// 仅当底层 vision.Predictor 也实现了 BatchPredictor 时才支持批量；
// 否则返回 ErrBatchNotSupported，调用方（Worker）自动降级为逐帧。
func (e *predictorEngine) PredictBatch(imgs []image.Image) ([][]*types.Detection, error) {
	bp, ok := e.p.(vision.BatchPredictor)
	if !ok {
		return nil, vision.ErrBatchNotSupported
	}
	results, err := bp.PredictBatch(imgs, e.defaultPrompt)
	if err != nil {
		return nil, err
	}
	out := make([][]*types.Detection, len(results))
	for i, batch := range results {
		out[i] = convertDetections(batch, e.getClassName)
	}
	return out, nil
}

// Destroy 实现 Engine 接口。
func (e *predictorEngine) Destroy() { e.p.Destroy() }

// MaxBatchSupport 实现 Engine 接口。
func (e *predictorEngine) MaxBatchSupport() int {
	if bp, ok := e.p.(vision.BatchPredictor); ok {
		return bp.MaxBatch()
	}
	return 1
}

// convertDetections 将 vision.Detection 转换为 types.Detection。
func convertDetections(src []vision.Detection, getClassName func(int) string) []*types.Detection {
	out := make([]*types.Detection, len(src))
	for i, r := range src {
		name := r.ClassName // 开放词汇模型已填充
		if name == "" {
			name = getClassName(r.ClassID) // COCO 类标签查表
		}
		d := &types.Detection{
			ClassID:   r.ClassID,
			ClassName: name,
			Score:     r.Score,
			Box:       r.Box,
			Mask:      r.Mask,
		}
		if len(r.KeyPoints) > 0 {
			kps := make([]types.KeyPoint, len(r.KeyPoints))
			for j, kp := range r.KeyPoints {
				kps[j] = types.KeyPoint{X: kp.X, Y: kp.Y, Score: kp.Score}
			}
			d.KeyPoints = kps
		}
		// OBB 旋转框四顶点透传（仅 obb 任务非空，det/seg/pose 为 nil 不产生 JSON 字段）
		if len(r.Corners) > 0 {
			cs := make([]types.Corner, len(r.Corners))
			for j, c := range r.Corners {
				cs[j] = types.Corner{X: c.X, Y: c.Y}
			}
			d.Corners = cs
		}
		out[i] = d
	}
	return out
}

// ─────────────────────────────────────────────────────
// 深度引擎适配器
// ─────────────────────────────────────────────────────

// depthEngineAdapter 把 vision.DepthPredictor 包装为 inference.DepthEngine。
type depthEngineAdapter struct{ p vision.DepthPredictor }

func (a *depthEngineAdapter) PredictDepth(img image.Image) (*DepthResult, error) {
	dm, err := a.p.PredictDepth(img)
	if err != nil {
		return nil, err
	}
	return &DepthResult{
		Depth:      dm.Depth,
		Confidence: dm.Confidence,
		Width:      dm.Width,
		Height:     dm.Height,
		MinDepth:   dm.MinDepth,
		MaxDepth:   dm.MaxDepth,
	}, nil
}

func (a *depthEngineAdapter) Destroy() { a.p.Destroy() }
