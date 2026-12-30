// Package app 提供应用级别的基础设施：EventBus、WebSocket、组件装配启动。
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models" // 注册所有模型到 inference 注册表
	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/internal/integration/labelstudio"
	"github.com/DavidSche/raven-go/internal/notification"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/seed"
	"github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// App 是应用组件的容器，封装了所有核心组件的初始化和生命周期管理。
// main.go 只负责：加载配置 → Bootstrap → 路由 → HTTP 启动 → 信号等待 → Shutdown。
type App struct {
	Config         *config.Config
	Store          store.Store
	ChannelMgr     *channel.Manager
	InferenceMgr   *inference.Manager
	WebRTCEp       *webrtc.Endpoint
	IntegrationMgr *integration.Manager
	ScenarioMgr    *scenario.Manager
	NotifSvc       *notification.Service
	PackageWatcher *scenario.PackageWatcher
	EventBus       events.EventBus
	WebSocketSub   *events.WebSocketSubscriber
	DriverRegistry *integration.DriverRegistry

	// rootCtx / rootCancel 作为所有后台 goroutine 的生命周期根上下文
	rootCtx    context.Context
	rootCancel context.CancelFunc
}

// RootContext 返回应用根上下文：所有后台 goroutine（含路由层启动的清理循环）
// 应绑定该上下文，使其在 App.Shutdown 取消 rootCancel 时一并停止，而非等到进程退出。
func (a *App) RootContext() context.Context {
	return a.rootCtx
}

// Bootstrap 按依赖顺序初始化所有组件。
// 顺序：配置→日志→EventBus→Store→组件初始化→通知→模型同步→场景包→集成。
func Bootstrap(cfg *config.Config) (*App, error) {
	a := &App{Config: cfg}
	a.rootCtx, a.rootCancel = context.WithCancel(context.Background())

	// 1. 基础设施层
	a.initEventInfra()

	// 2. 数据层
	if err := a.initStore(); err != nil {
		return nil, err
	}

	// 3. 同步配置
	a.syncConfigWithStore()

	// 4. 核心组件
	if err := a.initCoreComponents(); err != nil {
		return nil, err
	}

	// 5. 通知服务
	a.initNotificationService()
	a.wireNotifiers()

	// 6. 模型同步
	a.syncModels()

	// 7. 场景包监听
	a.initPackageWatcher()

	// 8. 订阅者
	a.loadSubscribers()

	// 9. 集成管理器
	a.initIntegrationManager()

	logger.Infow("========================================")
	logger.Infow("all components initialized successfully")
	logger.Infow("========================================")

	return a, nil
}

// Shutdown 按依赖逆序优雅关闭所有组件。
func (a *App) Shutdown(ctx context.Context) {
	// 取消根上下文，通知所有后台 goroutine 停止
	if a.rootCancel != nil {
		a.rootCancel()
	}
	logger.Infow("starting graceful shutdown...")

	// 关闭通知服务（不再发送新通知）
	if a.NotifSvc != nil {
		a.NotifSvc.SystemShutdown("系统正在关闭", nil)
	}

	// 关闭集成管理器
	if a.IntegrationMgr != nil {
		a.IntegrationMgr.StopAll()
	}

	// 关闭场景包监听
	if a.PackageWatcher != nil {
		a.PackageWatcher.Stop()
	}

	// 关闭通道
	if a.ChannelMgr != nil {
		channelStopStart := time.Now()
		logger.Infow("stopping all channels...")
		if err := a.ChannelMgr.StopAllWithTimeout(20 * time.Second); err != nil {
			logger.Errorw("failed to stop channels", "error", err)
		} else {
			logger.Infow("all channels stopped", "elapsed", time.Since(channelStopStart).String())
		}
	}

	// 关闭推理引擎
	if a.InferenceMgr != nil {
		infStopStart := time.Now()
		logger.Infow("stopping inference manager...")
		if err := a.InferenceMgr.StopWithTimeout(15 * time.Second); err != nil {
			logger.Errorw("failed to stop inference manager", "error", err)
		} else {
			logger.Infow("inference manager stopped", "elapsed", time.Since(infStopStart).String())
		}
	}

	// 关闭 WebRTC
	if a.WebRTCEp != nil {
		webrtcStopStart := time.Now()
		logger.Infow("closing webrtc endpoint...")
		a.WebRTCEp.CloseAll()
		logger.Infow("webrtc endpoint closed", "elapsed", time.Since(webrtcStopStart).String())
	}

	// 关闭通知服务 worker
	if a.NotifSvc != nil {
		a.NotifSvc.Stop()
		logger.Infow("notification service stopped")
	}

	// 关闭 EventBus
	ShutdownEventBus()
	logger.Infow("event bus shutdown complete")

	// 关闭数据存储
	if a.Store != nil {
		a.Store.Close()
	}

	logger.Infow("========================================")
	logger.Infow("server exited gracefully")
	logger.Infow("========================================")
}

