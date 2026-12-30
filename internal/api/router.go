// router.go
package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/DavidSche/raven-go/docs"
)

// SetupRouter 配置路由
// @title Raven-Go API
// @version 1.0.0
// @description Raven-Go is an AI-powered video analytics platform with real-time inference, event processing, and Label Studio/cvat integration.
// @Summary  Raven-Go is an AI-powered video analytics platform with real-time inference, event processing, and Label Studio/cvat integration.
// @host localhost:8080
// @BasePath /api/v1
//
// scenarioMgr 由 main.go 创建并完成依赖注入（SetInferenceManager / SetWebRTCEndpoint / SetEventBus / SetNotifier），
// 在此传入确保 Handler / ScenarioHandler / ChannelService 全部共享同一个实例。
// ctx 用于后台 goroutine 的生命周期控制（调用方应传入可取消的上下文）。
func SetupRouter(ctx context.Context, cfg *config.Config, channelMgr *channel.Manager, inferenceMgr *inference.Manager, webrtcEp *webrtc.Endpoint, dataStore store.Store, integrationMgr *integration.Manager, scenarioMgr *scenario.Manager, eventBus events.EventBus, wsSubscriber *events.WebSocketSubscriber) *gin.Engine {
	gin.SetMode(cfg.Server.Mode)

	router := gin.New()
	router.Use(sanitizedRequestLogger())
	router.Use(gin.Recovery())
	router.Use(MaxBodyMiddleware())
	router.Use(TraceIDMiddleware())
	router.Use(CORS(cfg.Server.AllowedOrigins, strings.EqualFold(cfg.Server.Mode, gin.DebugMode)))

	handler := NewHandler(cfg, channelMgr, inferenceMgr, webrtcEp, dataStore, eventBus, wsSubscriber)
	modelHandler := NewModelHandler(dataStore, inferenceMgr, cfg)
	componentHandler := NewComponentHandler(cfg)
	scenarioHandler := NewScenarioHandlerWithManager(scenarioMgr, cfg)
	handler.SetScenarioManager(scenarioMgr)

	// 注入 ChannelService（通道业务层），
	// 使 Handler 可以委托通道生命周期操作给 Service。
	// RuntimeManager 由 scenario.Manager 实现。
	channelService := channel.NewService(
		channelMgr,
		scenarioMgr,
		dataStore,
		eventBus,
		cfg,
	)
	handler.SetChannelService(channelService)

	// 后台恢复所有 desired_status=running 的通道
	go channelService.RestoreChannels(ctx)

	scenePackageHandler := NewScenePackageHandler(dataStore, scenarioHandler.Manager(), integrationMgr, "./data")

	// P2: 场景包市场 Handler（浏览/下载/同步已导入的场景包）
	marketplaceHandler := NewMarketplaceHandler(dataStore, "./data")

	authHandler, err := NewAuthHandler(dataStore, cfg.Server.JWTSecret, cfg.Server.SecureCookie)
	if err != nil {
		// JWT 密钥不可用属于启动期致命错误：没有可用的签名密钥时不能降级为弱密钥启动。
		panic(fmt.Sprintf("initialize auth handler: %v", err))
	}
	configHandler := NewConfigHandler(dataStore)
	notificationHandler := NewNotificationHandler(dataStore)

	simulationSvc := simulation.NewService(cfg, inferenceMgr)
	simHandler := NewSimulationHandler(simulationSvc, dataStore)
	// P1-4: 将仿真服务注入场景包 Handler（用于 dry-run 测试框架）
	// simulationSvc 在 scenePackageHandler 之后创建，故通过 setter 注入。
	scenePackageHandler.SetSimulationService(simulationSvc)
	// P1-6: 模型精度验证 Handler（复用仿真推理路径）
	modelVerifyHandler := NewModelVerifyHandler(simulationSvc)

	integrationHandler := NewIntegrationHandler(integrationMgr)
	cvatHandler := NewCvatHandler(integrationMgr)
	lsHandler := NewLabelStudioHandler(integrationMgr)

	router.GET("/", handler.Index)
	router.GET("/health", handler.Health)
	registerMetricsRoute(router, cfg, authHandler, CompositeAuthMiddleware(cfg, authHandler))

	router.Static("/static", "./web/static")
	router.Static("/docs", "./docs")
	router.GET("/app", handler.ServeIndex)
	registerRoutes(router, cfg, routeDeps{
		handler:             handler,
		authHandler:         authHandler,
		configHandler:       configHandler,
		notificationHandler: notificationHandler,
		componentHandler:    componentHandler,
		scenarioHandler:     scenarioHandler,
		modelHandler:        modelHandler,
		modelVerifyHandler:  modelVerifyHandler,
		scenePackageHandler: scenePackageHandler,
		marketplaceHandler:  marketplaceHandler,
		simHandler:          simHandler,
		integrationMgr:      integrationMgr,
		integrationHandler:  integrationHandler,
		cvatHandler:         cvatHandler,
		lsHandler:           lsHandler,
	})

	// simulation temp files 清理（与通道恢复无关）
	go simulationSvc.StartCleanup(ctx)

	return router
}

