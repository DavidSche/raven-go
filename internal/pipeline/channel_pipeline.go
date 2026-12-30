package pipeline

import (
	"image"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/logger"
	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

const defaultOverlayMaxAge = 1 * time.Second
const defaultPanicBreakerThreshold = 10

type OverlayAgeProvider interface {
	GetOverlayMaxAge() time.Duration
	GetInferenceLagMs() float64
}

type FrameResult struct {
	ChannelID string
	Image     *image.RGBA
	FrameID   int64
	Timestamp time.Time
	FPS       float64
}

type ChannelPipeline struct {
	ChannelID           string
	Config              *config.Config
	ResolvedConfig      config.ResolvedChannelConfig
	Tracker             pkgtracker.Tracker
	ROIManager          *ROIManager
	RuleEngine          *RuleEngine
	AnomalyRuleEngine   *AnomalyRuleEngine
	DepthEngineProvider core.DepthEngineProvider
	VideoFPSCounter     *utils.FPSCounter
	InferenceFPSCounter *utils.FPSCounter
	overlayMaxAge       time.Duration
	overlayAgeProvider  OverlayAgeProvider
	lastInferenceLagMs  float64
	timelineStore       *engine.FrameTimelineStore

	stages             []core.PipelineStage
	stagesAtomic       atomic.Value
	stageMetricsAtomic atomic.Value
	mu                 sync.RWMutex
	log                *zap.SugaredLogger

	// Circuit breaker stops repeated panics from consuming CPU.
	panicCount            int32
	panicBreakerThreshold int32
	disabled              int32
	stageDataForwardKeys  atomic.Value
}

// recordPanic is called from panic recovery; true means the pipeline tripped.
func (p *ChannelPipeline) recordPanic(stage string, frameID any) bool {
	count := atomic.AddInt32(&p.panicCount, 1)
	if count >= p.panicBreakerThreshold {
		if atomic.CompareAndSwapInt32(&p.disabled, 0, 1) {
			p.log.Errorw("pipeline circuit breaker tripped, disabling further processing",
				"channelID", p.ChannelID, "stage", stage, "panicCount", count, "frameID", frameID)
		}
	}
	return atomic.LoadInt32(&p.disabled) == 1
}

func (p *ChannelPipeline) IsDisabled() bool { return atomic.LoadInt32(&p.disabled) == 1 }

func (p *ChannelPipeline) SetStageDataForwardKeys(keys []string) {
	m := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if k != "" {
			m[k] = struct{}{}
		}
	}
	p.stageDataForwardKeys.Store(m)
}

