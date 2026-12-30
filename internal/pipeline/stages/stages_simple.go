// Package stages implements concrete pipeline stage types.
//
// Dependency direction: stages → core, pkg/* (never imports root pipeline).
package stages

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/overlay"
	"github.com/DavidSche/raven-go/pkg/logger"
	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// DefaultOverlayMaxAge is the default maximum age for overlay cache entries.
const DefaultOverlayMaxAge = 1 * time.Second

// DefaultOverlayConfig returns the default overlay configuration.
func DefaultOverlayConfig() *overlay.OverlayConfig {
	return &overlay.OverlayConfig{
		MaxAgeMs:             1000,
		DrawBbox:             true,
		DrawLabel:            true,
		DrawConf:             true,
		DrawMask:             false,
		DrawKeypoints:        false,
		DrawSkeleton:         false,
		LineThickness:        2,
		FontScale:            0.45,
		KeyPointRadius:       4,
		KeyPointThresh:       0.5,
		EmaAlpha:             0.75,
		EmaMaxAge:            45,
		DrawProximity:        false,
		DrawProximityHUD:     false,
		DrawDepthPiP:         false,
		DepthPiPScale:        0.22,
		ProximitySafeRatio:   0.15,
		ProximityDangerRatio: 0.70,
	}
}

// NewOverlayStageFromConfig creates an OverlayStage from an OverlayConfig.
func NewOverlayStageFromConfig(cfg *overlay.OverlayConfig) *OverlayStageV2 {
	return &OverlayStageV2{
		OverlayMaxAge: time.Duration(cfg.MaxAgeMs) * time.Millisecond,
		DrawConfig: map[string]any{
			"draw_bbox":              cfg.DrawBbox,
			"draw_label":             cfg.DrawLabel,
			"draw_conf":              cfg.DrawConf,
			"draw_mask":              cfg.DrawMask,
			"draw_keypoints":         cfg.DrawKeypoints,
			"draw_skeleton":          cfg.DrawSkeleton,
			"keypoint_radius":        cfg.KeyPointRadius,
			"keypoint_thresh":        cfg.KeyPointThresh,
			"line_thickness":         cfg.LineThickness,
			"font_scale":             cfg.FontScale,
			"ema_alpha":              cfg.EmaAlpha,
			"ema_max_age":            cfg.EmaMaxAge,
			"draw_proximity":         cfg.DrawProximity,
			"draw_proximity_hud":     cfg.DrawProximityHUD,
			"draw_depth_pip":         cfg.DrawDepthPiP,
			"depth_pip_scale":        cfg.DepthPiPScale,
			"proximity_safe_ratio":   cfg.ProximitySafeRatio,
			"proximity_danger_ratio": cfg.ProximityDangerRatio,
		},
		Log: logger.With(
			zap.String("component", "overlay_stage"),
		),
	}
}

// ─── FilterStage ─────────────────────────────────────────────────────────

type FilterStageV2 struct {
	Cfg      *utils.FilterConfig
	Temporal *utils.TemporalFilterState
	Log      *zap.SugaredLogger
}

func NewFilterStageV2(minBoxSize int, minConf float32, maxObjects int, filterClasses []int, minFrames int, cooldownMs int) *FilterStageV2 {
	cfg := &utils.FilterConfig{
		MinBoxSize:    minBoxSize,
		MinConf:       minConf,
		MaxObjects:    maxObjects,
		FilterClasses: filterClasses,
		MinFrames:     minFrames,
		CooldownMs:    cooldownMs,
	}

	var temporal *utils.TemporalFilterState
	if minFrames > 1 || cooldownMs > 0 {
		temporal = utils.NewTemporalFilterState()
	}

	return &FilterStageV2{
		Cfg:      cfg,
		Temporal: temporal,
		Log: logger.With(
			zap.String("component", "filter_stage"),
		),
	}
}

func (s *FilterStageV2) Name() string { return core.StageFilter }