// routeDeps 汇总路由注册所需的 Handler 集合。
// Q5-T01：将路由注册从 SetupRouter 抽出为纯绑定函数（无 goroutine / 基础设施副作用），
// 使 route_contract_matrix_test.go 能在测试环境绑定真实路由表做契约矩阵机器校验。
type routeDeps struct {
	handler             *Handler
	authHandler         *AuthHandler
	configHandler       *ConfigHandler
	notificationHandler *NotificationHandler
	componentHandler    *ComponentHandler
	scenarioHandler     *ScenarioHandler
	modelHandler        *ModelHandler
	modelVerifyHandler  *ModelVerifyHandler
	scenePackageHandler *ScenePackageHandler
	marketplaceHandler  *MarketplaceHandler
	simHandler          *SimulationHandler
	integrationMgr      *integration.Manager
	integrationHandler  *IntegrationHandler
	cvatHandler         *CvatHandler
	lsHandler           *LabelStudioHandler
}

// registerRoutes 注册全部业务路由：公开端点、认证、角色组、业务组、集成与仿真。
// 仅做路由绑定，不启动 goroutine、不初始化基础设施。
func registerRoutes(router *gin.Engine, cfg *config.Config, deps routeDeps) {
	handler := deps.handler
	authHandler := deps.authHandler
	configHandler := deps.configHandler
	notificationHandler := deps.notificationHandler
	componentHandler := deps.componentHandler
	scenarioHandler := deps.scenarioHandler
	modelHandler := deps.modelHandler
	modelVerifyHandler := deps.modelVerifyHandler
	scenePackageHandler := deps.scenePackageHandler
	marketplaceHandler := deps.marketplaceHandler
	simHandler := deps.simHandler
	integrationMgr := deps.integrationMgr
	integrationHandler := deps.integrationHandler
	cvatHandler := deps.cvatHandler
	lsHandler := deps.lsHandler
	// 角色门槛（S2 扩展）：
	//   admin    — 用户/配置/模型/集成/场景包导入-删除-回滚等全局或不可逆变更
	//   operator — 可回滚的日常写操作（通道、管线、规则、动作、场景启停、订阅者、标注任务）
	//   viewer   — 只读；视频预览、事件流、通知确认、仿真推理保持登录即可
	requireOperator := authHandler.RequireOperator()
	requireAdmin := authHandler.RequireRole(RoleAdmin)

	swaggerGroup := router.Group("/api/docs")
	{
		swaggerGroup.GET("/*any", swaggerWrap)
	}

	// /webrtc/offer/:channelId 需要 JWT/API-Key 认证（支持 ?token= 查询参数供前端 JS 调用）
	webrtcAuth := router.Group("/webrtc")
	webrtcAuth.Use(CompositeAuthMiddleware(cfg, authHandler))
	{
		webrtcAuth.POST("/offer/:channelId", handler.HandleWebRTCOffer)
	}

	auth := router.Group("/api/v1/auth")
	{
		auth.POST("/login", authHandler.Login)
		auth.POST("/logout", authHandler.Logout)
	}

	api := router.Group("/api/v1")
	api.Use(CompositeAuthMiddleware(cfg, authHandler))
	{
		api.GET("/auth/me", authHandler.GetCurrentUser)
		api.POST("/auth/change-password", authHandler.ChangePassword)

		users := api.Group("/users")
		users.Use(requireAdmin)
		{
			users.GET("", authHandler.ListUsers)
			users.POST("", authHandler.CreateUser)
			users.PUT("/:id", authHandler.UpdateUser)
			users.DELETE("/:id", authHandler.DeleteUser)
		}

		configs := api.Group("/configs")
		configs.Use(requireAdmin)
		{
			configs.GET("/categories", configHandler.ListCategories)
			configs.GET("", configHandler.ListConfigs)
			configs.POST("", configHandler.SaveConfigs)
			configs.DELETE("/:category/:key", configHandler.DeleteConfig)
		}

		channels := api.Group("/channels")
		{
			channels.POST("", requireOperator, handler.CreateChannel)
			channels.GET("", handler.ListChannels)
			channels.GET("/:id", handler.GetChannel)
			channels.PUT("/:id", requireOperator, handler.UpdateChannel)
			channels.DELETE("/:id", requireAdmin, handler.DeleteChannel)
			channels.POST("/:id/start", requireOperator, handler.StartChannel)
			channels.POST("/:id/stop", requireOperator, handler.StopChannel)
			channels.POST("/:id/reconnect", requireOperator, handler.ReconnectChannel)
			channels.GET("/:id/pipeline", handler.GetPipelineStatus)
			channels.PUT("/:id/pipeline", requireOperator, handler.UpdatePipeline)
			channels.GET("/:id/pipeline/runtime", handler.GetPipelineRuntime)
			channels.POST("/:id/pipeline/pause", requireOperator, handler.PausePipeline)
			channels.POST("/:id/pipeline/resume", requireOperator, handler.ResumePipeline)
			channels.POST("/:id/pipeline/reload", requireOperator, handler.ReloadPipeline)
			channels.GET("/:id/roi", handler.ListChannelROI)
			channels.PUT("/:id/roi", requireOperator, handler.SetChannelROI)
			channels.DELETE("/:id/roi", requireOperator, handler.ClearChannelROI)
			channels.GET("/:id/lines", handler.ListChannelLines)
			channels.PUT("/:id/lines", requireOperator, handler.SetChannelLines)
			channels.GET("/:id/flow", handler.GetChannelFlow)
			channels.PUT("/:id/flow", requireOperator, handler.SetChannelFlow)
			channels.GET("/:id/snapshot", handler.GetChannelSnapshot)
			channels.POST("/:id/check", requireOperator, handler.CheckChannelStatus)
			channels.POST("/:id/capture-snapshot", requireOperator, handler.CaptureSnapshot)
		}

		api.GET("/profiles", handler.ListProfiles)
		api.POST("/profiles", requireOperator, handler.SaveProfile)
		api.GET("/profiles/:name", handler.GetProfile)
		api.DELETE("/profiles/:name", requireAdmin, handler.DeleteProfile)
		api.GET("/rules/types", componentHandler.GetRuleTypes)
		api.GET("/action-types", componentHandler.GetActionTypes)
		api.GET("/subscriber-types", handler.GetSubscriberTypes)
		api.GET("/pipeline/stages", componentHandler.ListPipelineStages)
		api.GET("/pipeline/components", componentHandler.ListComponents)
		api.GET("/pipeline/stages/:name/schema", componentHandler.GetStageSchema)
		api.GET("/rule-types", componentHandler.ListRuleTypes)

		// P4: New unified Catalog & Schema endpoints
		api.GET("/catalog", componentHandler.GetCatalog)
		api.GET("/schema", componentHandler.GetSchema)

		subscribers := api.Group("/subscribers")
		{
			subscribers.GET("", handler.ListSubscribers)
			subscribers.GET("/:id", handler.GetSubscriber)
			subscribers.POST("", requireOperator, handler.CreateSubscriber)
			subscribers.PUT("/:id", requireOperator, handler.UpdateSubscriber)
			subscribers.DELETE("/:id", requireAdmin, handler.DeleteSubscriber)
		}

		rules := api.Group("/rules")
		{
			rules.POST("", requireOperator, handler.CreateRule)
			rules.GET("", handler.ListRules)
			rules.GET("/:rid", handler.GetRule)
			rules.PUT("/:rid", requireOperator, handler.UpdateRule)
			rules.DELETE("/:rid", requireAdmin, handler.DeleteRule)
			rules.POST("/:rid/scenarios/:sid", requireOperator, handler.AssociateRuleScenario)
			rules.DELETE("/:rid/scenarios/:sid", requireOperator, handler.DissociateRuleScenario)
			rules.GET("/:rid/scenarios", handler.ListRuleScenarios)
		}

		scenePackages := api.Group("/scene-packages")
		{
			scenePackages.GET("", scenePackageHandler.List)
			scenePackages.GET("/versions/:pkgId", scenePackageHandler.ListVersions)
			scenePackages.POST("/import", requireAdmin, scenePackageHandler.Import)
			// P2: 无代码场景编辑器从 Manifest JSON 直接创建场景包
			scenePackages.POST("/create", requireOperator, scenePackageHandler.Create)
			scenePackages.GET("/:id", scenePackageHandler.Get)
			scenePackages.POST("/:id/instantiate", requireOperator, scenePackageHandler.Instantiate)
			scenePackages.PUT("/:id/status", requireOperator, scenePackageHandler.UpdateStatus)
			scenePackages.DELETE("/:id", requireAdmin, scenePackageHandler.Delete)
			// P1-1: 版本管理与回滚
			scenePackages.POST("/:id/rollback", requireAdmin, scenePackageHandler.Rollback)
			// P1-2: 签名验真
			scenePackages.POST("/:id/verify", requireOperator, scenePackageHandler.VerifySignature)
			// P1-3: Integration Driver 打通
			scenePackages.POST("/:id/bind-integrations", requireAdmin, scenePackageHandler.BindIntegrations)
			// P1-4: 测试框架（validate / dry-run）
			scenePackages.GET("/:id/validate", scenePackageHandler.ValidateManifest)
			scenePackages.POST("/:id/dry-run", requireOperator, scenePackageHandler.DryRun)
		}

		// P2: 场景包市场（浏览/下载/同步）
		marketplace := api.Group("/marketplace")
		{
			marketplace.GET("/packages", marketplaceHandler.Browse)
			marketplace.GET("/packages/:pkgId", marketplaceHandler.GetPackage)
			marketplace.GET("/packages/:pkgId/download", marketplaceHandler.Download)
			marketplace.POST("/sync", requireAdmin, marketplaceHandler.Sync)
		}

		scenarios := api.Group("/scenarios")
		{
			scenarios.POST("", requireOperator, scenarioHandler.CreateScenario)
			scenarios.GET("", scenarioHandler.ListScenarios)
			scenarios.GET("/:id", scenarioHandler.GetScenario)
			scenarios.PUT("/:id", requireOperator, scenarioHandler.UpdateScenario)
			scenarios.DELETE("/:id", requireAdmin, scenarioHandler.DeleteScenario)
			scenarios.POST("/:id/deploy", requireOperator, scenarioHandler.DeployScenario)
			scenarios.POST("/:id/stop", requireOperator, scenarioHandler.StopScenario)
			scenarios.GET("/:id/status", scenarioHandler.GetScenarioStatus)
			scenarios.POST("/:id/export", requireOperator, scenePackageHandler.Export)
			scenarios.GET("/profiles", scenarioHandler.ListProfiles)
			scenarios.GET("/models", scenarioHandler.ListModels)

			quickROI := scenarios.Group("/quick-roi")
			{
				quickROI.POST("/:channelId", requireOperator, scenarioHandler.QuickAddROI)
				quickROI.DELETE("/:channelId/:roiId", requireOperator, scenarioHandler.QuickRemoveROI)
				quickROI.GET("/:channelId/ensure", scenarioHandler.EnsureBuiltinScenario)
			}

			spatialAssets := scenarios.Group("/:id/spatial-assets")
			{
				spatialAssets.POST("", requireOperator, scenarioHandler.CreateSpatialAsset)
				spatialAssets.GET("", scenarioHandler.ListSpatialAssets)
				spatialAssets.PUT("/:aid", requireOperator, scenarioHandler.UpdateSpatialAsset)
				spatialAssets.DELETE("/:aid", requireAdmin, scenarioHandler.DeleteSpatialAsset)
			}

			scenarioRules := scenarios.Group("/:id/rules")
			{
				scenarioRules.POST("", requireOperator, scenarioHandler.CreateRule)
				scenarioRules.GET("", scenarioHandler.ListRules)
				scenarioRules.PUT("/:rid", requireOperator, scenarioHandler.UpdateRule)
				scenarioRules.DELETE("/:rid", requireAdmin, scenarioHandler.DeleteRule)
			}

			scenarioActions := scenarios.Group("/:id/actions")
			{
				scenarioActions.POST("", requireOperator, scenarioHandler.CreateAction)
				scenarioActions.GET("", scenarioHandler.ListActions)
				scenarioActions.PUT("/:aid", requireOperator, scenarioHandler.UpdateAction)
				scenarioActions.DELETE("/:aid", requireAdmin, scenarioHandler.DeleteAction)
			}
		}

		webrtcGroup := api.Group("/webrtc")
		{
			webrtcGroup.POST("/offer", handler.HandleOffer)
			webrtcGroup.POST("/ice", handler.HandleICECandidate)
			webrtcGroup.DELETE("/close/:peer_id", handler.CloseWebRTC)
		}

		// WebSocket event streaming endpoints
		wsGroup := api.Group("/ws")
		{
			wsGroup.GET("/events", handler.HandleWebSocketEvents)
			wsGroup.GET("/stats", handler.GetWebSocketStats)
		}

		roi := api.Group("/roi")
		{
			roi.POST("", requireOperator, handler.CreateROI)
			roi.GET("/:id", handler.GetROI)
			roi.DELETE("/:id", requireOperator, handler.DeleteROI)
		}

		api.GET("/stats", handler.GetStats)
		api.GET("/ai-config", modelHandler.GetAIConfig)
		api.POST("/ai-config", requireAdmin, modelHandler.SaveAIConfig)
		api.GET("/models", modelHandler.ListModels)
		api.GET("/model-types", modelHandler.ListModelTypes)
		api.POST("/models", requireAdmin, modelHandler.SaveModel)
		// P2: 训练入口 — raven-trainer 训练完成后注册 ONNX 模型到推理平台
		api.POST("/models/register", requireAdmin, modelHandler.RegisterModel)
		api.POST("/models/sync", requireAdmin, modelHandler.SyncModels)
		api.PATCH("/models/:key", requireAdmin, modelHandler.UpdateModel)
		api.POST("/models/:key/toggle", requireAdmin, modelHandler.ToggleModel)
		api.DELETE("/models/:key", requireAdmin, modelHandler.DeleteModel)
		// P1-6: 模型精度验证
		api.POST("/models/:key/verify", requireOperator, modelVerifyHandler.Verify)
		api.GET("/events", handler.ListEvents)
		api.GET("/events/anomaly-trend", handler.AnomalyTrend)
		api.GET("/logs", handler.GetLogs)

		notifications := api.Group("/notifications")
		{
			notifications.GET("", notificationHandler.ListNotifications)
			notifications.GET("/unread-count", notificationHandler.GetUnreadCount)
			notifications.GET("/:id", notificationHandler.GetNotification)
			notifications.PUT("/:id/acknowledge", notificationHandler.AcknowledgeNotification)
			notifications.PUT("/acknowledge-all", notificationHandler.AcknowledgeAllNotifications)
			notifications.DELETE("/:id", notificationHandler.DeleteNotification)
		}

		independentActions := api.Group("/actions")
		{
			independentActions.POST("", requireOperator, handler.CreateAction)
			independentActions.GET("", handler.ListActions)
			independentActions.GET("/:aid", handler.GetAction)
			independentActions.PUT("/:aid", requireOperator, handler.UpdateAction)
			independentActions.DELETE("/:aid", requireAdmin, handler.DeleteAction)
			independentActions.POST("/:aid/scenarios/:sid", requireOperator, handler.AssociateActionScenario)
			independentActions.DELETE("/:aid/scenarios/:sid", requireOperator, handler.DissociateActionScenario)
			independentActions.GET("/:aid/scenarios", handler.ListActionScenarios)
		}
		//集成接口地址
		// label studio ML Backend 端点（由 Label Studio 主动调用）
		lsGroup := api.Group("/ls")
		lsGroup.Use(MLBackendAuthMiddleware(integrationMgr))
		{
			lsGroup.GET("/health", lsHandler.Health)
			lsGroup.POST("/setup", lsHandler.Setup)
			lsGroup.POST("/predict", lsHandler.Predict)
			lsGroup.POST("/webhook", lsHandler.Webhook)
			lsGroup.GET("/metrics", lsHandler.Metrics)
			lsGroup.GET("/:integrationId/health", lsHandler.Health)
			lsGroup.POST("/:integrationId/setup", lsHandler.Setup)
			lsGroup.POST("/:integrationId/predict", lsHandler.Predict)
			lsGroup.POST("/:integrationId/webhook", lsHandler.Webhook)
			lsGroup.GET("/:integrationId/metrics", lsHandler.Metrics)
		}
		integrations := api.Group("/integrations")
		{
			integrations.GET("", integrationHandler.List)
			integrations.GET("/types", integrationHandler.Types)
			integrations.GET("/metrics", integrationHandler.Metrics)
			integrations.POST("", requireAdmin, integrationHandler.Create)
			integrations.GET("/:id", integrationHandler.Get)
			integrations.PUT("/:id", requireAdmin, integrationHandler.Update)
			integrations.DELETE("/:id", requireAdmin, integrationHandler.Delete)
			integrations.POST("/:id/start", requireAdmin, integrationHandler.Start)
			integrations.POST("/:id/stop", requireAdmin, integrationHandler.Stop)
			integrations.POST("/:id/restart", requireAdmin, integrationHandler.Restart)
			integrations.GET("/:id/status", integrationHandler.Status)
			integrations.GET("/:id/health", integrationHandler.HealthCheck)
			integrations.POST("/:id/setup", integrationHandler.MLSetup)
			integrations.POST("/:id/predict", integrationHandler.MLPredict)
			integrations.POST("/:id/webhook", integrationHandler.MLWebhook)
			integrations.GET("/:id/ml-metrics", integrationHandler.MLMetrics)

			// CVAT 专用端点
			cvatGroup := integrations.Group("/:id/cvat")
			{
				cvatGroup.POST("/annotate/job", requireOperator, cvatHandler.AnnotateJob)
				cvatGroup.POST("/annotate/task", requireOperator, cvatHandler.AnnotateTask)
				cvatGroup.GET("/annotate", cvatHandler.ListAnnotateStatus)
				cvatGroup.GET("/annotate/:handleId", cvatHandler.GetAnnotateStatus)
				cvatGroup.POST("/annotate/:handleId/cancel", requireOperator, cvatHandler.CancelAnnotate)
				cvatGroup.POST("/webhook", cvatHandler.Webhook)
				// 同步端点
				cvatGroup.GET("/projects", cvatHandler.ListProjects)
				cvatGroup.GET("/tasks", cvatHandler.ListTasks)
				cvatGroup.GET("/jobs", cvatHandler.ListJobs)
				// 导出端点
				cvatGroup.POST("/export", requireOperator, cvatHandler.StartExport)
				cvatGroup.GET("/export", cvatHandler.ListExport)
				cvatGroup.GET("/export/formats", cvatHandler.ListExportFormats)
				cvatGroup.GET("/export/:handleId", cvatHandler.GetExport)
				cvatGroup.POST("/export/:handleId/cancel", requireOperator, cvatHandler.CancelExport)
				cvatGroup.GET("/export/:handleId/download", cvatHandler.DownloadExport)
			}

			// Label Studio 管理端点（项目浏览/自动标注/导出/ML Backend）
			lsMgrGroup := integrations.Group("/:id/ls")
			{
				lsMgrGroup.GET("/projects", lsHandler.ListProjects)
				lsMgrGroup.GET("/projects/:projectId/tasks", lsHandler.ListTasks)

				lsMgrGroup.POST("/annotate", requireOperator, lsHandler.StartAnnotate)
				lsMgrGroup.GET("/annotate", lsHandler.ListAnnotate)
				lsMgrGroup.GET("/annotate/:handleId", lsHandler.GetAnnotate)
				lsMgrGroup.POST("/annotate/:handleId/cancel", requireOperator, lsHandler.CancelAnnotate)

				lsMgrGroup.POST("/export", requireOperator, lsHandler.StartExport)
				lsMgrGroup.GET("/export", lsHandler.ListExport)
				lsMgrGroup.GET("/export/:handleId", lsHandler.GetExport)
				lsMgrGroup.POST("/export/:handleId/cancel", requireOperator, lsHandler.CancelExport)
				lsMgrGroup.GET("/export/:handleId/download", lsHandler.DownloadExport)

				lsMgrGroup.POST("/ml-backend", requireAdmin, lsHandler.RegisterMLBackend)
			}
		}

		// 仿真测试端点（Stateless：无需 session，每次请求独立推理）
		simGroup := api.Group("/simulation")
		{
			simGroup.GET("/models", simHandler.ListModels)
			simGroup.POST("/predict", simHandler.Predict)
			simGroup.POST("/predict/video", simHandler.PredictVideo)
			simGroup.POST("/video-cleanup", simHandler.CleanupVideoTemp)
			simGroup.POST("/pipeline/predict", simHandler.PipelinePredict)
			simGroup.POST("/pipeline/run", simHandler.PipelineRun)
			simGroup.POST("/pipeline/predict/video", simHandler.PipelinePredictVideo)
			simGroup.POST("/pipeline/run/video", simHandler.PipelineRunVideo)
		}
	}

	// ── 公开图片服务端点（无需认证，仅提供 JPEG 图片文件） ─────────
	// 这些端点通过 <img> 标签在前端直接引用，浏览器无法设置 Authorization 头。
	// 图片本身是视频帧的 JPEG 编码，不包含敏感信息。
	imageAPI := router.Group("/api/v1")
	{
		imageAPI.GET("/channels/:id/snapshot-image", handler.GetChannelSnapshotImage)
		imageAPI.GET("/events/snapshots/*filepath", handler.GetEventSnapshot)
	}
}

func TraceIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		traceID := c.GetHeader("X-Trace-ID")
		if traceID == "" {
			traceID = generateTraceID()
		}
		c.Set("traceID", traceID)
		c.Writer.Header().Set("X-Trace-ID", traceID)
		c.Next()
	}
}

func generateTraceID() string {
	if id, ok := randomHex(8); ok {
		return id
	}
	// 熵源不可用时降级为时间戳+计数器（保留可追踪性，不返回空 traceID）。
	return fmt.Sprintf("%x%04x", time.Now().UnixNano(), idFallbackCounter.Add(1)&0xffff)
}

// corsAllowedMethods 是 CORS 允许的方法列表，必须覆盖路由表实际使用的方法
// （TestCORS_AllowedMethodsCoverRouterMethods 机器校验两者一致）。
const corsAllowedMethods = "POST, OPTIONS, PATCH, GET, PUT, DELETE"

// CORS 构造跨域中间件。
//
// 安全默认（fail-closed）：
//   - allowedOrigins 非空时只放行精确匹配的 Origin；
//   - allowedOrigins 为空时只放行同源请求，不回显任意 Origin；
//   - allowReflectOrigin=true（仅 server.mode=debug）时才回显请求 Origin，便于本地多端口开发。
//
// Access-Control-Allow-Credentials 只在回显具体 Origin 时设置，绝不与 "*" 同时出现
// （"*" + credentials 会被浏览器拒绝，也意味着任意站点可读取带凭据的响应）。
func CORS(allowedOrigins []string, allowReflectOrigin bool) gin.HandlerFunc {
	originSet := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if normalized := strings.TrimRight(strings.TrimSpace(o), "/"); normalized != "" {
			originSet[normalized] = true
		}
	}
	if allowReflectOrigin {
		log.Printf("[SECURITY WARNING] server.mode=debug: CORS reflects any Origin (whitelist entries: %d). "+
			"Set server.mode=release and configure server.allowed_origins for production.", len(originSet))
	}

	return func(c *gin.Context) {
		origin := strings.TrimRight(strings.TrimSpace(c.GetHeader("Origin")), "/")

		if origin != "" {
			// 同源请求不受 CORS 约束：浏览器对同源的非简单请求也会携带 Origin 头，
			// 若把它们判为非白名单来源会导致同源部署（默认场景）全部 403。
			sameOrigin := isSameOriginRequest(c, origin)
			explicitlyAllowed := originSet[origin]
			reflectAllowed := len(originSet) == 0 && allowReflectOrigin

			if !sameOrigin && !explicitlyAllowed && !reflectAllowed {
				// 不回显 Origin、不下发凭据头，直接拒绝跨域请求（fail-closed）。
				c.AbortWithStatus(http.StatusForbidden)
				return
			}

			if !sameOrigin {
				c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
				c.Writer.Header().Add("Vary", "Origin")
				c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
			}
		}

		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, X-Trace-ID, X-API-Key")
		c.Writer.Header().Set("Access-Control-Allow-Methods", corsAllowedMethods)

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// isSameOriginRequest 判断 Origin 是否与本次请求的 Host 同源。
// 反向代理（X-Forwarded-Host）与 Vite 代理（changeOrigin）场景下同时比对两个 Host。
func isSameOriginRequest(c *gin.Context, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, c.Request.Host) {
		return true
	}
	if forwarded := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Host"), ",")[0]); forwarded != "" &&
		strings.EqualFold(u.Host, forwarded) {
		return true
	}
	return false
}