func (p *ChannelPipeline) StageDataForwardKeys() []string {
	m, _ := p.stageDataForwardKeys.Load().(map[string]struct{})
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (p *ChannelPipeline) forwardStageData(ctx *core.PipelineContext, result *types.InferenceResult) {
	allowAny, ok := p.stageDataForwardKeys.Load().(map[string]struct{})
	if !ok || len(allowAny) == 0 || len(ctx.StageData) == 0 {
		return
	}
	out := make(map[string]any, len(allowAny))
	for k := range allowAny {
		if v, exists := ctx.StageData[k]; exists {
			out[k] = v
		}
	}
	if len(out) > 0 {
		result.StageData = out
	}
}

func NewChannelPipeline(channelID string, cfg *config.Config, resolved config.ResolvedChannelConfig) *ChannelPipeline {
	loiteringTime := 5 * time.Second
	if cfg.Rules.Enabled {
		if lt, ok := cfg.Rules.Types["loitering"]; ok {
			if dur, ok := lt.DefaultParams["duration"].(float64); ok && dur > 0 {
				loiteringTime = time.Duration(dur) * time.Second
			}
		}
	}
	roiManager := NewROIManager(nil)
	ruleEngine := NewRuleEngine(loiteringTime, roiManager)
	anomalyRuleEngine := NewAnomalyRuleEngine(ruleEngine, cfg.Rules)

	roiManager.onChange = func(polygons []ROIPolygonData) {
		if polygons == nil {
			ruleEngine.ClearROIRules()
			anomalyRuleEngine.Reset()
		} else {
			ruleEngine.SyncROIRules(polygons)
		}
	}

	var t pkgtracker.Tracker
	if !resolvedModelIsAnomaly(cfg, resolved) {
		switch cfg.AI.Tracker.Type {
		case "bytetrack":
			t = pkgtracker.NewByteTracker(normalizedByteTrackerConfig(cfg.AI.Tracker))
		default:
			t = pkgtracker.NewByteTracker(pkgtracker.DefaultConfig())
		}
	}

	p := &ChannelPipeline{
		ChannelID:             channelID,
		Config:                cfg,
		ResolvedConfig:        resolved,
		Tracker:               t,
		ROIManager:            roiManager,
		RuleEngine:            ruleEngine,
		AnomalyRuleEngine:     anomalyRuleEngine,
		VideoFPSCounter:       utils.NewFPSCounter(30),
		InferenceFPSCounter:   utils.NewFPSCounter(30),
		overlayMaxAge:         runtimeOverlayMaxAge(resolved.Pipeline),
		panicBreakerThreshold: runtimePanicBreakerThreshold(resolved.Pipeline),
		log: logger.With(
			zap.String("component", "channel_pipeline"),
			zap.String("channelID", channelID),
		),
	}

	if resolvedModelIsAnomaly(cfg, resolved) {
		if err := anomalyRuleEngine.ApplyStageConfig(anomalyStageParams(resolved.Pipeline)); err != nil {
			p.log.Errorw("invalid anomaly rule engine stage config", "error", err)
			p.disabled = 1
			return p
		}
	}

	p.stages = buildStages(channelID, resolved.Pipeline, t, anomalyRuleEngine, roiManager, cfg, resolved, p.DepthEngineProvider)
	p.stagesAtomic.Store(p.stages)

	metrics := make(map[string]*core.StageMetrics, len(p.stages))
	for _, s := range p.stages {
		metrics[s.Name()] = &core.StageMetrics{}
	}
	p.stageMetricsAtomic.Store(metrics)

	return p
}

func anomalyStageParams(pipelineCfg *config.PipelineConfig) map[string]any {
	if pipelineCfg == nil {
		return nil
	}
	for _, stage := range pipelineCfg.Stages {
		if stage.Name == core.StageRuleEngine && stage.Enabled {
			return stage.Params
		}
	}
	return nil
}

func buildStages(
	channelID string,
	pipelineCfg *config.PipelineConfig,
	tracker pkgtracker.Tracker,
	ruleEngine core.RuleEvaluator,
	roiManager *ROIManager,
	cfg *config.Config,
	resolved config.ResolvedChannelConfig,
	depthProvider core.DepthEngineProvider,
) []core.PipelineStage {
	deps := core.StageDeps{
		ChannelID:      channelID,
		Tracker:        tracker,
		RuleEngine:     ruleEngine,
		DepthProvider:  depthProvider,
		Config:         cfg,
		ResolvedConfig: resolved,
	}

	stageConfigs := make([]core.StageConfig, 0, len(pipelineCfg.Stages))
	for _, sc := range pipelineCfg.Stages {
		stageConfigs = append(stageConfigs, core.StageConfig{
			Name:     sc.Name,
			Enabled:  sc.Enabled,
			Params:   sc.Params,
			ModelKey: sc.ModelKey,
			Mode:     sc.Mode,
		})
	}

	stages := make([]core.PipelineStage, 0, len(stageConfigs))
	for _, sc := range stageConfigs {
		if !sc.Enabled {
			stages = append(stages, newDisabledStage(sc.Name))
			continue
		}
		if resolvedModelIsAnomaly(cfg, resolved) && requiresObjectIdentity(sc.Name) {
			continue
		}
		factory, ok := core.GetComponentStageFactory(sc.Name)
		if !ok {
			stages = append(stages, newDisabledStage(sc.Name))
			continue
		}
		stage := factory(sc, deps)
		if stage == nil {
			continue
		}
		stages = append(stages, stage)
	}
	return stages
}

type disabledStage struct{ name string }

func resolvedModelIsAnomaly(cfg *config.Config, resolved config.ResolvedChannelConfig) bool {
	if cfg == nil || resolved.ModelKey == "" {
		return false
	}
	modelCfg, err := cfg.AI.GetModelConfig(resolved.ModelKey)
	return err == nil && modelCfg != nil && modelCfg.Task == "anomaly"
}

func requiresObjectIdentity(stageName string) bool {
	return stageName == core.StageTracker || stageName == core.StageMotionCompensation || stageName == core.StageDwellTime
}

func newDisabledStage(name string) *disabledStage                   { return &disabledStage{name: name} }
func (s *disabledStage) Name() string                               { return s.name }
func (s *disabledStage) ShouldProcess(_ *core.PipelineContext) bool { return false }
func (s *disabledStage) Process(_ *core.PipelineContext) error      { return nil }

func (p *ChannelPipeline) parseDrawConfigFromOverlay(m map[string]any) *utils.DrawConfig {
	cfg := utils.DrawConfigFromMap(m)
	return &cfg
}

func (p *ChannelPipeline) loadStageMetricsSnapshot() map[string]*core.StageMetrics {
	if v := p.stageMetricsAtomic.Load(); v != nil {
		return v.(map[string]*core.StageMetrics)
	}
	return nil
}

func (p *ChannelPipeline) AddStage(stage core.PipelineStage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	newStages := make([]core.PipelineStage, len(p.stages), len(p.stages)+1)
	copy(newStages, p.stages)
	newStages = append(newStages, stage)
	p.stages = newStages
	oldMetrics := p.loadStageMetricsSnapshot()
	newMetrics := make(map[string]*core.StageMetrics, len(oldMetrics)+1)
	for k, v := range oldMetrics {
		newMetrics[k] = v
	}
	newMetrics[stage.Name()] = &core.StageMetrics{}
	p.stageMetricsAtomic.Store(newMetrics)
	p.log.Infow("pipeline stage added", "stage", stage.Name())
	p.stagesAtomic.Store(newStages)
}

func (p *ChannelPipeline) RemoveStage(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, s := range p.stages {
		if s.Name() == name {
			newStages := make([]core.PipelineStage, 0, len(p.stages)-1)
			newStages = append(newStages, p.stages[:i]...)
			newStages = append(newStages, p.stages[i+1:]...)
			p.stages = newStages
			oldMetrics := p.loadStageMetricsSnapshot()
			newMetrics := make(map[string]*core.StageMetrics, len(oldMetrics))
			for k, v := range oldMetrics {
				if k != name {
					newMetrics[k] = v
				}
			}
			p.stageMetricsAtomic.Store(newMetrics)
			p.log.Infow("pipeline stage removed", "stage", name)
			p.stagesAtomic.Store(newStages)
			return
		}
	}
}

func (p *ChannelPipeline) SetStageEnabled(name string, enabled bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, s := range p.stages {
		if s.Name() == name {
			if enabled {
				p.log.Infow("stage enable requested, rebuild pipeline to take effect", "stage", name)
			} else {
				newStages := make([]core.PipelineStage, len(p.stages))
				copy(newStages, p.stages)
				newStages[i] = newDisabledStage(name)
				p.stages = newStages
				p.log.Infow("pipeline stage disabled", "stage", name)
				p.stagesAtomic.Store(newStages)
			}
			return
		}
	}
}

func (p *ChannelPipeline) RebuildStages(pipelineCfg *config.PipelineConfig) {
	p.mu.Lock()
	defer p.mu.Unlock()

	newStages := buildStages(p.ChannelID, pipelineCfg, p.Tracker, p.AnomalyRuleEngine, p.ROIManager, p.Config, p.ResolvedConfig, p.DepthEngineProvider)
	p.stages = newStages
	p.stagesAtomic.Store(p.stages)

	newMetrics := make(map[string]*core.StageMetrics, len(newStages))
	for _, s := range newStages {
		newMetrics[s.Name()] = &core.StageMetrics{}
	}
	p.stageMetricsAtomic.Store(newMetrics)
	p.log.Infow("pipeline stages rebuilt", "stageCount", len(newStages))
}

func (p *ChannelPipeline) HandleFramePush(frame *channel.Frame, overlayCache *types.OverlayCache, webrtcEndpoint *internalwebrtc.Endpoint) {
	if p.IsDisabled() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			p.recordPanic("HandleFramePush", frame.ID)
			p.log.Errorw("HandleFramePush panic recovered", "error", r, "frameID", frame.ID)
		}
	}()

	if frame.Image == nil {
		return
	}

	p.VideoFPSCounter.Tick()
	fps := p.VideoFPSCounter.FPS()

	if webrtcEndpoint == nil {
		return
	}

	connections := webrtcEndpoint.GetPeerConnectionsByChannel(p.ChannelID)

	imgCopy := renderOverlayFrame(frame.Image, fps, overlayCache, p.ChannelID, p.getOverlayMaxAge(), p.parseDrawConfigFromOverlay)

	webrtcEndpoint.UpdateChannelFrame(p.ChannelID, &internalwebrtc.ChannelFrame{
		Image:      imgCopy,
		Detections: nil,
		FrameID:    frame.ID,
		Timestamp:  time.Now(),
		FPS:        fps,
	})

	if len(connections) == 0 {
		return
	}

	displayBuf := webrtcEndpoint.GetDisplayBuffer(p.ChannelID)
	if displayBuf != nil {
		captureAt := frame.FrameCaptureTime
		if captureAt.IsZero() {
			captureAt = time.Now()
		}
		displayBuf.PushFrame(frame.ID, captureAt, imgCopy, frame.StreamPTS)
	}
}