func (s *FilterStageV2) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *FilterStageV2) Process(ctx *core.PipelineContext) error {
	inputCount := len(ctx.Detections)
	stats := utils.FilterStats{}
	isAnomaly := false
	for _, det := range ctx.Detections {
		if det != nil && det.Source == types.DetectionSourceAnomaly {
			isAnomaly = true
			break
		}
	}

	if isAnomaly {
		// anomaly_peak is not detection confidence. Temporal object filtering
		// is invalid because anomaly projections keep TrackID zero.
		if s.Cfg.MinFrames > 1 || s.Cfg.CooldownMs > 0 {
			return fmt.Errorf("anomaly pipeline rejects generic temporal filtering: use anomaly consecutive_frames and alert_cooldown")
		}
		ctx.Detections, stats = utils.FilterDetectionsWithStats(ctx.Detections, s.Cfg)
	} else if s.Temporal != nil {
		ctx.Detections = utils.FilterDetectionsTemporal(ctx.Detections, s.Cfg, s.Temporal)
		stats.FilteredCount = inputCount - len(ctx.Detections)
	} else {
		ctx.Detections = utils.FilterDetections(ctx.Detections, s.Cfg)
		stats.FilteredCount = inputCount - len(ctx.Detections)
	}

	if isAnomaly && ctx.Result != nil && ctx.Result.Anomaly != nil {
		ctx.Result.Anomaly.ProjectionStats.FilteredRegionCount = stats.FilteredCount
		ctx.Result.Anomaly.ProjectionStats.ProjectedRegionCount = stats.OutputCount
	}

	outputCount := len(ctx.Detections)
	if inputCount > 0 && outputCount != inputCount && ctx.FrameID%300 == 0 {
		s.Log.Debugw("filter stage result",
			"frameID", ctx.FrameID,
			"inputCount", inputCount,
			"outputCount", outputCount,
			"minBoxSize", s.Cfg.MinBoxSize,
			"minConf", s.Cfg.MinConf,
			"filterClasses", s.Cfg.FilterClasses,
			"minFrames", s.Cfg.MinFrames,
			"cooldownMs", s.Cfg.CooldownMs,
		)
	}

	return nil
}

func (s *FilterStageV2) UpdateConfig(minBoxSize int, minConf float32, maxObjects int, filterClasses []int, minFrames int, cooldownMs int) {
	s.Cfg = &utils.FilterConfig{
		MinBoxSize:    minBoxSize,
		MinConf:       minConf,
		MaxObjects:    maxObjects,
		FilterClasses: filterClasses,
		MinFrames:     minFrames,
		CooldownMs:    cooldownMs,
	}
	if (minFrames > 1 || cooldownMs > 0) && s.Temporal == nil {
		s.Temporal = utils.NewTemporalFilterState()
	}
}

// ─── MotionCompensationStage ─────────────────────────────────────────────

type MotionCompensationStage struct {
	Tracker pkgtracker.Tracker
	Log     *zap.SugaredLogger
}

func NewMotionCompensationStage(tracker pkgtracker.Tracker) *MotionCompensationStage {
	return &MotionCompensationStage{
		Tracker: tracker,
		Log: logger.With(
			zap.String("component", "motion_compensation_stage"),
		),
	}
}

func (s *MotionCompensationStage) Name() string { return core.StageMotionCompensation }

func (s *MotionCompensationStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return ctx.InferenceLagMs > 0 && ctx.InferenceLagMs <= 500 && len(ctx.Detections) > 0
}

func (s *MotionCompensationStage) Process(ctx *core.PipelineContext) error {
	lagMs := ctx.InferenceLagMs
	result := make([]*types.Detection, len(ctx.Detections))

	dt, hasDebug := s.Tracker.(pkgtracker.DebuggableTracker)
	trackMap := make(map[int]pkgtracker.TrackInfo)
	if hasDebug {
		snapshot := dt.Snapshot()
		for _, ti := range snapshot.Active {
			trackMap[ti.ID] = ti
		}
	}

	for i, det := range ctx.Detections {
		d := *det
		if det.TrackID > 0 && hasDebug {
			if ti, ok := trackMap[det.TrackID]; ok {
				_ = ti
			}
		}
		result[i] = &d
	}

	ctx.Detections = result

	if len(result) > 0 && ctx.FrameID%60 == 0 {
		s.Log.Debugw("motion compensation", "lagMs", lagMs, "detectionCount", len(result))
	}

	return nil
}

