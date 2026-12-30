package core

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/events"
	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// StageFactory creates a PipelineStage from config and shared dependencies.
// Return nil to indicate the stage should be silently skipped (not even disabled).
type StageFactory func(sc StageConfig, deps StageDeps) PipelineStage

// StageDeps holds shared dependencies that stage factories may need.
type StageDeps struct {
	ChannelID      string
	Tracker        pkgtracker.Tracker
	RuleEngine     RuleEvaluator
	DepthProvider  DepthEngineProvider
	InferenceMgr   InferenceManager
	DataBus        DataBusPublisher
	Config         *config.Config
	ResolvedConfig config.ResolvedChannelConfig
	Log            Logger
}

// ROIManagerRef is the narrow interface exposed through RuleFactoryDeps.
// It provides only the methods needed by rule factories and adapters.
// For DSL-specific methods (GetAllRegionsAsROIRegion, etc.), callers can
// type-assert to dsl.ROIProvider since ROIManager implements both interfaces.
// M2: GetLineRef 提升为接口方法，消除运行时类型断言偷取线段能力。
type ROIManagerRef interface {
	GetRegion(id string) *types.ROI
	GetRegionName(id string) string
	IsPointInROI(normX, normY float64, roiID string) bool
	// GetLineRef 返回指定 ID 的线段定义（值拷贝）；不存在返回零值。
	// 调用方应优先使用本方法替代运行时类型断言。
	GetLineRef(id string) LineDefRef
}

// LineDefRef 描述线段定义（避免 core 直接依赖 spatial 包）。
// M2: 引入引用类型替代 ROIManagerRef 中对 *spatial.LineDef 的直接依赖。
type LineDefRef struct {
	ID   string
	Name string
	X1   float64
	Y1   float64
	X2   float64
	Y2   float64
}

// RuleFactoryDeps holds dependencies available to rule factories.
type RuleFactoryDeps struct {
	ROIManager           ROIManagerRef
	DefaultLoiteringTime float64 // seconds
}

// RuleEvaluator provides rule evaluation capabilities.
// M4: 新增 AttachGroup/DetachGroup/AddGlobalRule 方法，使调用方无需类型断言即可管理规则组。
type RuleEvaluator interface {
	Process(detections []*types.Detection, frameWidth, frameHeight int, ctx *RuleContext) ([]*types.Detection, []*RuleEvent)
	HasROIRules() bool
	HasGlobalRules() bool
	// AttachGroup attaches a set of ROI and global rules under the given scenario.
	AttachGroup(scenarioID string, roiRules []Rule, globalRules []Rule)
	// DetachGroup removes all rules associated with the given scenario.
	DetachGroup(scenarioID string)
	// AddGlobalRule adds a single global rule.
	AddGlobalRule(rule Rule)
}

// ROIManagerProvider provides ROI management capabilities.
type ROIManagerProvider interface {
	GetEnabledROIs() []*types.ROI
	GetROI(id string) *types.ROI
	GetLines() []ROILine
	SyncROIRules(scenarioID string, polygons []ROIPolygonData, globalRules []ROIPolygonData)
}

// ROILine describes a line crossing detection boundary.
type ROILine struct {
	ID             string
	Name           string
	X1, Y1, X2, Y2 float64
}

// ROIPolygonData describes an ROI polygon configuration.
type ROIPolygonData struct {
	ID         string
	ScenarioID string
	Type       string
	Config     map[string]any
	Enabled    bool
}

// DepthEngineProvider provides depth estimation capabilities.
type DepthEngineProvider interface {
	GetDepthEngine(modelKey string) DepthEngine
}

// DepthEngine performs depth estimation on a single frame.
type DepthEngine interface {
	PredictDepth(img image.Image) (*DepthResult, error)
}

// DepthResult holds the output of a depth estimation.
type DepthResult struct {
	Depth    []float32
	Width    int
	Height   int
	MinDepth float32
	MaxDepth float32
}

// InferenceManager provides access to inference engines.
type InferenceManager interface {
	DetectROI(img image.Image, modelKey string, taskType string) ([]*DetectedRegionRef, error)
}

// ROITaskSubmitter submits ROI inference tasks asynchronously.
// M1: 窄接口，使 pipeline 根包不再依赖 internal/inference 具体类型。
type ROITaskSubmitter interface {
	SubmitROITask(channelID string, frameID int64, img image.Image, modelKey string, taskType string, captureTime time.Time, streamPTS time.Duration, roiOffset image.Point, roiTrackID int) error
}

// DetectedRegionRef is a reference to a detected region (avoids importing stages.DetectedRegion).
type DetectedRegionRef struct {
	Label      string
	Box        image.Rectangle
	Score      float32
	TrackID    int64
	SourceTask string
}

// DataBusPublisher publishes data to the AI data bus.
type DataBusPublisher interface {
	Publish(data any)
}

// Logger provides structured logging.
type Logger interface {
	Debugw(msg string, keysAndValues ...any)
	Infow(msg string, keysAndValues ...any)
	Warnw(msg string, keysAndValues ...any)
	Errorw(msg string, keysAndValues ...any)
}

// TriggerEventType is the event routing key used by TriggerIndex for rule dispatch.
// This is distinct from events.EventType which represents alarm event categories.
type TriggerEventType string

const (
	TriggerEventEnterRegion TriggerEventType = "enter_region"
	TriggerEventExitRegion  TriggerEventType = "exit_region"
	TriggerEventDwell       TriggerEventType = "dwell"
	TriggerEventObjectCount TriggerEventType = "object_count"
	TriggerEventCrossLine   TriggerEventType = "cross_line"
)

// RuleTypeDescriptor describes a rule type and its event mapping.
// Core keeps the canonical type so registries and callers can share one contract.
// M11/DEPRECATED: TriggerEvent 字段随 M7 triggerIndex 删除已失去消费者，删除于 2026-10-15。
type RuleTypeDescriptor struct {
	Type          string
	Aliases       []string
	EventType     events.EventType
	EventPriority events.EventPriority
	TriggerEvent  TriggerEventType // routing key for TriggerIndex dispatch (M7: triggerIndex 已移除)
	Factory       func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule
}