func (p *ChannelPipeline) HandleInferenceResult(
	result *types.InferenceResult,
	overlayCache *types.OverlayCache,
	frameImage image.Image,
) *core.PipelineResult {
	if p.IsDisabled() {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			p.recordPanic("HandleInferenceResult", result.FrameID)
			p.log.Errorw("HandleInferenceResult panic recovered", "error", r, "frameID", result.FrameID)
		}
	}()

	p.InferenceFPSCounter.Tick()
	fps := p.InferenceFPSCounter.FPS()

	result.FPS = fps

	var lagMs float64
	if !result.FrameCaptureTime.IsZero() {
		lagMs = float64(result.Timestamp.Sub(result.FrameCaptureTime).Milliseconds())
	}

	ctx := core.NewPipelineContext()
	ctx.ChannelID = p.ChannelID
	ctx.FrameID = result.FrameID
	ctx.StreamPTS = result.StreamPTS
	ctx.FrameWidth = result.FrameWidth
	ctx.FrameHeight = result.FrameHeight
	ctx.FrameImage = frameImage
	ctx.Timestamp = result.Timestamp
	ctx.Detections = result.Detections
	ctx.Result = result
	ctx.FPS = fps
	ctx.InferenceLagMs = lagMs
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  overlayCache,
		MaxAge: p.getOverlayMaxAge(),
	}
	ctx.TimelineStore = p.getTimelineStore()

	if result.FrameID%100 == 0 && len(result.Detections) > 0 {
		if ce := p.log.Desugar().Check(zapcore.InfoLevel, "inference result debug"); ce != nil {
			hasKeyPoints := false
			trackIDs := make([]int, 0, len(result.Detections))
			for _, det := range result.Detections {
				if len(det.KeyPoints) > 0 {
					hasKeyPoints = true
				}
				trackIDs = append(trackIDs, det.TrackID)
			}
			ce.Write(
				zap.Int64("frameID", result.FrameID),
				zap.Int("detectionCount", len(result.Detections)),
				zap.Bool("hasKeyPoints", hasKeyPoints),
				zap.Ints("trackIDs", trackIDs),
			)
		}
	}

	stages := p.stagesAtomic.Load().([]core.PipelineStage)
	metrics := p.loadStageMetricsSnapshot()

	for _, stage := range stages {
		start := time.Now()

		if !stage.ShouldProcess(ctx) {
			ctx.RecordTrace(stage.Name(), start, 0, nil, true)
			continue
		}

		err := stage.Process(ctx)
		dur := time.Since(start)
		durMs := uint64(dur.Milliseconds())

		ctx.RecordTrace(stage.Name(), start, dur, err, false)

		if m, ok := metrics[stage.Name()]; ok {
			atomic.AddUint64(&m.ProcessCount, 1)
			atomic.AddUint64(&m.TotalTimeMs, durMs)
			atomic.StoreUint64(&m.LastTimeMs, durMs)
			if err != nil {
				atomic.AddUint64(&m.ErrorCount, 1)
			}
		}

		if err != nil {
			ctx.AddError(err)
			p.log.Warnw("stage process failed", "stage", stage.Name(), "error", err, "frameID", ctx.FrameID)
		}
	}

	if ctx.FrameID%300 == 0 {
		if ce := p.log.Desugar().Check(zapcore.InfoLevel, "pipeline trace"); ce != nil {
			trackIDs := make([]int, 0, len(ctx.Detections))
			for _, det := range ctx.Detections {
				trackIDs = append(trackIDs, det.TrackID)
			}
			ce.Write(
				zap.Int64("frameID", ctx.FrameID),
				zap.Any("summary", ctx.TraceSummary()),
				zap.Float64("inferenceLagMs", lagMs),
				zap.Int("detectionCount", len(ctx.Detections)),
				zap.Ints("trackIDs", trackIDs),
				zap.Int("eventCount", len(ctx.Events)),
			)
		}
	}

	p.forwardStageData(ctx, result)

	return core.NewPipelineResult(ctx)
}

