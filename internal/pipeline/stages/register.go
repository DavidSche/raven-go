package stages

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	broadcastpkg "github.com/DavidSche/raven-go/internal/pipeline/stages/broadcast"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/class_counter"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/collision_warning"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/density_estimator"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/depth"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/distance_estimate"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/dwell_time"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/filter"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/heatmap"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/homography"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/lane_detect"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/mask_analyzer"
	motioncomppkg "github.com/DavidSche/raven-go/internal/pipeline/stages/motion_compensation"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/ocr"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/overlay"
	posepkg "github.com/DavidSche/raven-go/internal/pipeline/stages/pose"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/proximity"
	segmentationpkg "github.com/DavidSche/raven-go/internal/pipeline/stages/segmentation"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages/speed_estimator"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/tracker"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// ─── Descriptors (single source of truth) ─────────────────────────────────
// Each ComponentDescriptor defines the metadata for a stage.
// The init() function registers both Descriptor and Factory with core.RegisterComponentStage.

// ─── Tracker ──────────────────────────────────────────────────────────────

var TrackerDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageTracker,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Object Tracker",
	Description:        "Tracks detected objects across frames using ByteTrack or other tracking algorithms",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataTracks},
	ProvidesCapability: []core.CapabilityID{"tracking", "multi_object"},
	ConfigZero:         tracker.TrackerConfig{},
	Stage:              &core.StageExt{},
}

// ─── Filter ───────────────────────────────────────────────────────────────

var FilterDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageFilter,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Detection Filter",
	Description:        "Filters detections by confidence, size, class, and temporal persistence",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataDetections},
	ProvidesCapability: []core.CapabilityID{"filtering", "temporal_filtering"},
	ConfigZero:         filter.FilterConfig{},
	Stage:              &core.StageExt{},
}

// ─── Overlay ──────────────────────────────────────────────────────────────

var OverlayDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageOverlay,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Overlay Renderer",
	Description:        "Renders detection bounding boxes, masks, and annotations on video frames",
	Category:           string(core.CategoryOutput),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"rendering", "visualization"},
	ConfigZero:         overlay.OverlayConfig{},
	Stage:              &core.StageExt{},
}

// ─── Depth ────────────────────────────────────────────────────────────────

var DepthDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageDepth,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Depth Estimation",
	Description:        "Performs monocular depth estimation using DepthAnything or similar models",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataDepth},
	ProvidesCapability: []core.CapabilityID{"depth_estimation", "monocular"},
	ConfigZero:         depth.DepthConfig{},
	Stage:              &core.StageExt{},
}

// ─── Proximity ────────────────────────────────────────────────────────────

var ProximityDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageProximity,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Proximity Detection",
	Description:        "Detects object proximity based on depth map values and configurable thresholds",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataDepth},
	ProvidesData:       []core.DataKey{core.DataProximity},
	ProvidesCapability: []core.CapabilityID{"proximity_detection", "safety"},
	ConfigZero:         proximity.ProximityConfig{},
	Stage:              &core.StageExt{},
}

// ─── Motion Compensation ──────────────────────────────────────────────────

var MotionCompensationDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageMotionCompensation,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Motion Compensation",
	Description:        "Compensates for camera motion to stabilize detection tracking",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
	ProvidesData:       []core.DataKey{core.DataTracks},
	ProvidesCapability: []core.CapabilityID{"motion_compensation", "stabilization"},
	ConfigZero:         motioncomppkg.MotionCompensationConfig{},
	Stage:              &core.StageExt{},
}

// ─── Rule Engine ──────────────────────────────────────────────────────────

var RuleEngineDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageRuleEngine,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Rule Engine",
	Description:        "Evaluates business rules on detections including dwell time, collision warning, and custom temporal rules",
	Category:           string(core.CategoryAnalytics),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"rule_evaluation", "temporal_rules", "collision_warning", "dwell_time"},
	// ConfigZero is set in stage_factory_init.go (depends on pipeline.RuleEngineConfig)
	Stage: &core.StageExt{},
}

