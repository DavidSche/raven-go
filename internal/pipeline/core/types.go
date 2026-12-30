// Package core defines the stable contracts for the pipeline system.
//
// All stage and rule implementations depend ONLY on this package.
// The dependency direction is strictly:
//
//	core ← stages/* ← engine ← facade (pipeline root)
//	core ← rules/*  ← engine ← facade (pipeline root)
//	core ← dsl
//
// No sub-package may import the root pipeline package.
package core

import (
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── Core Interfaces ─────────────────────────────────────────────────────

// PipelineStage is the interface every pipeline stage must implement.
type PipelineStage interface {
	Name() string
	Process(ctx *PipelineContext) error
	ShouldProcess(ctx *PipelineContext) bool
}

// Rule is the interface every rule must implement.
type Rule interface {
	ID() string
	Type() string
	Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *RuleContext) []*RuleEvent
	Cleanup(now time.Time)
}

// FilteringRule extends Rule with a filter hint.
type FilteringRule interface {
	Rule
	ShouldFilter() bool
}

// ─── Pipeline Context ────────────────────────────────────────────────────

// PipelineContext carries frame-level data through the pipeline.
type PipelineContext struct {
	ChannelID      string
	FrameID        int64
	StreamPTS      time.Duration
	FrameWidth     int
	FrameHeight    int
	FrameImage     image.Image
	Timestamp      time.Time
	Detections     []*types.Detection
	Events         []*events.Event
	Result         *types.InferenceResult
	FPS            float64
	InferenceLagMs float64
	DrawConfig     map[string]any

	// StageData is a generic key-value store for inter-stage communication.
	// Stages write their output here; downstream stages read from it.
	// Use GetStageData[T] / SetStageData for type-safe access.
	//
	// Convention: key = stage name (e.g. "depth", "roi", "tracker")
	StageData map[string]any

	// Legacy typed fields — kept for backward compatibility during migration.
	// New stages should use StageData instead of adding new fields here.
	// M3/DEPRECATED: 以下字段迁移至 StageData，删除于 2026-10-01。
	// 迁移目标：TrackerCtx→StageData[core.StageTracker]、OverlayCtx→StageData[core.StageOverlay]、
	// ROICtx→StageData[core.StageROI]、DepthCtx→StageData[core.StageDepth]、
	// TimelineStore→StageData[core.StageTimeline]
	TrackerCtx    *TrackerContext
	OverlayCtx    *OverlayContext
	ROICtx        *ROIContext
	DepthCtx      *DepthContext
	TimelineStore FrameTimelineStorer

	Errors []error
	Trace  []StageTrace
}

// NewPipelineContext creates a new PipelineContext with initialized maps.
func NewPipelineContext() *PipelineContext {
	return &PipelineContext{
		Events:     make([]*events.Event, 0),
		Errors:     make([]error, 0),
		Trace:      make([]StageTrace, 0),
		StageData:  make(map[string]any),
		TrackerCtx: &TrackerContext{TrackIDVersion: make(map[int]uint64)},
	}
}

// GetStageData retrieves typed stage data from the context.
// Returns nil if the key doesn't exist or the type doesn't match.
func GetStageData[T any](ctx *PipelineContext, key string) *T {
	val, ok := ctx.StageData[key]
	if !ok {
		return nil
	}
	typed, ok := val.(*T)
	if !ok {
		return nil
	}
	return typed
}

// SetStageData stores typed stage data in the context.
func SetStageData[T any](ctx *PipelineContext, key string, val *T) {
	ctx.StageData[key] = val
}

func (ctx *PipelineContext) AddEvent(event *events.Event) {
	ctx.Events = append(ctx.Events, event)
}

func (ctx *PipelineContext) AddError(err error) {
	ctx.Errors = append(ctx.Errors, err)
}

func (ctx *PipelineContext) HasErrors() bool {
	return len(ctx.Errors) > 0
}

func (ctx *PipelineContext) RecordTrace(stageName string, start time.Time, dur time.Duration, err error, skipped bool) {
	ctx.Trace = append(ctx.Trace, StageTrace{
		StageName: stageName,
		StartTime: start,
		Duration:  dur,
		Error:     err,
		Skipped:   skipped,
	})
}

