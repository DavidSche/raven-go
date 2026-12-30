package simulation

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"

	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
)

// ─── 多帧执行 ──────────────────────────────────────────────────────────────

// FrameInput 单帧输入。
type FrameInput struct {
	Image  image.Image
	Width  int // 0 = 使用 image bounds
	Height int // 0 = 使用 image bounds
}

// MultiFrameResult 多帧仿真结果。
type MultiFrameResult struct {
	Results []*SimulationPipelineResult `json:"results"`
}

// ExecuteMulti 执行多帧流水线仿真。
//
// 与 Execute 的区别：
//   - 连续处理多帧，保持 Tracker 和 RuleEngine 内部状态跨帧持续
//   - 每帧 FrameID 从 cfg.StartFrameID 开始自动递增
//   - StreamPTS 基于 FPS（默认 30）递增
//   - 同一个 PVelodyneTracker 实例跨帧更新，产生连续的 TrackID
//
// 适用于：视频片段的仿真测试、参数调优的连续多帧评估。
func (e *PipelineExecutor) ExecuteMulti(ctx context.Context, frames []FrameInput, cfg SimulationPipelineConfig) (*MultiFrameResult, error) {
	if len(frames) == 0 {
		return &MultiFrameResult{Results: make([]*SimulationPipelineResult, 0)}, nil
	}

	// 为多帧创建持久化 Tracker（确保连续 TrackID）
	tracker := e.buildTracker(cfg.Stages)

	// 为多帧创建持久化 RuleEngine
	_, ruleEngine, ruleIDs := e.buildRuleEngine(cfg.Stages)

	results := make([]*SimulationPipelineResult, 0, len(frames))
	frameID := cfg.StartFrameID
	if frameID <= 0 {
		frameID = 1
	}
	pts := time.Duration(cfg.StartPTS) * time.Millisecond

	for i, frame := range frames {
		img := frame.Image
		imgW := frame.Width
		imgH := frame.Height

		// 浅拷贝 cfg 用于设置帧级字段。
		// 注意：Stages slice 和 Config pointer 仍是共享引用，
		// executeWithState 不得修改 cfg.Stages / cfg.Config。
		frameCfg := cfg
		frameCfg.StartFrameID = frameID
		frameCfg.StartPTS = pts.Milliseconds()

		result, err := e.executeWithState(ctx, img, imgW, imgH, frameCfg, tracker, ruleEngine, ruleIDs)
		if err != nil {
			return nil, fmt.Errorf("frame %d failed: %w", i, err)
		}

		results = append(results, result)

		// Increment for next frame
		frameID++
		frameRate := cfg.FPS
		if frameRate <= 0 {
			frameRate = 30.0
		}
		pts += time.Duration(float64(time.Second) / frameRate)
	}

	return &MultiFrameResult{Results: results}, nil
}

