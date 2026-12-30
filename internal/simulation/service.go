package simulation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

const (
	maxCacheEntries = 5
	cacheIdleTTL    = 5 * time.Minute
	cleanupInterval = 60 * time.Second
)

// Service 是仿真测试的无状态服务层。
//
// 与生产推理完全解耦：
//   - 不调用 inference.Manager.RegisterModel（避免污染 Manager.Models）
//   - 不持久化上传图片（Stateless，每次请求独立）
//   - Engine 实例由 EngineCache (LRU + TTL) 管理，独立于生产模型生命周期
type Service struct {
	inferenceMgr *inference.Manager
	factory      *EngineFactory
	cache        *EngineCache
	pipelineExec *PipelineExecutor
	cfg          *config.Config
	log          *zap.SugaredLogger
}

// NewService 创建仿真服务。不接收 uploadDir（无文件落盘）。
// PipelineExecutor 在此创建一次，长期持有（避免每请求新建）。
func NewService(cfg *config.Config, inferenceMgr *inference.Manager) *Service {
	factory := NewEngineFactory(cfg)
	cache := NewEngineCache(maxCacheEntries, cacheIdleTTL)
	return &Service{
		inferenceMgr: inferenceMgr,
		factory:      factory,
		cache:        cache,
		pipelineExec: NewPipelineExecutor(inferenceMgr, factory, cache, cfg),
		cfg:          cfg,
		log:          logger.With(zap.String("component", "simulation_service")),
	}
}

// ─────────────────────────────────────────────────────
// 配置类型（分组：preprocess / inference / postprocess）
// ─────────────────────────────────────────────────────

// PreprocessConfig 预处理参数。
type PreprocessConfig struct {
	Interpolation   string     `json:"interpolation"`
	LetterboxColor  [3]uint8   `json:"letterbox_color"`
	LetterboxAlign  string     `json:"letterbox_align"`
	NormalizeMethod string     `json:"normalize_method"`
	NormalizeMean   [3]float32 `json:"normalize_mean"`
	NormalizeStd    [3]float32 `json:"normalize_std"`
}

// InferenceConfig 推理参数。
type InferenceConfig struct {
	InputSize int `json:"input_size"`
}

// PostprocessConfig 后处理参数。
type PostprocessConfig struct {
	ConfThreshold float32 `json:"conf_threshold"`
	IOUThreshold  float32 `json:"iou_threshold"`
	ClassFilter   []int   `json:"class_filter"`
}

// SimulationConfig 分组配置，前后端对齐。
// 未来扩展（如 SAM 的 MaskThreshold）只需向 postprocess 增加字段，无需改 API 形状。
type SimulationConfig struct {
	Preprocess  PreprocessConfig  `json:"preprocess"`
	Inference   InferenceConfig   `json:"inference"`
	Postprocess PostprocessConfig `json:"postprocess"`
}

// ─────────────────────────────────────────────────────
// 响应类型
// ─────────────────────────────────────────────────────

// DetectionResult 归一化坐标检测结果（x1y1x2y2 ∈ [0,1]）。
// Corners 为 OBB 旋转框四顶点归一化坐标（仅 obb 任务非空）。
type DetectionResult struct {
	ClassID   int            `json:"class_id"`
	ClassName string         `json:"class_name"`
	Score     float32        `json:"score"`
	X1        float32        `json:"x1"`
	Y1        float32        `json:"y1"`
	X2        float32        `json:"x2"`
	Y2        float32        `json:"y2"`
	Corners   []CornerResult `json:"corners,omitempty"`
}

// CornerResult OBB 旋转框顶点（归一化坐标 ∈ [0,1]）。
type CornerResult struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// PredictResult 推理响应。
type PredictResult struct {
	Detections     []DetectionResult `json:"detections"`
	DecodeMs       int64             `json:"decode_ms"`
	InferenceMs    int64             `json:"inference_ms"`
	PostprocessMs  int64             `json:"postprocess_ms"`
	EngineCacheHit bool              `json:"engine_cache_hit"`
	Config         SimulationConfig  `json:"config"`
}

