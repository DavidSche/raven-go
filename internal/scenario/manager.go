package scenario

import (
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/store"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// Notifier 场景模块通知接口
type Notifier interface {
	ScenarioStartFailed(scenarioID, message string, meta map[string]any)
	ScenarioPipelineError(scenarioID, message string, meta map[string]any)
}

type Manager struct {
	store        store.Store
	channelMgr   *channel.Manager
	inferenceSvc InferenceService
	// M5: InferenceService 接口替代 *inference.Manager，按 §6.3 注入。
	// 深度引擎适配由 depthProvider 单独注入（组合根负责创建 NewInferenceDepthProvider）。
	depthProvider core.DepthEngineProvider
	webrtcEp      *internalwebrtc.Endpoint
	bridge        *internalwebrtc.PipelineBridge
	eventBus      events.EventBus
	cfg           *config.Config
	notifier      Notifier

	runtimes map[string]*ChannelRuntime
	rtMu     sync.RWMutex

	// deployMu 保护 Deploy/Stop/Delete 的读-改-写原子性，防止并发 TOCTOU
	deployMu sync.Mutex

	stateStore    *ChannelStateStore
	timelineStore *engine.FrameTimelineStore
	ruleEngine    *ScenarioRuleEngine

	log *zap.SugaredLogger
}

func NewManager(s store.Store, channelMgr *channel.Manager, cfg *config.Config) *Manager {
	return &Manager{
		store:         s,
		channelMgr:    channelMgr,
		cfg:           cfg,
		runtimes:      make(map[string]*ChannelRuntime),
		stateStore:    NewChannelStateStore(),
		timelineStore: engine.NewFrameTimelineStore(300, 5*time.Second),
		log: logger.With(
			zap.String("component", "scenario_manager"),
		),
	}
}

func (m *Manager) SetInferenceService(svc InferenceService) {
	m.inferenceSvc = svc
}

// SetDepthProvider sets the depth engine provider.
// 深度引擎适配由组合根（main.go）创建并注入，避免 scenario 包直接依赖
// internal/inference 的具体类型以及 inference.DepthEngine → core.DepthEngine 的类型转换。
func (m *Manager) SetDepthProvider(dp core.DepthEngineProvider) {
	m.depthProvider = dp
}

func (m *Manager) SetWebRTCEndpoint(ep *internalwebrtc.Endpoint) {
	m.webrtcEp = ep
	m.bridge = internalwebrtc.NewPipelineBridge(ep, 1)
}

func (m *Manager) SetEventBus(bus events.EventBus) {
	m.eventBus = bus
	if m.ruleEngine == nil {
		m.ruleEngine = NewScenarioRuleEngine(m.stateStore, bus)
		m.ruleEngine.SetTimelineStore(m.timelineStore)
		m.ruleEngine.StartEvaluationLoop(2 * time.Second)
	} else {
		m.ruleEngine.eventBus = bus
	}
}

func (m *Manager) SetNotifier(n Notifier) {
	// 在 rtMu 保护下读写 m.notifier，与 EnsureChannelRuntime 的读取保持 happens-before
	m.rtMu.Lock()
	m.notifier = n
	for _, rt := range m.runtimes {
		rt.SetNotifier(n)
	}
	m.rtMu.Unlock()
}