func (ctx *PipelineContext) TraceSummary() string {
	if len(ctx.Trace) == 0 {
		return "no trace"
	}
	total := time.Duration(0)
	skipped := 0
	details := make([]string, 0, len(ctx.Trace))
	for _, t := range ctx.Trace {
		total += t.Duration
		if t.Skipped {
			skipped++
			details = append(details, fmt.Sprintf("%s:skip", t.StageName))
		} else if t.Error != nil {
			details = append(details, fmt.Sprintf("%s:%v(err)", t.StageName, t.Duration))
		} else {
			details = append(details, fmt.Sprintf("%s:%v", t.StageName, t.Duration))
		}
	}
	return fmt.Sprintf("stages=%d total=%v skipped=%d errors=%d [%s]", len(ctx.Trace), total, skipped, len(ctx.Errors), fmt.Sprintf("%v", details))
}

// ─── Stage Types ─────────────────────────────────────────────────────────

// StageMetrics holds performance metrics for a pipeline stage.
type StageMetrics struct {
	ProcessCount uint64 `json:"process_count"`
	ErrorCount   uint64 `json:"error_count"`
	TotalTimeMs  uint64 `json:"total_time_ms"`
	LastTimeMs   uint64 `json:"last_time_ms"`
}

// StageTrace records the execution trace of a single stage.
type StageTrace struct {
	StageName string
	StartTime time.Time
	Duration  time.Duration
	Error     error
	Skipped   bool
}

// StageConfig is the normalized configuration for a single pipeline stage.
type StageConfig struct {
	Name     string
	Enabled  bool
	Params   map[string]any
	ModelKey string
	Mode     string
}

// ─── Rule Types ──────────────────────────────────────────────────────────

// RuleContext carries context for rule evaluation.
type RuleContext struct {
	ChannelID     string
	FrameID       int64
	StreamPTS     time.Duration
	Frame         image.Image
	Timestamp     time.Time
	TimelineStore FrameTimelineStorer
	Anomaly       *types.AnomalySummary
}

// RuleEvent represents an event produced by a rule evaluation.
type RuleEvent struct {
	EventType  string
	ROI        *types.ROI
	Detection  *types.Detection
	TrackID    int
	Duration   time.Duration
	Attributes map[string]any
	ScenarioID string
}

// TrackROIState tracks a detection's relationship with an ROI over time.
type TrackROIState struct {
	TrackID       int
	ROI           *types.ROI
	EnterTime     time.Time
	LastSeen      time.Time
	LastDwellTime time.Time
	TotalTime     time.Duration
	IsInside      bool
	EventTrigger  map[string]bool
}

// ─── Feature Context Types ───────────────────────────────────────────────
// These are transitional — they will eventually move to their feature packages.
// M3/DEPRECATED: 以下过渡类型迁移至 StageData 后删除，删除于 2026-10-01。

// TrackerContext holds tracker state.
type TrackerContext struct {
	TrackIDVersion map[int]uint64
}

// OverlayContext holds overlay rendering state.
type OverlayContext struct {
	Cache  *types.OverlayCache
	MaxAge time.Duration
}

// ROIContext holds ROI evaluation state.
type ROIContext struct {
	Regions    []*DetectedRegionRef
	FrameImage image.Image
	FrameID    int64
	StreamPTS  time.Duration
}

// DepthContext holds depth estimation results for the current frame.
type DepthContext struct {
	DepthMap []float32 // H × W depth values (larger = closer)
	Width    int
	Height   int
	MinDepth float32
	MaxDepth float32
	ModelKey string
}

// ProximityInfo holds proximity calculation results for a detection.
type ProximityInfo struct {
	Percent int     // 0-100 proximity percentage
	Color   string  // "green" / "yellow" / "orange" / "red"
	Depth   float32 // median depth value
}

// ─── Shared Value Types ──────────────────────────────────────────────────

// FrameTimelineStorer is the interface for frame timeline storage.
// This allows core to reference it without importing the concrete implementation.
type FrameTimelineStorer interface {
	QueryTemporal(channelID string, centerPTS time.Duration, window time.Duration) any
	LatestModelResult(channelID string, modelKey string) any
}