// registerMetricsRoute 注册 /metrics。
//
// 默认 fail-closed：指标包含通道/场景 ID、丢弃率、推理错误率等运行态信息，
// 仅允许 admin 身份访问（Prometheus 抓取时携带 X-API-Key）。
// server.metrics_public=true 时显式开放（仅适用于受信网络或独立内网监听）。
func registerMetricsRoute(router *gin.Engine, cfg *config.Config, authHandler *AuthHandler, auth gin.HandlerFunc) {
	metricsHandler := gin.WrapH(promhttp.Handler())
	if cfg.Server.MetricsPublic {
		log.Printf("[SECURITY WARNING] server.metrics_public=true: /metrics is exposed without authentication")
		router.GET("/metrics", metricsHandler)
		return
	}
	metrics := router.Group("/metrics")
	metrics.Use(auth, authHandler.RequireRole(RoleAdmin))
	metrics.GET("", metricsHandler)
}

// 认证来源标识（写入 userID/userName，便于审计与测试断言）。
const (
	authSourceAPIKey    = "api_key"
	authSourceAnonymous = "anonymous"
)

// passwordChangeScope 是「仅允许改密」的受限 token scope（P0-3）。
const passwordChangeScope = "password_change"

// errPasswordChangeScopeRequired 表示受限 token 访问了非改密端点；
// 此时 403 响应已写出，调用方只需 Abort。
var errPasswordChangeScopeRequired = errors.New("token scope requires password change")