// ─── OverlayStage ────────────────────────────────────────────────────────

type OverlayStageV2 struct {
	OverlayMaxAge time.Duration
	DrawConfig    map[string]any
	Log           *zap.SugaredLogger
}

func NewOverlayStageV2(overlayMaxAge time.Duration) *OverlayStageV2 {
	return &OverlayStageV2{
		OverlayMaxAge: overlayMaxAge,
		Log: logger.With(
			zap.String("component", "overlay_stage"),
		),
	}
}

// NewOverlayStageFromParams creates an OverlayStage from a params map.
func NewOverlayStageFromParams(params map[string]any) *OverlayStageV2 {
	drawConfig := make(map[string]any)

	defaults := map[string]any{
		"draw_bbox": true, "draw_label": true, "draw_conf": true,
		"draw_mask": false, "draw_keypoints": false, "draw_skeleton": false,
		"keypoint_radius": 4, "keypoint_thresh": float32(0.5),
		"line_thickness": 2, "font_scale": 0.45,
		"ema_alpha": 0.75, "ema_max_age": 45,
		"draw_proximity": false, "draw_proximity_hud": false,
		"draw_depth_pip": false, "depth_pip_scale": 0.22,
		"proximity_safe_ratio": 0.15, "proximity_danger_ratio": 0.70,
	}
	for k, v := range defaults {
		drawConfig[k] = v
	}
	for k, v := range params {
		drawConfig[k] = v
	}

	return &OverlayStageV2{
		OverlayMaxAge: DefaultOverlayMaxAge,
		DrawConfig:    drawConfig,
		Log: logger.With(
			zap.String("component", "overlay_stage"),
		),
	}
}

func (s *OverlayStageV2) Name() string { return core.StageOverlay }

func (s *OverlayStageV2) ShouldProcess(ctx *core.PipelineContext) bool {
	return ctx.OverlayCtx != nil && ctx.OverlayCtx.Cache != nil
}

func (s *OverlayStageV2) Process(ctx *core.PipelineContext) error {
	maxAge := s.OverlayMaxAge
	if ctx.OverlayCtx.MaxAge > 0 {
		maxAge = ctx.OverlayCtx.MaxAge
	}

	ctx.DrawConfig = s.DrawConfig

	ctx.OverlayCtx.Cache.Set(ctx.ChannelID, &types.OverlayData{
		Detections:  types.CloneDetections(ctx.Detections),
		FrameID:     ctx.FrameID,
		Timestamp:   time.Now(),
		ExpireAt:    time.Now().Add(maxAge),
		FPS:         ctx.FPS,
		FrameWidth:  ctx.FrameWidth,
		FrameHeight: ctx.FrameHeight,
		DrawConfig:  maps.Clone(s.DrawConfig),
	})

	if ctx.FrameID%300 == 0 {
		s.Log.Debugw("overlay stage processed",
			"frameID", ctx.FrameID,
			"detectionCount", len(ctx.Detections),
			"maxAge", maxAge.String(),
		)
	}

	return nil
}

// ─── ProximityStage ──────────────────────────────────────────────────────

type ProximityStage struct {
	SafeRatio     float64
	DangerRatio   float64
	DepthMethod   string
	MinDepthRange float64
	Log           *zap.SugaredLogger
}

func NewProximityStage(safeRatio, dangerRatio float64, depthMethod string) *ProximityStage {
	return &ProximityStage{
		SafeRatio:     safeRatio,
		DangerRatio:   dangerRatio,
		DepthMethod:   depthMethod,
		MinDepthRange: 1e-5,
		Log:           logger.With(zap.String("stage", "proximity")),
	}
}