// ============================================================
// 内部初始化步骤
// ============================================================

func (a *App) initEventInfra() {
	logger.Infow("----------------------------------------")
	logger.Infow("step 1: initializing event bus and websocket...")
	logger.Infow("----------------------------------------")

	InitEventBus(nil)
	a.EventBus = GetEventBus()
	logger.Infow("event bus initialized")

	a.WebSocketSub = InitWebSocketSubscriber()
	logger.Infow("websocket subscriber initialized")

	pipeline.RegisterBuiltins()
	logger.Infow("pipeline builtins registered")
}

func (a *App) initStore() error {
	var err error
	a.Store, err = store.NewStore(a.Config.Store)
	if err != nil {
		return fmt.Errorf("failed to initialize store: %w", err)
	}
	logger.Infow("store initialized", "driver", a.Config.Store.Driver)
	return nil
}

func (a *App) syncConfigWithStore() {
	if err := seed.SyncConfigWithStore(a.rootCtx, a.Config, a.Store); err != nil {
		logger.Warnw("failed to sync config with store", "error", err)
	}
}

func (a *App) initCoreComponents() error {
	logger.Infow("----------------------------------------")
	logger.Infow("step 2: initializing components...")
	logger.Infow("----------------------------------------")

	// 2a. Channel Manager
	channelCfg := &channel.ChannelConfig{
		FrameQueueSize:        a.Config.Channel.FrameQueueSize,
		TargetFPS:             float64(a.Config.Channel.TargetFPS),
		SourceFPS:             float64(a.Config.Channel.SourceFPS),
		ReadWidth:             a.Config.Channel.ReadWidth,
		ReadHeight:            a.Config.Channel.ReadHeight,
		RTSPTransport:         a.Config.Channel.RTSPTransport,
		ProbeSize:             a.Config.Channel.ProbeSize,
		AnalyzeDuration:       a.Config.Channel.AnalyzeDuration,
		MaxDelay:              a.Config.Channel.MaxDelay,
		MaxRetries:            a.Config.Channel.MaxRetries,
		AdaptiveDrop:          a.Config.Channel.AdaptiveDrop,
		QueueThreshold:        a.Config.Channel.QueueThreshold,
		ReconnectBaseDelay:    time.Duration(a.Config.Channel.ReconnectBaseDelay) * time.Millisecond,
		ReconnectMaxDelay:     time.Duration(a.Config.Channel.ReconnectMaxDelay) * time.Millisecond,
		ReconnectSlowProbe:    a.Config.Channel.ReconnectSlowProbe,
		ReconnectSlowInterval: time.Duration(a.Config.Channel.ReconnectSlowInterval) * time.Millisecond,
		ReadFrameTimeout:      time.Duration(a.Config.Channel.ReadFrameTimeout) * time.Millisecond,
		DecoderStartRetries:   a.Config.Channel.DecoderStartRetries,
		DecoderStartDelay:     time.Duration(a.Config.Channel.DecoderStartDelay) * time.Millisecond,
		ValidateTimeout:       time.Duration(a.Config.Channel.ValidateTimeout) * time.Millisecond,
		HealthCheckInterval:   time.Duration(a.Config.Channel.HealthCheckInterval) * time.Millisecond,
		HealthDegradedSec:     a.Config.Channel.HealthDegradedSec,
		HealthDisconnectedSec: a.Config.Channel.HealthDisconnectedSec,
	}
	a.ChannelMgr = channel.NewManager(channelCfg)
	logger.Infow("channel manager initialized")

	// 2b. Inference Manager
	var err error
	a.InferenceMgr, err = inference.NewManager(a.Config)
	if err != nil {
		return fmt.Errorf("failed to create inference manager: %w", err)
	}
	if err := a.InferenceMgr.Start(); err != nil {
		return fmt.Errorf("failed to start inference manager: %w", err)
	}
	logger.Infow("inference manager started")

	// 2c. Model Warmup
	if err := a.InferenceMgr.Warmup(); err != nil {
		logger.Warnw("model warmup failed (non-fatal)", "error", err)
	}

	// 2d. WebRTC Endpoint
	a.WebRTCEp, err = webrtc.NewEndpoint(&a.Config.Outputs.WebRTC)
	if err != nil {
		return fmt.Errorf("failed to create webrtc endpoint: %w", err)
	}
	logger.Infow("webrtc endpoint initialized")

	return nil
}