// warnAnonymousOnce 保证匿名模式的安全告警只打印一次（metrics 组与 api 组各构造一次中间件）。
var warnAnonymousOnce sync.Once

// parseAndApplyClaims 是 JWT 解析与 claim 抽取的唯一实现：
// Bearer / httpOnly cookie / ?token= 三个入口共用，避免同类安全限制（scope、signing method）
// 在复制粘贴的副本之间漂移，形成认证旁路。
func parseAndApplyClaims(c *gin.Context, tokenString string, jwtSecret []byte) error {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return jwtSecret, nil
	})
	if err != nil {
		return fmt.Errorf("parse token: %w", err)
	}
	if !token.Valid {
		return errors.New("invalid token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return errors.New("invalid token claims")
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		// 缺少 sub 的 token 无法映射到任何身份，按无效处理（fail-closed）。
		return errors.New("token missing subject")
	}
	c.Set("userID", sub)
	// 角色 fail-closed：缺省按 viewer（最小权限），未知/拼错角色直接拒绝，
	// 避免 "superuser" 之类伪造值绕过 RequireRole 的精确匹配。
	role := RoleViewer
	if rawRole, ok := claims["role"].(string); ok && rawRole != "" {
		if !isKnownRole(rawRole) {
			return fmt.Errorf("token has unknown role %q", rawRole)
		}
		role = rawRole
	}
	c.Set("userRole", role)
	if name, ok := claims["name"].(string); ok && name != "" {
		c.Set("userName", name)
	}

	// P0-3: scope=password_change 的受限 token 只能访问改密端点。
	if scope, ok := claims["scope"].(string); ok && scope == passwordChangeScope {
		if c.Request.URL.Path != "/api/v1/auth/change-password" {
			RespondError(c, http.StatusForbidden, "PASSWORD_EXPIRED", "password change required")
			return errPasswordChangeScopeRequired
		}
		c.Set("passwordChangeScope", true)
	}
	return nil
}