func (s *ProximityStage) Name() string { return core.StageProximity }

func (s *ProximityStage) ShouldProcess(ctx *core.PipelineContext) bool {
	depthCtx := core.GetStageData[core.DepthContext](ctx, string(core.DataDepth))
	return (depthCtx != nil || ctx.DepthCtx != nil) && len(ctx.Detections) > 0
}

func (s *ProximityStage) Process(ctx *core.PipelineContext) error {
	start := time.Now()

	depthCtx := core.GetStageData[core.DepthContext](ctx, string(core.DataDepth))
	if depthCtx == nil {
		depthCtx = ctx.DepthCtx
	}
	frameW, frameH := ctx.FrameWidth, ctx.FrameHeight
	if frameW == 0 || frameH == 0 {
		bounds := ctx.FrameImage.Bounds()
		frameW, frameH = bounds.Dx(), bounds.Dy()
	}

	for _, det := range ctx.Detections {
		info := s.computeProximity(det, depthCtx, frameW, frameH)
		if info == nil {
			continue
		}
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["proximity_pct"] = info.Percent
		det.Attributes["proximity_color"] = info.Color
		det.Attributes["depth_value"] = info.Depth
	}

	_ = time.Since(start)
	return nil
}

func (s *ProximityStage) computeProximity(det *types.Detection, depthCtx *core.DepthContext, frameW, frameH int) *core.ProximityInfo {
	depthW, depthH := depthCtx.Width, depthCtx.Height
	if depthW == 0 || depthH == 0 || frameW == 0 || frameH == 0 {
		return nil
	}

	x1 := max(0, int(float64(det.Box.Min.X)*float64(depthW)/float64(frameW)))
	y1 := max(0, int(float64(det.Box.Min.Y)*float64(depthH)/float64(frameH)))
	x2 := min(depthW, int(float64(det.Box.Max.X)*float64(depthW)/float64(frameW)))
	y2 := min(depthH, int(float64(det.Box.Max.Y)*float64(depthH)/float64(frameH)))

	if x2 <= x1 || y2 <= y1 {
		return nil
	}

	var depths []float32
	for y := y1; y < y2; y++ {
		for x := x1; x < x2; x++ {
			d := depthCtx.DepthMap[y*depthW+x]
			if !math.IsNaN(float64(d)) && d > 0 {
				depths = append(depths, d)
			}
		}
	}

	if len(depths) == 0 {
		return nil
	}

	var depthVal float32
	switch s.DepthMethod {
	case "mean":
		var sum float32
		for _, summand := range depths {
			sum += summand
		}
		depthVal = sum / float32(len(depths))
	case "min":
		depthVal = depths[0]
		for _, candidate := range depths[1:] {
			if candidate < depthVal {
				depthVal = candidate
			}
		}
	default:
		sort.Slice(depths, func(i, j int) bool { return depths[i] < depths[j] })
		depthVal = depths[len(depths)/2]
	}

	minD := depthCtx.MinDepth
	maxD := depthCtx.MaxDepth
	depthRange := maxD - minD
	if depthRange < float32(s.MinDepthRange) {
		depthRange = float32(s.MinDepthRange)
	}

	ratio := 1.0 - float64((depthVal-minD)/depthRange)
	ratio = math.Max(0.0, math.Min(1.0, ratio))
	proximityPct := int(ratio * 100)

	color := s.getProximityColor(ratio)

	return &core.ProximityInfo{
		Percent: proximityPct,
		Color:   color,
		Depth:   depthVal,
	}
}

func (s *ProximityStage) getProximityColor(ratio float64) string {
	if ratio <= s.SafeRatio {
		return "green"
	}
	if ratio >= s.DangerRatio {
		return "red"
	}
	rescaled := (ratio - s.SafeRatio) / (s.DangerRatio - s.SafeRatio)
	if rescaled < 0.5 {
		return "yellow"
	}
	return "orange"
}