// executeWithState 使用已有的 tracker/ruleEngine 依赖执行单帧（供 ExecuteMulti 内部调用）。
func (e *PipelineExecutor) executeWithState(
	ctx context.Context,
	img image.Image, imgW, imgH int,
	cfg SimulationPipelineConfig,
	tracker pkgtracker.Tracker,
	ruleEngine core.RuleEvaluator,
	ruleIDs []string,
) (*SimulationPipelineResult, error) {
	pipelineStart := time.Now()

	// 1. 模型推理
	baseCfg, err := e.inferenceMgr.GetModelConfig(cfg.ModelKey)
	if err != nil {
		return nil, fmt.Errorf("model %s not found: %w", cfg.ModelKey, err)
	}
	if baseCfg.Task == "anomaly" {
		return nil, fmt.Errorf("%w: anomaly models require SubmitAnomalyTask", types.ErrAnomalyDirectPredictUnsupported)
	}

	var rawDetections []*types.Detection
	var inferenceMs int64
	var engineCacheHit bool

	if cfg.Config != nil && e.factory != nil && e.cache != nil {
		runtimeCfg := resolveRuntimeConfig(baseCfg, *cfg.Config)
		cacheKey := computeCacheKey(cfg.ModelKey, runtimeCfg)
		ce, cacheHit, err := e.cache.GetOrCreate(cacheKey, func() (inference.Engine, error) {
			return e.factory.Build(runtimeCfg)
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create simulation engine: %w", err)
		}
		inferStart := time.Now()
		rawDetections, err = ce.Predict(img)
		inferenceMs = time.Since(inferStart).Milliseconds()
		engineCacheHit = cacheHit
		if err != nil {
			return nil, fmt.Errorf("inference failed: %w", err)
		}
	} else {
		inferStart := time.Now()
		rawDetections, err = e.inferenceMgr.Detect(ctx, img, cfg.ModelKey)
		inferenceMs = time.Since(inferStart).Milliseconds()
		if err != nil {
			return nil, fmt.Errorf("inference failed: %w", err)
		}
	}

	// 2. 转换检测结果为 types.Detection
	bounds := img.Bounds()
	fw := bounds.Dx()
	fh := bounds.Dy()
	if imgW > 0 {
		fw = imgW
	}
	if imgH > 0 {
		fh = imgH
	}

	detections := make([]*types.Detection, 0, len(rawDetections))
	for _, d := range rawDetections {
		detections = append(detections, &types.Detection{
			ClassID:   d.ClassID,
			ClassName: d.ClassName,
			Score:     d.Score,
			Box:       d.Box,
			KeyPoints: d.KeyPoints,
		})
	}

	// 3. 创建 PipelineContext
	frameID := cfg.StartFrameID
	if frameID <= 0 {
		frameID = 1
	}

	pipelineCtx := core.NewPipelineContext()
	pipelineCtx.FrameID = frameID
	pipelineCtx.StreamPTS = time.Duration(cfg.StartPTS) * time.Millisecond
	pipelineCtx.FrameWidth = fw
	pipelineCtx.FrameHeight = fh
	pipelineCtx.FrameImage = img
	pipelineCtx.Timestamp = time.Now()
	pipelineCtx.Detections = detections
	pipelineCtx.FPS = cfg.FPS
	if pipelineCtx.FPS <= 0 {
		pipelineCtx.FPS = 30
	}

	// 替换 RuleEngine 为传入的持久化实例
	stages, err := e.buildStagesWithRuleEngine(cfg.Stages, tracker, ruleEngine)
	if err != nil {
		return nil, fmt.Errorf("failed to build stages: %w", err)
	}

	// 4. 仿真预处理：为 lane_detect 创建默认区域
	e.prepareSimDefaults(cfg.Stages, pipelineCtx)

	// 5. 顺序执行 stages
	stageTiming := make(map[string]int64)
	for _, stage := range stages {
		stageStart := time.Now()
		if stage.ShouldProcess(pipelineCtx) {
			if procErr := stage.Process(pipelineCtx); procErr != nil {
				pipelineCtx.AddError(procErr)
				e.log.Warnw("pipeline stage failed", "stage", stage.Name(), "error", procErr)
			}
		}
		stageTiming[stage.Name()] = time.Since(stageStart).Milliseconds()
		pipelineCtx.RecordTrace(stage.Name(), stageStart, time.Duration(stageTiming[stage.Name()])*time.Millisecond, nil, false)

		e.fillStageData(pipelineCtx, stage.Name())
	}

	pipelineMs := time.Since(pipelineStart).Milliseconds()

	// 5. 收集结果
	results := make([]DetectionResult, 0, len(pipelineCtx.Detections))
	for _, d := range pipelineCtx.Detections {
		box := d.Box
		x1 := clampNorm(float32(box.Min.X) / float32(fw))
		y1 := clampNorm(float32(box.Min.Y) / float32(fh))
		x2 := clampNorm(float32(box.Max.X) / float32(fw))
		y2 := clampNorm(float32(box.Max.Y) / float32(fh))
		results = append(results, DetectionResult{
			ClassID: d.ClassID, ClassName: d.ClassName, Score: d.Score,
			X1: x1, Y1: y1, X2: x2, Y2: y2,
		})
	}

	tracks := make([]TrackInfo, 0)
	for _, d := range pipelineCtx.Detections {
		if d.TrackID > 0 {
			tracks = append(tracks, TrackInfo{
				ID: d.TrackID, ClassID: d.ClassID, ClassName: d.ClassName, Score: d.Score,
				X1:     clampNorm(float32(d.Box.Min.X) / float32(fw)),
				Y1:     clampNorm(float32(d.Box.Min.Y) / float32(fh)),
				X2:     clampNorm(float32(d.Box.Max.X) / float32(fw)),
				Y2:     clampNorm(float32(d.Box.Max.Y) / float32(fh)),
				IsLive: d.IsLive,
			})
		}
	}

	events := make([]PipelineEvent, 0, len(pipelineCtx.Events))
	for _, evt := range pipelineCtx.Events {
		pe := PipelineEvent{Type: string(evt.Type), TrackID: evt.TrackID, Attributes: evt.Attributes}
		if evt.ROI != nil {
			pe.ROIID = evt.ROI.ID
			pe.ROIName = evt.ROI.Name
		}
		events = append(events, pe)
	}

	// 计算规则覆盖率
	var ruleCoverage *RuleCoverageReport
	if len(ruleIDs) > 0 {
		triggeredSet := make(map[string]bool)
		for _, evt := range events {
			if id, ok := evt.Attributes["_rule_id"].(string); ok && id != "" {
				triggeredSet[id] = true
			}
			if evt.ROIID != "" {
				triggeredSet[evt.ROIID] = true
			}
		}
		var triggered []string
		var untriggered []string
		for _, id := range ruleIDs {
			if triggeredSet[id] {
				triggered = append(triggered, id)
			} else {
				untriggered = append(untriggered, id)
			}
		}
		coveragePct := 0.0
		if len(ruleIDs) > 0 {
			coveragePct = float64(len(triggered)) / float64(len(ruleIDs)) * 100
		}
		ruleCoverage = &RuleCoverageReport{
			TotalRules:     len(ruleIDs),
			TriggeredIDs:   triggered,
			UntriggeredIDs: untriggered,
			CoveragePct:    coveragePct,
		}
	}

	return &SimulationPipelineResult{
		Detections: results, Tracks: tracks, Events: events,
		InferenceMs: inferenceMs, PipelineMs: pipelineMs, StageTiming: stageTiming,
		EngineCacheHit: engineCacheHit, RuleCoverage: ruleCoverage,
	}, nil
}