func (a *App) initNotificationService() {
	a.NotifSvc = notification.New(a.Store, a.EventBus, logger.L(), notification.DefaultConfig())
	a.NotifSvc.StartCleanup(a.rootCtx)
	a.NotifSvc.SystemStartup("系统启动完成", map[string]any{"version": "1.0.0"})
	logger.Infow("notification service initialized")
}

func (a *App) wireNotifiers() {
	if a.NotifSvc == nil {
		return
	}
	a.ChannelMgr.SetNotifier(a.NotifSvc)
	a.InferenceMgr.SetNotifier(a.NotifSvc)
	a.WebRTCEp.SetNotifier(a.NotifSvc)
}

func (a *App) syncModels() {
	if !a.Config.AI.AutoSync {
		logger.Infow("model auto-sync disabled (ai.auto_sync=false)")
		return
	}

	logger.Infow("auto-syncing models from directory...", "dir", a.Config.AI.GetEffectiveModelsDir())
	scanner := inference.NewModelScanner(a.InferenceMgr, a.Store, a.Config)
	if syncResult, err := scanner.ScanAndSync(a.rootCtx); err != nil {
		logger.Warnw("model auto-sync failed (non-fatal)", "error", err)
	} else if syncResult.Added > 0 {
		logger.Infow("model auto-sync completed",
			"scanned", syncResult.Scanned,
			"added", syncResult.Added,
			"skipped", syncResult.Skipped,
			"errors", syncResult.Errors,
		)
	} else {
		logger.Infow("model auto-sync: no new models found",
			"scanned", syncResult.Scanned,
			"existing", syncResult.Skipped,
		)
	}
}

func (a *App) initPackageWatcher() {
	packagesDir := seed.ResolveScenePackagesDir()
	if packagesDir == "" {
		return
	}

	var err error
	a.PackageWatcher, err = scenario.NewPackageWatcher(a.Store, packagesDir)
	if err != nil {
		logger.Warnw("failed to create scene_packages watcher (non-fatal)", "error", err)
		return
	}
	if err := a.PackageWatcher.Start(a.rootCtx); err != nil {
		logger.Warnw("failed to start scene_packages watcher (non-fatal)", "error", err)
		return
	}
	logger.Infow("scene_packages watcher started", "dir", packagesDir)
}

func (a *App) loadSubscribers() {
	LoadSubscribersFromStore(a.Store)
	logger.Infow("subscribers loaded from store")
}

func (a *App) initIntegrationManager() {
	driverRegistry := integration.NewDriverRegistry()
	driverRegistry.Register("label_studio", labelstudio.NewLabelStudioDriver)
	driverRegistry.Register("cvat", cvat.NewCvatDriver)
	driverRegistry.RegisterConfigValidator("label_studio", labelstudio.ValidateConfig)
	driverRegistry.RegisterConfigValidator("cvat", cvat.ValidateConfig)
	a.DriverRegistry = driverRegistry

	a.IntegrationMgr = integration.NewManager(
		a.Store,
		driverRegistry,
		&integration.InferenceService{
			Detect: a.InferenceMgr.Detect,
		},
		a.EventBus,
	)
	a.IntegrationMgr.LoadFromStore(a.rootCtx)
	logger.Infow("integration manager initialized")
}

// SetScenarioManager 设置场景管理器（在路由初始化完成后调用）。
func (a *App) SetScenarioManager(mgr *scenario.Manager) {
	a.ScenarioMgr = mgr
}