// ModelInfo 模型元信息（供 UI 展示）。
type ModelInfo struct {
	Key                   string `json:"key"`
	Type                  string `json:"type"`
	Task                  string `json:"task"`
	Label                 string `json:"label"`
	HasNMS                bool   `json:"has_nms"`
	UsesLetterbox         bool   `json:"uses_letterbox"`
	InputSizeConfigurable bool   `json:"input_size_configurable"`
	SupportedInputSizes   []int  `json:"supported_input_sizes"`
}

// ─────────────────────────────────────────────────────
// 核心方法
// ─────────────────────────────────────────────────────

// Predict 执行一次仿真推理。
//
// 流程：BaseConfig + Override → RuntimeConfig → cacheKey → EngineCache.GetOrCreate → Predict → 归一化。
// img 由 handler 解码后传入；decode 耗时由 handler 测量并回填到结果。
func (s *Service) Predict(img image.Image, modelKey string, override SimulationConfig) (*PredictResult, error) {
	baseCfg, err := s.inferenceMgr.GetModelConfig(modelKey)
	if err != nil {
		return nil, fmt.Errorf("model %s not found: %w", modelKey, err)
	}
	if baseCfg.Task == "anomaly" {
		return nil, fmt.Errorf("%w: simulation requires detection models", types.ErrAnomalyDirectPredictUnsupported)
	}

	runtimeCfg := resolveRuntimeConfig(baseCfg, override)
	cacheKey := computeCacheKey(modelKey, runtimeCfg)

	ce, cacheHit, err := s.cache.GetOrCreate(cacheKey, func() (inference.Engine, error) {
		return s.factory.Build(runtimeCfg)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create simulation engine: %w", err)
	}

	start := time.Now()
	detections, err := ce.Predict(img)
	inferenceMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, fmt.Errorf("inference failed: %w", err)
	}

	postStart := time.Now()
	bounds := img.Bounds()
	imgW := float32(bounds.Dx())
	imgH := float32(bounds.Dy())

	classSet := make(map[int]bool)
	for _, c := range override.Postprocess.ClassFilter {
		classSet[c] = true
	}

	results := make([]DetectionResult, 0, len(detections))
	for _, d := range detections {
		if len(classSet) > 0 && !classSet[d.ClassID] {
			continue
		}
		box := d.Box
		x1 := clampNorm(float32(box.Min.X) / imgW)
		y1 := clampNorm(float32(box.Min.Y) / imgH)
		x2 := clampNorm(float32(box.Max.X) / imgW)
		y2 := clampNorm(float32(box.Max.Y) / imgH)
		cr := DetectionResult{
			ClassID:   d.ClassID,
			ClassName: d.ClassName,
			Score:     d.Score,
			X1:        x1, Y1: y1, X2: x2, Y2: y2,
		}
		// OBB 旋转框顶点归一化透传（仅 obb 模型有 Corners）
		if len(d.Corners) > 0 {
			cs := make([]CornerResult, len(d.Corners))
			for i, c := range d.Corners {
				cs[i] = CornerResult{X: clampNorm(float32(c.X) / imgW), Y: clampNorm(float32(c.Y) / imgH)}
			}
			cr.Corners = cs
		}
		results = append(results, cr)
	}
	postprocessMs := time.Since(postStart).Milliseconds()

	// 回显实际生效的 config（基于 runtimeCfg 反推 SimulationConfig）
	effectiveConfig := SimulationConfig{
		Preprocess: PreprocessConfig{
			Interpolation:   runtimeCfg.Interpolation,
			LetterboxColor:  runtimeCfg.LetterboxColor,
			LetterboxAlign:  runtimeCfg.LetterboxAlign,
			NormalizeMethod: runtimeCfg.NormalizeMethod,
			NormalizeMean:   runtimeCfg.NormalizeMean,
			NormalizeStd:    runtimeCfg.NormalizeStd,
		},
		Inference: InferenceConfig{
			InputSize: runtimeCfg.InputSize,
		},
		Postprocess: PostprocessConfig{
			ConfThreshold: runtimeCfg.ConfThreshold,
			IOUThreshold:  runtimeCfg.IOUThreshold,
			ClassFilter:   override.Postprocess.ClassFilter,
		},
	}

	return &PredictResult{
		Detections:     results,
		InferenceMs:    inferenceMs,
		PostprocessMs:  postprocessMs,
		EngineCacheHit: cacheHit,
		Config:         effectiveConfig,
	}, nil
}