// ─── Broadcast ────────────────────────────────────────────────────────────

var BroadcastDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageBroadcast,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Broadcast",
	Description:        "Broadcasts pipeline results to external subscribers via WebSocket or HTTP",
	Category:           string(core.CategoryOutput),
	RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"publishing", "websocket"},
	ConfigZero:         broadcastpkg.BroadcastConfig{},
	Stage:              &core.StageExt{},
}

// ─── Segmentation ─────────────────────────────────────────────────────────

var SegmentationDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageSegmentation,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Segmentation",
	Description:        "Extracts and analyzes instance segmentation masks from detection results",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataMasks},
	ProvidesCapability: []core.CapabilityID{"segmentation", "mask_analysis"},
	ConfigZero:         segmentationpkg.SegmentationConfig{},
	Stage:              &core.StageExt{},
}

// ─── OCR ──────────────────────────────────────────────────────────────────

var OCRDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageOCR,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "OCR",
	Description:        "Extracts and processes OCR text recognition results from detection attributes",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"ocr", "text_recognition"},
	ConfigZero:         ocr.OCRConfig{},
	Stage:              &core.StageExt{},
}

// ─── Pose ─────────────────────────────────────────────────────────────────

var PoseDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StagePose,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "Pose Estimation",
	Description:        "Extracts and analyzes human pose keypoints from detection results",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       []core.DataKey{core.DataKeypoints},
	ProvidesCapability: []core.CapabilityID{"pose_estimation", "keypoint_detection"},
	ConfigZero:         posepkg.PoseConfig{},
	Stage:              &core.StageExt{},
}

// ─── ROI Fetch ────────────────────────────────────────────────────────────

var ROIFetchDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageROIFetch,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "ROI Fetch",
	Description:        "Fetches ROI region definitions and crops video frames for specialized inference",
	Category:           string(core.CategoryInput),
	RequiresData:       nil,
	ProvidesData:       []core.DataKey{core.DataDetections},
	ProvidesCapability: []core.CapabilityID{"roi_fetch", "cropping"},
	Stage:              &core.StageExt{},
}

// ─── ROI Result Publish ───────────────────────────────────────────────────

var ROIResultPublishDescriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageROIResultPublish,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "ROI Result Publish",
	Description:        "Publishes ROI inference results to the AI data bus",
	Category:           string(core.CategoryOutput),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"publishing"},
	Stage:              &core.StageExt{},
}

// ─── init() — register all stages defined in this package ─────────────────

func init() {
	core.RegisterComponentStage(TrackerDescriptor, newTrackerFromConfig)
	core.RegisterComponentStage(FilterDescriptor, newFilterFromConfig)
	core.RegisterComponentStage(OverlayDescriptor, newOverlayFromConfig)
	core.RegisterComponentStage(DepthDescriptor, newDepthFromConfig)
	core.RegisterComponentStage(ProximityDescriptor, newProximityFromConfig)
	core.RegisterComponentStage(MotionCompensationDescriptor, newMotionCompensationFromConfig)
	// RuleEngine is registered by pipeline root package (depends on engine.GetRuleTypeDescriptor)
	core.RegisterComponentStage(BroadcastDescriptor, newBroadcastFromConfig)
	core.RegisterComponentStage(SegmentationDescriptor, newSegmentationFromConfig)
	core.RegisterComponentStage(OCRDescriptor, newOCRFromConfig)
	core.RegisterComponentStage(PoseDescriptor, newPoseFromConfig)
	core.RegisterComponentStage(ROIFetchDescriptor, newPlaceholderStage(core.StageROIFetch))
	core.RegisterComponentStage(ROIResultPublishDescriptor, newPlaceholderStage(core.StageROIResultPublish))
}

// ─── Factory functions ────────────────────────────────────────────────────

func newTrackerFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	return NewTrackerStageV3(deps.Tracker, deps.ChannelID)
}

func newFilterFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[filter.FilterConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志，避免静默回退到硬编码默认值
		logger.Warnw("filter stage config parse failed, falling back to defaults",
			"stage", core.StageFilter, "error", err,
		)
		return NewFilterStageV2(5, 0.3, 0, nil, 1, 0)
	}
	return NewFilterStageV2(cfg.MinBoxSize, float32(cfg.MinConf), cfg.MaxObjects, cfg.FilterClasses, cfg.MinFrames, cfg.CooldownMs)
}

func newOverlayFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[overlay.OverlayConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("overlay stage config parse failed, falling back to defaults",
			"stage", core.StageOverlay, "error", err,
		)
		cfg = DefaultOverlayConfig()
	}
	return NewOverlayStageFromConfig(cfg)
}

func newDepthFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[depth.DepthConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("depth stage config parse failed, falling back to defaults",
			"stage", core.StageDepth, "error", err,
		)
		defaultCfg := depth.DepthConfig{ModelKey: "depth_anything_v3"}
		cfg = &defaultCfg
	}
	if deps.DepthProvider != nil {
		return NewDepthStage(deps.DepthProvider, cfg.ModelKey)
	}
	return &disabledStage{name: core.StageDepth}
}

func newProximityFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[proximity.ProximityConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("proximity stage config parse failed, falling back to defaults",
			"stage", core.StageProximity, "error", err,
		)
		defaultCfg := proximity.ProximityConfig{SafeRatio: 0.15, DangerRatio: 0.70, DepthMethod: "median"}
		cfg = &defaultCfg
	}
	return NewProximityStage(cfg.SafeRatio, cfg.DangerRatio, cfg.DepthMethod)
}

func newMotionCompensationFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	return NewMotionCompensationStage(deps.Tracker)
}

func newBroadcastFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	// broadcast stage has been migrated to PipelineBridge, handled outside pipeline.
	// M25: 返回 disabledStage 而非 nil，避免下游未做 nil 检查导致 panic（规范 8.2）
	logger.Warnw("broadcast stage selected but has been migrated to PipelineBridge, returning disabled stage",
		"stage", core.StageBroadcast,
	)
	return &disabledStage{name: core.StageBroadcast}
}

func newSegmentationFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[segmentationpkg.SegmentationConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("segmentation stage config parse failed, falling back to defaults",
			"stage", core.StageSegmentation, "error", err,
		)
		cfg = &segmentationpkg.SegmentationConfig{MinConf: 0.25, MinMaskArea: 100}
	}
	return segmentationpkg.NewSegmentationStage(cfg)
}

func newOCRFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[ocr.OCRConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("ocr stage config parse failed, falling back to defaults",
			"stage", core.StageOCR, "error", err,
		)
		cfg = &ocr.OCRConfig{MinConf: 0.5, Language: "en"}
	}
	return ocr.NewOCRStage(cfg)
}

func newPoseFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[posepkg.PoseConfig](sc.Params)
	if err != nil {
		// M24: 配置解析失败时记录 warn 日志
		logger.Warnw("pose stage config parse failed, falling back to defaults",
			"stage", core.StagePose, "error", err,
		)
		cfg = &posepkg.PoseConfig{MinConf: 0.25, MinKeypointConf: 0.3}
	}
	return posepkg.NewPoseStage(cfg)
}

// newPlaceholderStage returns a factory that always creates a disabled stage.
func newPlaceholderStage(name string) core.StageFactory {
	return func(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
		return &disabledStage{name: name}
	}
}

// ─── local types ──────────────────────────────────────────────────────────

// disabledStage is a no-op stage that never processes.
type disabledStage struct{ name string }

func (s *disabledStage) Name() string                               { return s.name }
func (s *disabledStage) ShouldProcess(_ *core.PipelineContext) bool { return false }
func (s *disabledStage) Process(_ *core.PipelineContext) error      { return nil }