// apiKeyMatches 以常量时间比较 API Key，避免按字节短路比较泄露前缀信息（GO-16）。
func apiKeyMatches(validKeys []string, provided string) bool {
	matched := 0
	for _, key := range validKeys {
		// ConstantTimeCompare 在长度不同时直接返回 0，仍需遍历全部 key 以免提前退出。
		matched |= subtle.ConstantTimeCompare([]byte(key), []byte(provided))
	}
	return matched == 1
}

// bearerToken 从 Authorization 头中提取 token（大小写不敏感地识别 Bearer 前缀）。
func bearerToken(header string) string {
	const prefix = "bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return header
}

func CompositeAuthMiddleware(cfg *config.Config, authHandler *AuthHandler) gin.HandlerFunc {
	// 匿名访问必须显式开启（server.allow_anonymous: true），默认禁用。
	// 匿名用户角色为 viewer，不赋予 admin 权限。
	allowAnonymous := cfg.Server.AllowAnonymous
	validKeys := cfg.Server.AuthKeys
	jwtSecret := authHandler.GetJWTSecret()
	if allowAnonymous {
		warnAnonymousOnce.Do(func() {
			log.Printf("[SECURITY WARNING] server.allow_anonymous=true: unauthenticated requests will be accepted as viewer role. " +
				"This is intended for development only. Set auth_keys and remove allow_anonymous for production.")
		})
	}

	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")

		if authHeader != "" {
			err := parseAndApplyClaims(c, bearerToken(authHeader), jwtSecret)
			if err == nil {
				c.Next()
				return
			}
			if errors.Is(err, errPasswordChangeScopeRequired) {
				c.Abort()
				return
			}
			// 用户显式提供了 Bearer token 但无效 → 直接返回 401，不降级到 cookie 或 anonymous
			RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
			c.Abort()
			return
		}

		// M24: httpOnly cookie 作为浏览器会话认证（Authorization 头不存在时）
		if cookieToken, err := c.Cookie(jwtCookieName); err == nil && cookieToken != "" {
			err := parseAndApplyClaims(c, cookieToken, jwtSecret)
			if err == nil {
				c.Next()
				return
			}
			if errors.Is(err, errPasswordChangeScopeRequired) {
				c.Abort()
				return
			}
			// Cookie token 无效 → 清除 cookie 防止重试
			authHandler.ClearJWTCookie(c)
		}

		// GO-04: API Key 只接受 X-API-Key 头。查询参数会进入访问日志/反代日志/浏览器历史，
		// 且 API Key 生命周期长（不会像 JWT 一样过期），泄露代价高。
		if apiKey := c.GetHeader("X-API-Key"); apiKey != "" && apiKeyMatches(validKeys, apiKey) {
			c.Set("userID", authSourceAPIKey)
			c.Set("userRole", RoleAdmin)
			c.Set("userName", authSourceAPIKey)
			c.Next()
			return
		}

		// Try ?token= as JWT (for WebSocket connections that cannot set headers)
		// M30: 限制 ?token= 仅用于 WebSocket 升级请求，防止 token 通过普通 HTTP 请求 URL 泄露到访问日志/浏览器历史。
		if tokenQueryParam := c.Query("token"); tokenQueryParam != "" {
			if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
				RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "token query parameter is only allowed for WebSocket connections")
				c.Abort()
				return
			}
			err := parseAndApplyClaims(c, tokenQueryParam, jwtSecret)
			if err == nil {
				c.Next()
				return
			}
			if errors.Is(err, errPasswordChangeScopeRequired) {
				c.Abort()
				return
			}
		}

		if allowAnonymous {
			c.Set("userID", authSourceAnonymous)
			c.Set("userRole", RoleViewer)
			c.Set("userName", authSourceAnonymous)
			c.Next()
			return
		}

		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "unauthorized")
		// 安全修复（2026-09-11 回归测试发现）：此处缺少 Abort，gin 会继续执行后续
		// handler——未认证请求的业务逻辑仍然运行（响应体同时包含 401 信封与业务输出）。
		c.Abort()
	}
}