// ListModels 返回当前已注册（生产）模型列表，附带仿真所需的元信息。
func (s *Service) ListModels() []ModelInfo {
	modelKeys := s.inferenceMgr.ListModels()
	metas := inference.RegisteredModelMetas()
	metaMap := make(map[string]inference.ModelMeta)
	for _, mt := range metas {
		metaMap[strings.ToLower(mt.Value)] = mt
	}

	result := make([]ModelInfo, 0, len(modelKeys))
	for _, key := range modelKeys {
		cfg, err := s.inferenceMgr.GetModelConfig(key)
		if err != nil {
			continue
		}
		modelType := strings.ToLower(cfg.Type)
		info := ModelInfo{
			Key:                   key,
			Type:                  cfg.Type,
			Task:                  cfg.Task,
			Label:                 key,
			HasNMS:                hasNMS(modelType),
			UsesLetterbox:         usesLetterbox(modelType),
			InputSizeConfigurable: inputSizeConfigurable(modelType),
			SupportedInputSizes:   []int{320, 640, 768, 1024, 1280},
		}
		if meta, ok := metaMap[modelType]; ok {
			info.Label = meta.Label
			if info.Task == "" {
				info.Task = meta.Task
			}
		}
		if cfg.InputSize > 0 {
			// 统一尺寸列表，cfg.InputSize 标记默认值
			allSizes := []int{320, 640, 768, 1024, 1280}
			seen := make(map[int]bool)
			unique := make([]int, 0, len(allSizes)+1)
			if !seen[cfg.InputSize] {
				seen[cfg.InputSize] = true
				unique = append(unique, cfg.InputSize)
			}
			for _, s := range allSizes {
				if !seen[s] {
					seen[s] = true
					unique = append(unique, s)
				}
			}
			info.SupportedInputSizes = unique
		}
		// Detection-style simulation is the only direct-predict contract.
		if info.Task == "depth" || info.Task == "anomaly" {
			continue
		}

		result = append(result, info)
	}
	return result
}

// PipelinePredict 执行 pipeline 仿真推理。
// ctx 由 handler 传入（c.Request.Context()），用于上层超时控制。
func (s *Service) PipelinePredict(ctx context.Context, img image.Image, cfg SimulationPipelineConfig) (*SimulationPipelineResult, error) {
	return s.pipelineExec.Execute(ctx, img, 0, 0, cfg)
}

// StartCleanup 启动后台 TTL 清理 goroutine。
// ctx 由调用方传入（真实服务为 App rootCtx），取消时 goroutine 退出并 drain 全部缓存引擎。
func (s *Service) StartCleanup(ctx context.Context) {
	s.cache.StartCleanup(ctx, cleanupInterval)
}

// Stop 终止后台 TTL 清理 goroutine 并销毁缓存中的全部 Engine（幂等）。
// 服务关闭路径调用：释放 ONNX Runtime session 原生资源，避免模拟推理引擎泄漏。
func (s *Service) Stop() {
	s.cache.Stop()
}

// InferenceMgr 返回内部推理管理器引用（供外部组件校验模型是否存在等只读操作使用）。
func (s *Service) InferenceMgr() *inference.Manager {
	return s.inferenceMgr
}

// ─────────────────────────────────────────────────────
// 内部工具
// ─────────────────────────────────────────────────────

