package simulation

import (
	"context"
	"image"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// ─── 配置类型 ──────────────────────────────────────────────────────────────

// PipelineStageConfig 定义一个仿真 pipeline stage 的配置。
type PipelineStageConfig struct {
	Name    string         `json:"name"`
	Enabled bool           `json:"enabled"`
	Params  map[string]any `json:"params,omitempty"`
}

// SimulationPipelineConfig pipeline 仿真请求的完整配置。
//
// Config 为可选的仿真参数覆盖（与 /predict 接口的 SimulationConfig 同语义）。
// 当 Config 非 nil 时，PipelineExecutor 会通过 EngineCache 构建临时引擎推理，
// 而非使用生产 Manager.Detect 的默认参数 —— 这样用户在前端调整的
// conf/iou/input_size/preprocess 才会真正生效。
// 当 Config 为 nil 时，回退到生产 Manager.Detect（向后兼容）。
//
// StartFrameID 用于多帧流水线执行：起始帧 ID 和 StreamPTS。
// 在 ExecuteMulti 中每帧自动递增 FrameID 并增加 StreamPTS（基于 FPS）。
type SimulationPipelineConfig struct {
	ModelKey     string                `json:"model_key"`
	Stages       []PipelineStageConfig `json:"stages"`
	Config       *SimulationConfig     `json:"config,omitempty"`
	StartFrameID int64                 `json:"start_frame_id,omitempty"` // 起始帧 ID，默认为 1
	StartPTS     int64                 `json:"start_pts,omitempty"`      // 起始 PTS（毫秒），默认为 0
	FPS          float64               `json:"fps,omitempty"`            // 帧率，默认 30.0
}

// ─── 执行结果 ──────────────────────────────────────────────────────────────

// TrackInfo 单条跟踪信息（给前端用）。
type TrackInfo struct {
	ID        int     `json:"id"`
	ClassID   int     `json:"class_id"`
	ClassName string  `json:"class_name"`
	Score     float32 `json:"score"`
	X1        float32 `json:"x1"`
	Y1        float32 `json:"y1"`
	X2        float32 `json:"x2"`
	Y2        float32 `json:"y2"`
	VX        float64 `json:"vx,omitempty"`
	VY        float64 `json:"vy,omitempty"`
	IsLive    bool    `json:"is_live"`
}

// PipelineEvent 一条规则事件（给前端用）。
type PipelineEvent struct {
	Type       string         `json:"type"`
	ROIID      string         `json:"roi_id,omitempty"`
	ROIName    string         `json:"roi_name,omitempty"`
	TrackID    int            `json:"track_id,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// SimulationPipelineResult pipeline 仿真的完整结果。
type SimulationPipelineResult struct {
	Detections     []DetectionResult   `json:"detections"`
	Tracks         []TrackInfo         `json:"tracks,omitempty"`
	Events         []PipelineEvent     `json:"events,omitempty"`
	DecodeMs       int64               `json:"decode_ms"`
	InferenceMs    int64               `json:"inference_ms"`
	PipelineMs     int64               `json:"pipeline_ms"`
	StageTiming    map[string]int64    `json:"stage_timing,omitempty"`
	EngineCacheHit bool                `json:"engine_cache_hit"`
	RuleCoverage   *RuleCoverageReport `json:"rule_coverage,omitempty"`
}

// RuleCoverageReport DSL 规则覆盖率报告。
type RuleCoverageReport struct {
	TotalRules     int      `json:"total_rules"`
	TriggeredIDs   []string `json:"triggered_ids"`
	UntriggeredIDs []string `json:"untriggered_ids"`
	CoveragePct    float64  `json:"coverage_pct"`
}

// ─── PipelineExecutor ──────────────────────────────────────────────────────

// PipelineExecutor 执行 pipeline 仿真。
// 它为每次请求创建独立的 PipelineContext 和临时依赖（Tracker、ROIManager、RuleEngine）。
//
// 当 SimulationPipelineConfig.Config 非 nil 时，使用 EngineFactory + EngineCache 构建
// 临时引擎推理（与 Service.Predict 同路径），用户调整的 conf/iou/input_size/preprocess
// 才会真正生效；为 nil 时回退到生产 Manager.Detect。
//
// ExecuteMulti 支持多帧流水线：连续处理多帧图像，保持 Tracker 和 RuleEngine 内部状态。
// 每帧 FrameID 自动递增，StreamPTS 基于 FPS 累加。
type PipelineExecutor struct {
	inferenceMgr *inference.Manager
	factory      *EngineFactory
	cache        *EngineCache
	cfg          *config.Config
	log          *zap.SugaredLogger
}

// NewPipelineExecutor 创建 PipelineExecutor。
// 传入 EngineFactory 和 EngineCache 以支持 SimulationConfig 覆盖（与 Service.Predict 共享缓存）。
func NewPipelineExecutor(inferenceMgr *inference.Manager, factory *EngineFactory, cache *EngineCache, cfg *config.Config) *PipelineExecutor {
	return &PipelineExecutor{
		inferenceMgr: inferenceMgr,
		factory:      factory,
		cache:        cache,
		cfg:          cfg,
		log:          logger.With(zap.String("component", "pipeline_sim")),
	}
}

// Execute 执行一次 pipeline 仿真。
//
// 流程：
//  1. 运行模型推理（cfg.Config 非 nil 时走 EngineCache 临时引擎；否则用生产 Manager.Detect）
//  2. 创建临时 Tracker 和 RuleEngine
//  3. 委托 executeWithState 执行多阶段 pipeline
//  4. 收集结果（detections + tracks + events）
//
// ctx 用于上层超时控制（如 handler 传入 c.Request.Context()）。
// 注意：ONNX Runtime session 本身不接受 ctx，ctx 仅作为外层取消信号；
// 长时间推理仍受 handler 层 http.MaxBytesReader / 请求超时约束。
func (e *PipelineExecutor) Execute(ctx context.Context, img image.Image, imgW, imgH int, cfg SimulationPipelineConfig) (*SimulationPipelineResult, error) {
	// 为单次执行创建临时 Tracker 和 RuleEngine
	tracker := e.buildTracker(cfg.Stages)
	_, ruleEngine, ruleIDs := e.buildRuleEngine(cfg.Stages)

	return e.executeWithState(ctx, img, imgW, imgH, cfg, tracker, ruleEngine, ruleIDs)
}