func swaggerWrap(c *gin.Context) {
	ginSwagger.WrapHandler(swaggerFiles.Handler, ginSwagger.DocExpansion("none"),
		ginSwagger.DeepLinking(true),
		ginSwagger.DefaultModelsExpandDepth(-1), ginSwagger.URL("/docs/swagger.json"))(c)
}

func MLBackendAuthMiddleware(mgr *integration.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		integrationID := c.Param("integrationId")
		if integrationID == "" {
			c.Next()
			return
		}

		rt, exists := mgr.GetRuntime(integrationID)
		if !exists {
			c.Next()
			return
		}

		cfg := rt.Integration().Config
		authMode, _ := cfg["ls_ml_auth_mode"].(string)
		// 安全默认：未显式配置时强制 Basic Auth。
		// 原 "none" 默认导致 LS ML Backend 端点（含 /predict、/webhook）可被未认证调用，
		// 构成认证绕过路径。改为 "basic" 后，必须显式配置 ls_ml_auth_mode="none" 才会放行，
		// 且显式配置时会在日志中打印安全告警。
		if authMode == "" {
			authMode = "basic"
		}
		if authMode == "none" {
			log.Printf("[SECURITY WARNING] integration %s ls_ml_auth_mode=none: ML Backend endpoints exposed without authentication", integrationID)
		}

		switch authMode {
		case "none":
			c.Next()
			return
		case "basic":
			user, pass, ok := c.Request.BasicAuth()
			if !ok {
				c.Header("WWW-Authenticate", `Basic realm="raven-go ML Backend"`)
				RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
				// 安全修复（2026-09-11 回归测试发现）：缺少 Abort 时 gin 会继续执行后续
				// handler，凭证校验失败的保护端点（/predict、/webhook）仍然运行。
				c.Abort()
				return
			}
			expectedUser, _ := cfg["ls_ml_basic_user"].(string)
			expectedPass, _ := cfg["ls_ml_basic_pass"].(string)
			if expectedUser == "" || expectedPass == "" {
				// GO-05: 凭证未配置时不得回落到 "raven/raven" 之类公开默认值
				// （等价于把端点开放给任何知道文档的人）。fail-closed：不可用即 503。
				log.Printf("[SECURITY] integration %s: ls_ml_basic_user/ls_ml_basic_pass not configured; ML backend endpoints are disabled", integrationID)
				RespondError(c, http.StatusServiceUnavailable, "ML_BACKEND_NOT_CONFIGURED",
					"ML backend credentials are not configured (ls_ml_basic_user / ls_ml_basic_pass)")
				c.Abort()
				return
			}
			if subtle.ConstantTimeCompare([]byte(user), []byte(expectedUser)) != 1 ||
				subtle.ConstantTimeCompare([]byte(pass), []byte(expectedPass)) != 1 {
				c.Header("WWW-Authenticate", `Basic realm="raven-go ML Backend"`)
				RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid credentials")
				c.Abort() // 同上：必须中止链路，防止 401 后 handler 继续执行
				return
			}
			c.Next()
			return
		default:
			if strings.HasPrefix(c.GetHeader("Authorization"), "Basic ") {
				user, pass, ok := c.Request.BasicAuth()
				if !ok {
					RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid basic auth")
					c.Abort() // 同上：必须中止链路
					return
				}
				expectedUser, _ := cfg["ls_ml_basic_user"].(string)
				expectedPass, _ := cfg["ls_ml_basic_pass"].(string)
				if subtle.ConstantTimeCompare([]byte(user), []byte(expectedUser)) != 1 ||
					subtle.ConstantTimeCompare([]byte(pass), []byte(expectedPass)) != 1 {
					RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid credentials")
					c.Abort() // 同上：必须中止链路
					return
				}
			}
			c.Next()
		}
	}
}

const maxBodyBytes = 10 << 20

func MaxBodyMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 仿真 predict 接收图片/视频上传，由 handler 内部设置大小上限
		if strings.HasPrefix(c.Request.URL.Path, "/api/v1/simulation/predict") ||
			strings.HasPrefix(c.Request.URL.Path, "/api/v1/simulation/pipeline/predict") ||
			strings.HasPrefix(c.Request.URL.Path, "/api/v1/simulation/pipeline/run") {
			c.Next()
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
		}
		c.Next()
	}
}

// RespondErrorWithData 返回带 data 的错误响应（用于 PASSWORD_EXPIRED 等场景）。
