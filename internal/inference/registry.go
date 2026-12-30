package inference

import (
	"sort"
	"strings"
	"sync"

	"github.com/DavidSche/raven-onnxruntime/ort"
	"github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
)

// ─────────────────────────────────────────────────────
// 类型定义
// ─────────────────────────────────────────────────────

// PredictorFactory 从 ModelConfig 创建 vision.Predictor 的工厂函数。
type PredictorFactory func(cfg *config.ModelConfig) (vision.Predictor, error)

// DepthPredictorFactory 从 ModelConfig 创建 vision.DepthPredictor 的工厂函数。
type DepthPredictorFactory func(cfg *config.ModelConfig) (vision.DepthPredictor, error)

// AnomalyPredictorFactory 从 ModelConfig 创建 anomaly.AnomalyPredictor 的工厂函数。
type AnomalyPredictorFactory func(cfg *config.ModelConfig) (anomaly.AnomalyPredictor, error)

// ModelMeta 模型元数据（供 UI 展示、manifest 自动解析等使用）。
type ModelMeta struct {
	Value       string // 与 manifest.json "model_type" 对应，即注册 key
	Label       string // UI 展示标签
	Task        string // 任务类型: detect / pose / segmentation / obb / depth / anomaly
	Description string
	Order       int // UI 排序（越小越靠前）
}

// ─────────────────────────────────────────────────────
// 检测/分割/姿态 注册表（Detection 家族）
// ─────────────────────────────────────────────────────
//
// alias 设计原则（v4 审核后）：
//   - 只注册核心 type（如 "rf-detr"），不注册几十个变体名
//   - 变体名（如 "rf-detr-base"、"rf-detr-small"）交给 manifest.json 的 model_type 解析
//   - aliases 仅用于历史兼容的少量必要别名（如 "rfdetr" → "rf-detr"）

var predReg struct {
	mu        sync.RWMutex
	factories map[string]PredictorFactory
	metas     map[string]ModelMeta
}

func init() {
	predReg.factories = make(map[string]PredictorFactory)
	predReg.metas = make(map[string]ModelMeta)
}

// RegisterPredictor 注册 Predictor 工厂（幂等：重复注册同 key 时忽略）。
func RegisterPredictor(meta ModelMeta, factory PredictorFactory, aliases ...string) {
	predReg.mu.Lock()
	defer predReg.mu.Unlock()
	key := strings.ToLower(meta.Value)
	if _, exists := predReg.factories[key]; exists {
		return
	}
	predReg.factories[key] = factory
	predReg.metas[key] = meta
	for _, a := range aliases {
		ak := strings.ToLower(a)
		if _, exists := predReg.factories[ak]; !exists {
			predReg.factories[ak] = factory
		}
	}
}

func lookupPredictor(modelType string) (PredictorFactory, bool) {
	predReg.mu.RLock()
	defer predReg.mu.RUnlock()
	f, ok := predReg.factories[strings.ToLower(modelType)]
	return f, ok
}

// ─────────────────────────────────────────────────────
// 深度估计注册表（独立）
//
// 设计理由：Detection 与 Depth 从业务上不是一类东西
//（Detection 输出 Boxes，Depth 输出 H×W 深度图），
// 因此使用独立注册表，避免强行统一。
// ─────────────────────────────────────────────────────

var depthReg struct {
	mu        sync.RWMutex
	factories map[string]DepthPredictorFactory
	metas     map[string]ModelMeta
}

func init() {
	depthReg.factories = make(map[string]DepthPredictorFactory)
	depthReg.metas = make(map[string]ModelMeta)
}

// RegisterDepthPredictor 注册 DepthPredictor 工厂（幂等）。
func RegisterDepthPredictor(meta ModelMeta, factory DepthPredictorFactory, aliases ...string) {
	depthReg.mu.Lock()
	defer depthReg.mu.Unlock()
	key := strings.ToLower(meta.Value)
	if _, exists := depthReg.factories[key]; exists {
		return
	}
	depthReg.factories[key] = factory
	depthReg.metas[key] = meta
	for _, a := range aliases {
		ak := strings.ToLower(a)
		if _, exists := depthReg.factories[ak]; !exists {
			depthReg.factories[ak] = factory
		}
	}
}

func lookupDepthPredictor(modelType string) (DepthPredictorFactory, bool) {
	depthReg.mu.RLock()
	defer depthReg.mu.RUnlock()
	f, ok := depthReg.factories[strings.ToLower(modelType)]
	return f, ok
}