func (p *ChannelPipeline) ProcessROIContext(
	roiCtx *core.ROIContext,
	stages []core.PipelineStage,
) *core.PipelineResult {
	if p.IsDisabled() {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			p.recordPanic("ProcessROIContext", roiCtx.FrameID)
			p.log.Errorw("ProcessROIContext panic recovered", "error", r, "frameID", roiCtx.FrameID)
		}
	}()

	ctx := core.NewPipelineContext()
	ctx.ChannelID = p.ChannelID
	ctx.FrameID = roiCtx.FrameID
	ctx.StreamPTS = roiCtx.StreamPTS
	ctx.FrameImage = roiCtx.FrameImage
	ctx.Timestamp = time.Now()
	ctx.ROICtx = roiCtx
	ctx.TimelineStore = p.getTimelineStore()

	processStages := stages
	if processStages == nil {
		processStages = p.stagesAtomic.Load().([]core.PipelineStage)
	}
	metrics := p.loadStageMetricsSnapshot()

	for _, stage := range processStages {
		start := time.Now()

		if !stage.ShouldProcess(ctx) {
			ctx.RecordTrace(stage.Name(), start, 0, nil, true)
			continue
		}

		err := stage.Process(ctx)
		dur := time.Since(start)
		durMs := uint64(dur.Milliseconds())

		ctx.RecordTrace(stage.Name(), start, dur, err, false)

		if m, ok := metrics[stage.Name()]; ok {
			atomic.AddUint64(&m.ProcessCount, 1)
			atomic.AddUint64(&m.TotalTimeMs, durMs)
			atomic.StoreUint64(&m.LastTimeMs, durMs)
			if err != nil {
				atomic.AddUint64(&m.ErrorCount, 1)
			}
		}

		if err != nil {
			ctx.AddError(err)
			p.log.Warnw("ROI stage process failed", "stage", stage.Name(), "error", err, "frameID", ctx.FrameID)
		}
	}

	return core.NewPipelineResult(ctx)
}

func (p *ChannelPipeline) Cleanup() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.ROIManager != nil {
		p.ROIManager.Clear()
	}
	if p.RuleEngine != nil {
		p.RuleEngine.Reset()
	}
	if p.AnomalyRuleEngine != nil {
		p.AnomalyRuleEngine.Reset()
	}

	p.stages = make([]core.PipelineStage, 0)
	p.stagesAtomic.Store(p.stages)
	p.stageMetricsAtomic.Store(make(map[string]*core.StageMetrics))
	p.Tracker = nil
	p.ROIManager = nil
	p.RuleEngine = nil
	p.AnomalyRuleEngine = nil
}
