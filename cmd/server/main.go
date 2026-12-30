package main

// @title Raven-Go API
// @version 1.0.0
// @description Raven-Go is an AI-powered video analytics platform with real-time inference, event processing, and Label Studio integration.
// @host localhost:8080
// @BasePath /api/v1
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" followed by a space and JWT token.
// @securityDefinitions.apikey APIKeyAuth
// @in header
// @name X-API-Key
// @description API key for service-to-service authentication.
// @securityDefinitions.basic BasicAuth
// @description Basic authentication for ML Backend endpoints.

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/DavidSche/raven-go/internal/api"
	"github.com/DavidSche/raven-go/internal/app"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/DavidSche/raven-onnxruntime/ort/ortlog"
)

var (
	configPath  = flag.String("config", "./configs/config.yaml", "配置文件路径")
	showVersion = flag.Bool("version", false, "打印版本信息并退出")

	// 发版构建时由 -ldflags "-X main.version=... -X main.commit=... -X main.buildDate=..." 注入
	// （见 scripts/build.sh / scripts/build.ps1）
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "FATAL: main goroutine panic: %v\n%s\n", r, debug.Stack())
			logger.Close()
			os.Exit(2)
		}
	}()

	flag.Parse()

	if *showVersion {
		fmt.Printf("raven-go %s (commit %s, built %s)\n", version, commit, buildDate)
		os.Exit(0)
	}

	// ============================================================
	// 第1步：加载配置
	// ============================================================
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to load config: %v, using defaults\n", err)
		cfg = config.DefaultConfig()
	}
	setupLogger(cfg)
	defer logger.Close()

	ortlog.SetLogger(logger.L())

	logger.Infow("========================================")
	logger.Infow("starting raven-go...", "version", version, "commit", commit)
	logger.Infow("========================================")
	logger.Infow("config loaded",
		"logLevel", cfg.Logging.Level,
		"logFormat", cfg.Logging.Format,
		"logOutput", cfg.Logging.Output,
	)

	// ============================================================
	// 第2步：Bootstrap 所有组件（依赖自动排序）
	// ============================================================
	application, err := app.Bootstrap(cfg)
	if err != nil {
		logger.Errorw("failed to bootstrap application", "error", err)
		logger.Close()
		os.Exit(1)
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	// ============================================================
	// 第3步：初始化 Scenario Manager + 路由
	// ============================================================
	scenarioNotifier := application.NotifSvc
	scenarioMgr := scenario.NewManager(
		application.Store,
		application.ChannelMgr,
		application.Config,
	)
	// M5: 注入 InferenceService 接口（由 *inference.Manager 自动满足）
	// 深度引擎适配由 NewInferenceDepthProvider 单独注入，避免 scenario 包直接依赖 inference 具体类型。
	scenarioMgr.SetInferenceService(application.InferenceMgr)
	scenarioMgr.SetDepthProvider(scenario.NewInferenceDepthProvider(application.InferenceMgr))
	scenarioMgr.SetWebRTCEndpoint(application.WebRTCEp)
	scenarioMgr.SetEventBus(application.EventBus)
	scenarioMgr.SetNotifier(scenarioNotifier)
	application.SetScenarioManager(scenarioMgr)

	// 后台 goroutine（通道恢复、simulation TTL 清理等）绑定 App rootCtx：
	// App.Shutdown 触发 rootCancel 时一并停止并释放资源，而非等到 main 返回的 defer rootCancel。
	router := api.SetupRouter(
		application.RootContext(),
		cfg,
		application.ChannelMgr,
		application.InferenceMgr,
		application.WebRTCEp,
		application.Store,
		application.IntegrationMgr,
		scenarioMgr, // 传入外部创建的 Manager，SetupRouter 内部不再重复创建
		application.EventBus,
		application.WebSocketSub,
	)
	// ============================================================
	// 第4步：HTTP 服务器
	// ============================================================
	srv := &http.Server{
		Addr:         fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("http server goroutine panic", "error", r, "stack", string(debug.Stack()))
				serverErr <- fmt.Errorf("http server panic: %v", r)
			}
		}()
		logger.Infow("http server starting", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Errorw("http server failed", "error", err)
			serverErr <- err
		}
	}()

	logger.Infow("========================================")
	logger.Infow("raven-go started successfully")
	logger.Infow("========================================")

	// ============================================================
	// 第6步：信号等待
	// ============================================================
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	var sig os.Signal
	select {
	case sig = <-quit:
		logger.Infow("shutdown signal received", "signal", sig.String())
	case err := <-serverErr:
		logger.Errorw("http server exited unexpectedly, initiating shutdown", "error", err)
	}

	// ============================================================
	// 第7步：优雅关闭
	// ============================================================
	ctx, cancel := context.WithTimeout(rootCtx, 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Errorw("http server shutdown failed", "error", err)
	} else {
		logger.Infow("http server shutdown complete")
	}

	application.Shutdown(ctx)
}

// loadConfig 从指定路径加载配置。
func loadConfig(path string) (*config.Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, err
	}
	return config.Load(path)
}

// setupLogger 配置日志器。
func setupLogger(cfg *config.Config) {
	logCfg := &logger.Config{
		Level:            cfg.Logging.Level,
		Format:           cfg.Logging.Format,
		OutputPath:       cfg.Logging.Output,
		RotateDaily:      cfg.Logging.RotateDaily,
		RetentionDays:    cfg.Logging.RetentionDays,
		SamplingEnabled:  cfg.Logging.SamplingEnabled,
		SampleInitial:    cfg.Logging.SampleInitial,
		SampleThereafter: cfg.Logging.SampleThereafter,
	}
	if logCfg.SampleInitial == 0 {
		logCfg.SampleInitial = 10
	}
	if logCfg.SampleThereafter == 0 {
		logCfg.SampleThereafter = 100
	}
	if err := logger.Init(logCfg); err != nil {
		fmt.Fprintf(os.Stderr, "failed to init logger: %v\n", err)
		os.Exit(1)
	}
}