// ─────────────────────────────────────────────────────
// 异常检测注册表（独立）
//
// AnomalyResult 是候选区域 + 图像级异常摘要，不是 object detection。
// 单独注册避免误用 Predictor/BatchEngine 接口语义。
// ─────────────────────────────────────────────────────

var anomalyReg struct {
	mu        sync.RWMutex
	factories map[string]AnomalyPredictorFactory
	metas     map[string]ModelMeta
}

func init() {
	anomalyReg.factories = make(map[string]AnomalyPredictorFactory)
	anomalyReg.metas = make(map[string]ModelMeta)
}

// RegisterAnomalyPredictor 注册异常检测工厂（幂等）。
func RegisterAnomalyPredictor(meta ModelMeta, factory AnomalyPredictorFactory, aliases ...string) {
	anomalyReg.mu.Lock()
	defer anomalyReg.mu.Unlock()
	key := strings.ToLower(meta.Value)
	if _, exists := anomalyReg.factories[key]; exists {
		return
	}
	anomalyReg.factories[key] = factory
	anomalyReg.metas[key] = meta
	for _, a := range aliases {
		ak := strings.ToLower(a)
		if _, exists := anomalyReg.factories[ak]; !exists {
			anomalyReg.factories[ak] = factory
		}
	}
}

func lookupAnomalyPredictor(modelType string) (AnomalyPredictorFactory, bool) {
	anomalyReg.mu.RLock()
	defer anomalyReg.mu.RUnlock()
	f, ok := anomalyReg.factories[strings.ToLower(modelType)]
	return f, ok
}

// RegisteredAnomalyPredictorTypes returns registered anomaly type names,
// including compatibility aliases.
func RegisteredAnomalyPredictorTypes() []string {
	anomalyReg.mu.RLock()
	defer anomalyReg.mu.RUnlock()
	keys := make([]string, 0, len(anomalyReg.factories))
	for k := range anomalyReg.factories {
		keys = append(keys, k)
	}
	return keys
}

// ─────────────────────────────────────────────────────
// UI 元数据查询
// ─────────────────────────────────────────────────────

// RegisteredModelMetas 返回所有已注册模型的元数据，按 Order 字段排序。
func RegisteredModelMetas() []ModelMeta {
	predReg.mu.RLock()
	predMetas := make([]ModelMeta, 0, len(predReg.metas))
	for _, m := range predReg.metas {
		predMetas = append(predMetas, m)
	}
	predReg.mu.RUnlock()

	depthReg.mu.RLock()
	depthMetas := make([]ModelMeta, 0, len(depthReg.metas))
	for _, m := range depthReg.metas {
		depthMetas = append(depthMetas, m)
	}
	depthReg.mu.RUnlock()

	anomalyReg.mu.RLock()
	anomalyMetas := make([]ModelMeta, 0, len(anomalyReg.metas))
	for _, m := range anomalyReg.metas {
		anomalyMetas = append(anomalyMetas, m)
	}
	anomalyReg.mu.RUnlock()

	all := append(predMetas, depthMetas...)
	all = append(all, anomalyMetas...)
	sort.Slice(all, func(i, j int) bool {
		if all[i].Order != all[j].Order {
			return all[i].Order < all[j].Order
		}
		return all[i].Value < all[j].Value
	})
	return all
}

// RegisteredPredictorTypes 返回所有已注册的 Predictor type 名称（含 alias）。
func RegisteredPredictorTypes() []string {
	predReg.mu.RLock()
	defer predReg.mu.RUnlock()
	keys := make([]string, 0, len(predReg.factories))
	for k := range predReg.factories {
		keys = append(keys, k)
	}
	return keys
}

// ─────────────────────────────────────────────────────
// 共享 helper（从 detector.go 提取，供 models 子包使用）
// ─────────────────────────────────────────────────────

// ResolveUseCUDA 解析 ModelConfig.UseCUDA 指针。
func ResolveUseCUDA(cfg *config.ModelConfig) bool {
	if cfg.UseCUDA != nil {
		return *cfg.UseCUDA
	}
	return false
}

// ResolveUseCoreML 解析 ModelConfig.UseCoreML 指针（macOS GPU/ANE 加速）。
func ResolveUseCoreML(cfg *config.ModelConfig) bool {
	if cfg.UseCoreML != nil {
		return *cfg.UseCoreML
	}
	return false
}

// ResolveApiVersion 解析 ModelConfig.ApiVersion。
func ResolveApiVersion(cfg *config.ModelConfig) ort.ApiVersion {
	if cfg.ApiVersion > 0 {
		return ort.ApiVersion(cfg.ApiVersion)
	}
	return 0
}
