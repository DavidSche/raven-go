package scenario

import (
	"context"
	"image"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
)

const (
	RuntimeModeIdle           = "idle"
	RuntimeModePreview        = "preview"
	RuntimeModeScenarioActive = "scenario_active"
	RuntimeModeMultiScenario  = "multi_scenario"
	RuntimeModeMaintenance    = "maintenance"

	RuntimeStateInit     = "init"
	RuntimeStateStarting = "starting"
	RuntimeStateRunning  = "running"
	RuntimeStateStopping = "stopping"
	RuntimeStateStopped  = "stopped"
	RuntimeStateFailed   = "failed"

	RuntimeHealthHealthy    = "healthy"
	RuntimeHealthDegraded   = "degraded"
	RuntimeHealthStarving   = "starving"
	RuntimeHealthOverloaded = "overloaded"

	// 默认值，实际从 config.Scenario 读取
	defaultIdleTimeoutMs     = 300000 // 5 分钟
	defaultCleanupIntervalMs = 60000  // 1 分钟
	defaultReleaseTimeoutMs  = 10000  // 10 秒
	defaultTrackTTL          = 5
)

type ScenarioAttachment struct {
	ScenarioID    string
	TaskTypes     []string
	SpatialAssets []pipeline.SpatialAssetDef
	DSLRules      []*dsl.DSLRuleDef
	Display       string // "always" | "on_demand" | "hidden"
	AttachedAt    time.Time
}

type ChannelRuntime struct {
	ChannelID         string
	TaskPipelines     map[string]*TaskPipeline
	OverlayCache      *OverlayFrameCache
	OverlayComposer   *AIOverlayComposer
	FrameQueue        *FrameQueue
	FrameDistributor  *FrameDistributor
	State             string
	Mode              string
	Health            string
	DisplayMode       string // effective display mode: "always" | "on_demand" | "hidden"
	AttachedScenarios map[string]*ScenarioAttachment

	channel       *channel.Channel
	inferenceSvc  InferenceService
	depthProvider core.DepthEngineProvider
	webrtcEp      *internalwebrtc.Endpoint
	bridge        *internalwebrtc.PipelineBridge
	eventBus      events.EventBus
	stateStore    *ChannelStateStore
	timelineStore *engine.FrameTimelineStore
	dataBus       stages.AIDataBus
	cfg           *config.Config
	resolvedCfg   config.ResolvedChannelConfig
	taskModes     map[string]string

	cleanupCancel context.CancelFunc
	frameSub      *channel.LatestFrameChannel
	frameDone     chan struct{}
	prevMode      string
	rawFrame      image.Image
	rawFrameMu    sync.RWMutex
	mu            sync.RWMutex
	log           *zap.SugaredLogger
	notifier      Notifier

	// frameCache stores recent frames keyed by FrameID so that
	// HandleInferenceResult can retrieve the exact frame that produced
	// the detections, avoiding temporal mismatch (detection boxes from
	// frame N drawn on frame N+k).
	frameCache   map[int64]image.Image
	frameCacheMu sync.RWMutex
}

func NewChannelRuntime(
	channelID string,
	ch *channel.Channel,
	inferenceSvc InferenceService,
	depthProvider core.DepthEngineProvider,
	webrtcEp *internalwebrtc.Endpoint,
	bridge *internalwebrtc.PipelineBridge,
	eventBus events.EventBus,
	stateStore *ChannelStateStore,
	timelineStore *engine.FrameTimelineStore,
	cfg *config.Config,
	resolvedCfg config.ResolvedChannelConfig,
) *ChannelRuntime {
	return &ChannelRuntime{
		ChannelID:         channelID,
		TaskPipelines:     make(map[string]*TaskPipeline),
		OverlayCache:      NewOverlayFrameCache(defaultTrackTTL),
		FrameQueue:        NewFrameQueue(DefaultFrameQueueCapacity),
		FrameDistributor:  NewFrameDistributor(),
		State:             RuntimeStateInit,
		Mode:              RuntimeModeIdle,
		Health:            RuntimeHealthHealthy,
		AttachedScenarios: make(map[string]*ScenarioAttachment),

		channel:       ch,
		inferenceSvc:  inferenceSvc,
		depthProvider: depthProvider,
		webrtcEp:      webrtcEp,
		bridge:        bridge,
		eventBus:      eventBus,
		stateStore:    stateStore,
		timelineStore: timelineStore,
		dataBus:       stages.NewAIDataBus(),
		cfg:           cfg,
		resolvedCfg:   resolvedCfg,
		frameCache:    make(map[int64]image.Image, 32),
		log: logger.With(
			zap.String("component", "channel_runtime"),
			zap.String("channelID", channelID),
		),
	}
}