// resolveRuntimeConfig 以生产 ModelConfig 为 Base，应用 override 覆盖，
// 返回独立的 RuntimeConfig。Base 不被修改。
//
// 覆盖规则：
//   - 数值字段：override > 0 则覆盖
//   - 字符串字段：override != "" 则覆盖
//   - 数组字段：直接覆盖（前端发送时保留 base 即可）
func resolveRuntimeConfig(base *config.ModelConfig, override SimulationConfig) *config.ModelConfig {
	runtime := *base

	if override.Postprocess.ConfThreshold > 0 {
		runtime.ConfThreshold = override.Postprocess.ConfThreshold
	}
	if override.Postprocess.IOUThreshold > 0 {
		runtime.IOUThreshold = override.Postprocess.IOUThreshold
	}
	if override.Inference.InputSize > 0 {
		runtime.InputSize = override.Inference.InputSize
	}

	pp := override.Preprocess
	if pp.Interpolation != "" {
		runtime.Interpolation = pp.Interpolation
	}
	if pp.LetterboxAlign != "" {
		runtime.LetterboxAlign = pp.LetterboxAlign
	}
	if pp.NormalizeMethod != "" {
		runtime.NormalizeMethod = pp.NormalizeMethod
	}
	// 数组字段：非零值则覆盖（[0,0,0] 视为未设置，保留 base）
	if pp.LetterboxColor != [3]uint8{0, 0, 0} {
		runtime.LetterboxColor = pp.LetterboxColor
	}
	if pp.NormalizeMean != [3]float32{0, 0, 0} {
		runtime.NormalizeMean = pp.NormalizeMean
	}
	if pp.NormalizeStd != [3]float32{0, 0, 0} {
		runtime.NormalizeStd = pp.NormalizeStd
	}

	return &runtime
}

// computeCacheKey 基于 modelKey + 影响推理的关键字段生成 SHA256 缓存键。
// 同参数永远命中。
func computeCacheKey(modelKey string, cfg *config.ModelConfig) string {
	data, err := json.Marshal(struct {
		ModelKey        string
		Type            string
		ModelPath       string
		ConfThreshold   float32
		IOUThreshold    float32
		InputSize       int
		Interpolation   string
		LetterboxColor  [3]uint8
		LetterboxAlign  string
		NormalizeMethod string
		NormalizeMean   [3]float32
		NormalizeStd    [3]float32
	}{
		ModelKey:        modelKey,
		Type:            cfg.Type,
		ModelPath:       cfg.ModelPath,
		ConfThreshold:   cfg.ConfThreshold,
		IOUThreshold:    cfg.IOUThreshold,
		InputSize:       cfg.InputSize,
		Interpolation:   cfg.Interpolation,
		LetterboxColor:  cfg.LetterboxColor,
		LetterboxAlign:  cfg.LetterboxAlign,
		NormalizeMethod: cfg.NormalizeMethod,
		NormalizeMean:   cfg.NormalizeMean,
		NormalizeStd:    cfg.NormalizeStd,
	})
	if err != nil {
		// ModelConfig 只含基础类型，json.Marshal 不应失败；
		// 若失败则回退到 modelKey 作为缓存键（牺牲精度避免崩溃）
		return modelKey
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// hasNMS 判断模型类型是否内置 NMS。
// DETR 系列（rf-detr/ltdetr/edgecrafter/groundingdino 等）无 NMS，
// IOUThreshold 对其无效。
func hasNMS(modelType string) bool {
	lower := strings.ToLower(modelType)
	detrTypes := []string{"rf-detr", "rfdetr", "ltdetr", "edgecrafter", "groundingdino", "grounding-dino", "gdino", "ecdet", "ecseg", "ecpose"}
	for _, t := range detrTypes {
		if strings.Contains(lower, t) {
			return false
		}
	}
	return true
}

// usesLetterbox 判断模型预处理是否使用 Letterbox（含填充）。
// YOLO 系列使用 LetterboxImage，LetterboxColor/LetterboxAlign 生效；
// DETR 系列使用 Resize，LetterboxColor/LetterboxAlign 无效。
func usesLetterbox(modelType string) bool {
	return strings.Contains(modelType, "yolo")
}

// inputSizeConfigurable 判断 input_size 是否可由用户配置。
// RF-DETR/LTDETR/EdgeCrafter/GroundingDINO 会从 ONNX 元数据强制覆盖 InputSize，
// 用户配置无效；YOLO 系列/Grounded-SAM-2 等则使用配置值。
func inputSizeConfigurable(modelType string) bool {
	overriddenTypes := []string{"rf-detr", "rfdetr", "ltdetr", "edgecrafter", "groundingdino", "grounding-dino", "gdino", "ecdet", "ecseg", "ecpose"}
	for _, t := range overriddenTypes {
		if strings.Contains(modelType, t) {
			return false
		}
	}
	return true
}

// clampNorm 将归一化坐标限制在 [0,1] 区间。
func clampNorm(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
