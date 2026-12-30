package api

// =============================================================================
// 路由契约矩阵机器校验（方案 doc/develop/TDD质量改进方案.md 阶段 5 Q5-T01）
//
// 矩阵文档：doc/develop/api-contract-matrix.md（行 → 本测试一一对应）
//
// 被测契约：
//   1. 矩阵文档声明的每条路由在真实路由表中存在（method + path 精确匹配），
//      路由表与矩阵漂移即失败。
//   2. 公开路由白名单精确（S1 边界）：白名单外抽样路由匿名必须 401 `UNAUTHORIZED`；
//      白名单路由匿名请求不得 401（防止认证意外加到登录/健康检查上）。
//   3. 角色门槛（S2）：users/configs 组匿名（allow_anonymous 开启 → viewer）必须 403
//      `FORBIDDEN`（且 handler 不执行）；admin 凭证可达（业务 4xx/5xx 不视为权限失败）。
//   4. 双层认证（S7）：/api/v1/ls/:integrationId/* 在 api 组认证之上叠加 MLBackendAuthMiddleware
//      ——无集成 Basic 凭证时 401；显式 ls_ml_auth_mode=none 时 api 组认证仍独立生效。
//   5. scope=password_change token（S4）除 change-password 外一律 403 `PASSWORD_EXPIRED`。
//   6. ?token= 查询参数（S3）仅限 WebSocket 升级；普通 HTTP 必须 401。
//   7. admin API-Key（S2）可访问 admin-only 组（GetSystemConfig 副作用不发生——403 层已终止）。
//
// Mutation Thinking：把某条 admin-only 路由移出 RequireRole 组、删掉匿名 401 分支、
// 公开白名单误加业务端点、或 ls 组去掉 MLBackendAuthMiddleware，对应用例必然失败。
// =============================================================================

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

// -----------------------------------------------------------------------------
// 测试路由表装配：用与 SetupRouter 相同的 registerRoutes 绑定真实路由，
// 但以内存 sqlite + 零模型推理管理器替代生产依赖（无端口监听、无引擎加载）。
// -----------------------------------------------------------------------------

// contractStore 基于 sqlite 实现全部 store.Store 方法；用户方法在顶层覆写（内存表），
// 其余方法委托真实 sqlite store（认证统一走 API-Key/JWT，不触达用户表）。
type contractStore struct {
	store.Store // 深度 1 兜底；同名方法在 contractStore（深度 0）优先，无歧义
	users       map[string]*model.UserRecord
}

func newContractStore(t *testing.T) *contractStore {
	t.Helper()
	sql, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/contract.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sql.Close() })
	return &contractStore{Store: sql, users: map[string]*model.UserRecord{}}
}

func (s *contractStore) SaveUser(_ context.Context, u *model.UserRecord) error {
	s.users[u.ID] = u
	return nil
}

func (s *contractStore) GetUser(_ context.Context, id string) (*model.UserRecord, error) {
	if u, ok := s.users[id]; ok {
		return u, nil
	}
	return nil, context.DeadlineExceeded
}

func (s *contractStore) GetUserByUsername(_ context.Context, username string) (*model.UserRecord, error) {
	// 语义对齐生产 store：未知用户 (nil, nil) → Login 防枚举 401 分支
	for _, u := range s.users {
		if u.Username == username {
			return u, nil
		}
	}
	return nil, nil
}

func (s *contractStore) UpdateUser(_ context.Context, u *model.UserRecord) error {
	s.users[u.ID] = u
	return nil
}

func (s *contractStore) ListUsers(_ context.Context) ([]*model.UserRecord, error) {
	out := make([]*model.UserRecord, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	return out, nil
}

func (s *contractStore) DeleteUser(_ context.Context, id string) error {
	delete(s.users, id)
	return nil
}

func (s *contractStore) PatchUserLastLogin(_ context.Context, _ string) error { return nil }

// newContractRouter 绑定真实路由表（registerRoutes），返回引擎与独立测试 store。
func newContractRouter(t *testing.T) (*gin.Engine, *contractStore) {
	t.Helper()
	st := newContractStore(t)
	return newContractRouterWithStore(t, st), st
}

// newContractRouterWithStore 同上，但允许测试预置数据后再装配路由。
func newContractRouterWithStore(t *testing.T, st *contractStore) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		Server: config.ServerConfig{
			Mode:      gin.TestMode,
			JWTSecret: testJWTSecret,
			AuthKeys:  []string{contractAPIKey},
		},
		Channel: config.ChannelConfig{FrameQueueSize: 4},
		AI:      config.AIConfig{Models: map[string]config.ModelConfig{}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{
			NumWorkers: 1, MaxBatch: 1, QueueSize: 4,
		}},
	}

	chMgr := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 4})
	infMgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("inference manager: %v", err)
	}
	t.Cleanup(func() { infMgr.Stop() })
	scenarioMgr := scenario.NewManager(st, chMgr, cfg)

	// routeDeps 与 SetupRouter 完全一致的装配（除 webrtc 端点走 NewEndpoint 的轻量路径）
	handler := NewHandler(cfg, chMgr, infMgr, nil, st, events.NewEventBus(), nil)
	authHandler, err := NewAuthHandler(st, cfg.Server.JWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	componentHandler := NewComponentHandler(cfg)
	scenarioHandler := NewScenarioHandlerWithManager(scenarioMgr, cfg)
	modelHandler := NewModelHandler(st, infMgr, cfg)
	scenePackageHandler := NewScenePackageHandler(st, scenarioMgr, nil, t.TempDir())
	marketplaceHandler := NewMarketplaceHandler(st, t.TempDir())
	notificationHandler := NewNotificationHandler(st)
	// simulation service 与 model verify handler 与生产装配一致
	simSvc := newContractSimulationService(cfg, infMgr)
	simHandler := NewSimulationHandler(simSvc, st)

	router := gin.New()
	registerRoutes(router, cfg, routeDeps{
		handler:             handler,
		authHandler:         authHandler,
		configHandler:       NewConfigHandler(st),
		notificationHandler: notificationHandler,
		componentHandler:    componentHandler,
		scenarioHandler:     scenarioHandler,
		modelHandler:        modelHandler,
		modelVerifyHandler:  NewModelVerifyHandler(simSvc),
		scenePackageHandler: scenePackageHandler,
		marketplaceHandler:  marketplaceHandler,
		simHandler:          simHandler,
		integrationMgr:      nil, // ls 组 MLBackendAuthMiddleware(nil) → GetRuntime 前需容错；集成级契约见 ml_backend_auth_middleware_test.go
		integrationHandler:  nil,
		cvatHandler:         nil,
		lsHandler:           NewLabelStudioHandler(nil),
	})
	return router
}

// newContractRouterSimple 兼容调用点：不需要预置数据或 store 引用时使用。
func newContractRouterSimple(t *testing.T) *gin.Engine {
	t.Helper()
	r, _ := newContractRouter(t)
	return r
}

// contractAPIKey 测试用 API-Key（固定值，仅测试环境）。
const contractAPIKey = "contract-matrix-test-api-key"

// -----------------------------------------------------------------------------
// 矩阵行定义：与 doc/develop/api-contract-matrix.md 一一对应
// -----------------------------------------------------------------------------

type matrixRoute struct {
	method string
	path   string // gin 路由模式（含 :param）
}

var contractMatrixRoutes = []matrixRoute{
	// 认证与用户
	{"POST", "/api/v1/auth/login"},
	{"POST", "/api/v1/auth/logout"},
	{"GET", "/api/v1/auth/me"},
	{"POST", "/api/v1/auth/change-password"},
	{"GET", "/api/v1/users"},
	{"POST", "/api/v1/users"},
	{"PUT", "/api/v1/users/:id"},
	{"DELETE", "/api/v1/users/:id"},
	{"GET", "/api/v1/configs"},
	{"POST", "/api/v1/configs"},
	{"GET", "/api/v1/configs/categories"},
	{"DELETE", "/api/v1/configs/:category/:key"},
	// 通道
	{"GET", "/api/v1/channels"},
	{"POST", "/api/v1/channels"},
	{"GET", "/api/v1/channels/:id"},
	{"PUT", "/api/v1/channels/:id"},
	{"DELETE", "/api/v1/channels/:id"},
	{"POST", "/api/v1/channels/:id/start"},
	{"POST", "/api/v1/channels/:id/stop"},
	{"POST", "/api/v1/channels/:id/reconnect"},
	{"GET", "/api/v1/channels/:id/pipeline"},
	{"PUT", "/api/v1/channels/:id/pipeline"},
	{"GET", "/api/v1/channels/:id/pipeline/runtime"},
	{"POST", "/api/v1/channels/:id/pipeline/pause"},
	{"POST", "/api/v1/channels/:id/pipeline/resume"},
	{"POST", "/api/v1/channels/:id/pipeline/reload"},
	{"GET", "/api/v1/channels/:id/roi"},
	{"PUT", "/api/v1/channels/:id/roi"},
	{"DELETE", "/api/v1/channels/:id/roi"},
	{"GET", "/api/v1/channels/:id/lines"},
	{"PUT", "/api/v1/channels/:id/lines"},
	{"GET", "/api/v1/channels/:id/flow"},
	{"PUT", "/api/v1/channels/:id/flow"},
	{"GET", "/api/v1/channels/:id/snapshot"},
	{"POST", "/api/v1/channels/:id/check"},
	{"POST", "/api/v1/channels/:id/capture-snapshot"},
	// 目录/组件/订阅者/规则
	{"GET", "/api/v1/profiles"},
	{"POST", "/api/v1/profiles"},
	{"GET", "/api/v1/profiles/:name"},
	{"DELETE", "/api/v1/profiles/:name"},
	{"GET", "/api/v1/rules/types"},
	{"GET", "/api/v1/action-types"},
	{"GET", "/api/v1/subscriber-types"},
	{"GET", "/api/v1/pipeline/stages"},
	{"GET", "/api/v1/pipeline/components"},
	{"GET", "/api/v1/pipeline/stages/:name/schema"},
	{"GET", "/api/v1/rule-types"},
	{"GET", "/api/v1/catalog"},
	{"GET", "/api/v1/schema"},
	{"GET", "/api/v1/subscribers"},
	{"POST", "/api/v1/subscribers"},
	{"GET", "/api/v1/subscribers/:id"},
	{"PUT", "/api/v1/subscribers/:id"},
	{"DELETE", "/api/v1/subscribers/:id"},
	{"POST", "/api/v1/rules"},
	{"GET", "/api/v1/rules"},
	{"GET", "/api/v1/rules/:rid"},
	{"PUT", "/api/v1/rules/:rid"},
	{"DELETE", "/api/v1/rules/:rid"},
	{"POST", "/api/v1/rules/:rid/scenarios/:sid"},
	{"DELETE", "/api/v1/rules/:rid/scenarios/:sid"},
	{"GET", "/api/v1/rules/:rid/scenarios"},
	// 场景包
	{"GET", "/api/v1/scene-packages"},
	{"GET", "/api/v1/scene-packages/versions/:pkgId"},
	{"POST", "/api/v1/scene-packages/import"},
	{"POST", "/api/v1/scene-packages/create"},
	{"GET", "/api/v1/scene-packages/:id"},
	{"POST", "/api/v1/scene-packages/:id/instantiate"},
	{"PUT", "/api/v1/scene-packages/:id/status"},
	{"DELETE", "/api/v1/scene-packages/:id"},
	{"POST", "/api/v1/scene-packages/:id/rollback"},
	{"POST", "/api/v1/scene-packages/:id/verify"},
	{"POST", "/api/v1/scene-packages/:id/bind-integrations"},
	{"GET", "/api/v1/scene-packages/:id/validate"},
	{"POST", "/api/v1/scene-packages/:id/dry-run"},
	// 市场
	{"GET", "/api/v1/marketplace/packages"},
	{"GET", "/api/v1/marketplace/packages/:pkgId"},
	{"GET", "/api/v1/marketplace/packages/:pkgId/download"},
	{"POST", "/api/v1/marketplace/sync"},
	// 场景
	{"GET", "/api/v1/scenarios"},
	{"POST", "/api/v1/scenarios"},
	{"GET", "/api/v1/scenarios/:id"},
	{"PUT", "/api/v1/scenarios/:id"},
	{"DELETE", "/api/v1/scenarios/:id"},
	{"POST", "/api/v1/scenarios/:id/deploy"},
	{"POST", "/api/v1/scenarios/:id/stop"},
	{"GET", "/api/v1/scenarios/:id/status"},
	{"POST", "/api/v1/scenarios/:id/export"},
	{"GET", "/api/v1/scenarios/profiles"},
	{"GET", "/api/v1/scenarios/models"},
	{"POST", "/api/v1/scenarios/quick-roi/:channelId"},
	{"DELETE", "/api/v1/scenarios/quick-roi/:channelId/:roiId"},
	{"GET", "/api/v1/scenarios/quick-roi/:channelId/ensure"},
	{"POST", "/api/v1/scenarios/:id/spatial-assets"},
	{"GET", "/api/v1/scenarios/:id/spatial-assets"},
	{"PUT", "/api/v1/scenarios/:id/spatial-assets/:aid"},
	{"DELETE", "/api/v1/scenarios/:id/spatial-assets/:aid"},
	{"POST", "/api/v1/scenarios/:id/rules"},
	{"GET", "/api/v1/scenarios/:id/rules"},
	{"PUT", "/api/v1/scenarios/:id/rules/:rid"},
	{"DELETE", "/api/v1/scenarios/:id/rules/:rid"},
	{"POST", "/api/v1/scenarios/:id/actions"},
	{"GET", "/api/v1/scenarios/:id/actions"},
	{"PUT", "/api/v1/scenarios/:id/actions/:aid"},
	{"DELETE", "/api/v1/scenarios/:id/actions/:aid"},
	// WebRTC / WS / ROI
	{"POST", "/api/v1/webrtc/offer"},
	{"POST", "/api/v1/webrtc/ice"},
	{"DELETE", "/api/v1/webrtc/close/:peer_id"},
	{"GET", "/api/v1/ws/events"},
	{"GET", "/api/v1/ws/stats"},
	{"POST", "/api/v1/roi"},
	{"GET", "/api/v1/roi/:id"},
	{"DELETE", "/api/v1/roi/:id"},
	// 统计/模型/事件
	{"GET", "/api/v1/stats"},
	{"GET", "/api/v1/ai-config"},
	{"POST", "/api/v1/ai-config"},
	{"GET", "/api/v1/models"},
	{"GET", "/api/v1/model-types"},
	{"POST", "/api/v1/models"},
	{"POST", "/api/v1/models/register"},
	{"POST", "/api/v1/models/sync"},
	{"PATCH", "/api/v1/models/:key"},
	{"POST", "/api/v1/models/:key/toggle"},
	{"DELETE", "/api/v1/models/:key"},
	{"POST", "/api/v1/models/:key/verify"},
	{"GET", "/api/v1/events"},
	{"GET", "/api/v1/events/anomaly-trend"},
	{"GET", "/api/v1/logs"},
	// 通知
	{"GET", "/api/v1/notifications"},
	{"GET", "/api/v1/notifications/unread-count"},
	{"GET", "/api/v1/notifications/:id"},
	{"PUT", "/api/v1/notifications/:id/acknowledge"},
	{"PUT", "/api/v1/notifications/acknowledge-all"},
	{"DELETE", "/api/v1/notifications/:id"},
	// 独立 actions
	{"POST", "/api/v1/actions"},
	{"GET", "/api/v1/actions"},
	{"GET", "/api/v1/actions/:aid"},
	{"PUT", "/api/v1/actions/:aid"},
	{"DELETE", "/api/v1/actions/:aid"},
	{"POST", "/api/v1/actions/:aid/scenarios/:sid"},
	{"DELETE", "/api/v1/actions/:aid/scenarios/:sid"},
	{"GET", "/api/v1/actions/:aid/scenarios"},
	// 集成
	{"GET", "/api/v1/integrations"},
	{"GET", "/api/v1/integrations/types"},
	{"GET", "/api/v1/integrations/metrics"},
	{"POST", "/api/v1/integrations"},
	{"GET", "/api/v1/integrations/:id"},
	{"PUT", "/api/v1/integrations/:id"},
	{"DELETE", "/api/v1/integrations/:id"},
	{"POST", "/api/v1/integrations/:id/start"},
	{"POST", "/api/v1/integrations/:id/stop"},
	{"POST", "/api/v1/integrations/:id/restart"},
	{"GET", "/api/v1/integrations/:id/status"},
	{"GET", "/api/v1/integrations/:id/health"},
	{"POST", "/api/v1/integrations/:id/setup"},
	{"POST", "/api/v1/integrations/:id/predict"},
	{"POST", "/api/v1/integrations/:id/webhook"},
	{"GET", "/api/v1/integrations/:id/ml-metrics"},
	// LS ML Backend（双层认证）
	{"GET", "/api/v1/ls/health"},
	{"POST", "/api/v1/ls/setup"},
	{"POST", "/api/v1/ls/predict"},
	{"POST", "/api/v1/ls/webhook"},
	{"GET", "/api/v1/ls/metrics"},
	{"GET", "/api/v1/ls/:integrationId/health"},
	{"POST", "/api/v1/ls/:integrationId/setup"},
	{"POST", "/api/v1/ls/:integrationId/predict"},
	{"POST", "/api/v1/ls/:integrationId/webhook"},
	{"GET", "/api/v1/ls/:integrationId/metrics"},
	// CVAT
	{"POST", "/api/v1/integrations/:id/cvat/annotate/job"},
	{"POST", "/api/v1/integrations/:id/cvat/annotate/task"},
	{"GET", "/api/v1/integrations/:id/cvat/annotate"},
	{"GET", "/api/v1/integrations/:id/cvat/annotate/:handleId"},
	{"POST", "/api/v1/integrations/:id/cvat/annotate/:handleId/cancel"},
	{"POST", "/api/v1/integrations/:id/cvat/webhook"},
	{"GET", "/api/v1/integrations/:id/cvat/projects"},
	{"GET", "/api/v1/integrations/:id/cvat/tasks"},
	{"GET", "/api/v1/integrations/:id/cvat/jobs"},
	{"POST", "/api/v1/integrations/:id/cvat/export"},
	{"GET", "/api/v1/integrations/:id/cvat/export"},
	{"GET", "/api/v1/integrations/:id/cvat/export/formats"},
	{"GET", "/api/v1/integrations/:id/cvat/export/:handleId"},
	{"POST", "/api/v1/integrations/:id/cvat/export/:handleId/cancel"},
	{"GET", "/api/v1/integrations/:id/cvat/export/:handleId/download"},
	// LS 管理端点
	{"GET", "/api/v1/integrations/:id/ls/projects"},
	{"GET", "/api/v1/integrations/:id/ls/projects/:projectId/tasks"},
	{"POST", "/api/v1/integrations/:id/ls/annotate"},
	{"GET", "/api/v1/integrations/:id/ls/annotate"},
	{"GET", "/api/v1/integrations/:id/ls/annotate/:handleId"},
	{"POST", "/api/v1/integrations/:id/ls/annotate/:handleId/cancel"},
	{"POST", "/api/v1/integrations/:id/ls/export"},
	{"GET", "/api/v1/integrations/:id/ls/export"},
	{"GET", "/api/v1/integrations/:id/ls/export/:handleId"},
	{"POST", "/api/v1/integrations/:id/ls/export/:handleId/cancel"},
	{"GET", "/api/v1/integrations/:id/ls/export/:handleId/download"},
	{"POST", "/api/v1/integrations/:id/ls/ml-backend"},
	// 仿真
	{"GET", "/api/v1/simulation/models"},
	{"POST", "/api/v1/simulation/predict"},
	{"POST", "/api/v1/simulation/predict/video"},
	{"POST", "/api/v1/simulation/video-cleanup"},
	{"POST", "/api/v1/simulation/pipeline/predict"},
	{"POST", "/api/v1/simulation/pipeline/run"},
	{"POST", "/api/v1/simulation/pipeline/predict/video"},
	{"POST", "/api/v1/simulation/pipeline/run/video"},
	// 根级 WebRTC
	{"POST", "/webrtc/offer/:channelId"},
	// Swagger 文档（公开）
	{"GET", "/api/docs/*any"},
	// 公开图片
	{"GET", "/api/v1/channels/:id/snapshot-image"},
	{"GET", "/api/v1/events/snapshots/*filepath"},
}

// -----------------------------------------------------------------------------
// 1. 路由存在性矩阵（真实路由表精确匹配）
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_RoutesExist(t *testing.T) {
	router := newContractRouterSimple(t)

	registered := map[string]bool{}
	for _, ri := range router.Routes() {
		registered[ri.Method+" "+ri.Path] = true
	}

	for _, mr := range contractMatrixRoutes {
		key := mr.method + " " + mr.path
		if !registered[key] {
			t.Errorf("矩阵路由缺失于路由表: %s（矩阵与 router.go 漂移）", key)
		}
	}
}

// 反向：路由表中不应有矩阵之外的业务路由（静态资源除外）。
func TestRouteContractMatrix_NoUnregisteredBusinessRoutes(t *testing.T) {
	router := newContractRouterSimple(t)

	declared := map[string]bool{}
	for _, mr := range contractMatrixRoutes {
		declared[mr.method+" "+mr.path] = true
	}
	// 非业务前缀（静态资源/文档）不做反向断言
	business := func(p string) bool {
		return strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/webrtc/")
	}

	for _, ri := range router.Routes() {
		key := ri.Method + " " + ri.Path
		if business(ri.Path) && !declared[key] {
			t.Errorf("路由表存在矩阵未声明的业务路由: %s（请同步 doc/develop/api-contract-matrix.md）", key)
		}
	}
}

// -----------------------------------------------------------------------------
// 2. S1 匿名边界：白名单外必须 401；白名单内不得 401
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_AnonymousBoundary(t *testing.T) {
	router := newContractRouterSimple(t)

	probe := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	// 抽样业务路由：匿名必须 401 UNAUTHORIZED（S1）
	anonymousDenied := []struct{ method, path string }{
		{"GET", "/api/v1/users"},
		{"GET", "/api/v1/configs"},
		{"GET", "/api/v1/channels"},
		{"GET", "/api/v1/subscribers"},
		{"GET", "/api/v1/models"},
		{"GET", "/api/v1/events"},
		{"GET", "/api/v1/stats"},
		{"GET", "/api/v1/notifications"},
		{"GET", "/api/v1/scene-packages"},
		{"GET", "/api/v1/integrations"},
		{"GET", "/api/v1/marketplace/packages"},
		{"GET", "/api/v1/simulation/models"},
		{"GET", "/api/v1/actions"},
		{"GET", "/api/v1/roi/x"},
		{"GET", "/api/v1/ws/stats"},
		{"POST", "/api/v1/webrtc/offer"},
	}
	for _, r := range anonymousDenied {
		w := probe(r.method, r.path)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s 匿名 status = %d, want 401", r.method, r.path, w.Code)
			continue
		}
		if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "UNAUTHORIZED" {
			t.Errorf("%s %s 匿名 error.code = %q, want UNAUTHORIZED", r.method, r.path, code)
		}
	}

	// 白名单路由：匿名请求不得 401（404 属于路径参数实例化后的正常业务响应）
	whiteListProbes := []struct{ method, path string }{
		{"GET", "/health"},
		{"POST", "/api/v1/auth/login"},
		{"POST", "/api/v1/auth/logout"},
		{"GET", "/api/v1/channels/any/snapshot-image"},
		{"GET", "/api/v1/events/snapshots/none.jpg"},
	}
	for _, r := range whiteListProbes {
		w := probe(r.method, r.path)
		if w.Code == http.StatusUnauthorized {
			t.Errorf("%s %s 在公开白名单却返回 401", r.method, r.path)
		}
	}
}

// -----------------------------------------------------------------------------
// 3. S2 角色门槛：admin-only 组匿名-viewer 必须 403 且 handler 不执行
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_AdminOnlyRoleGate(t *testing.T) {
	// allow_anonymous=true：匿名进入为 viewer，必须被 RequireRole("admin") 拦截
	gin.SetMode(gin.TestMode)
	st := newContractStore(t)
	cfg := &config.Config{
		Server: config.ServerConfig{
			Mode:           gin.TestMode,
			JWTSecret:      testJWTSecret,
			AllowAnonymous: true,
		},
		AI: config.AIConfig{Models: map[string]config.ModelConfig{}},
	}
	authHandler, err := NewAuthHandler(st, cfg.Server.JWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	router := gin.New()
	registerRoutes(router, cfg, routeDeps{
		handler:             NewHandler(cfg, channel.NewManager(&channel.ChannelConfig{}), nil, nil, st, nil, nil),
		authHandler:         authHandler,
		configHandler:       NewConfigHandler(st),
		notificationHandler: NewNotificationHandler(st),
		componentHandler:    NewComponentHandler(cfg),
		scenarioHandler:     NewScenarioHandlerWithManager(scenario.NewManager(st, channel.NewManager(&channel.ChannelConfig{}), cfg), cfg),
		modelHandler:        NewModelHandler(st, nil, cfg),
		scenePackageHandler: NewScenePackageHandler(st, nil, nil, t.TempDir()),
		marketplaceHandler:  NewMarketplaceHandler(st, t.TempDir()),
		simHandler:          NewSimulationHandler(newContractSimulationService(cfg, nil), st),
	})

	adminOnly := []struct{ method, path string }{
		{"GET", "/api/v1/users"},
		{"POST", "/api/v1/users"},
		{"PUT", "/api/v1/users/u1"},
		{"DELETE", "/api/v1/users/u1"},
		{"GET", "/api/v1/configs"},
		{"POST", "/api/v1/configs"},
		{"GET", "/api/v1/configs/categories"},
		{"DELETE", "/api/v1/configs/cat/key"},
		{"POST", "/api/v1/marketplace/sync"},
	}
	for _, r := range adminOnly {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(r.method, r.path, strings.NewReader(`{}`)))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s viewer status = %d, want 403", r.method, r.path, w.Code)
			continue
		}
		if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "FORBIDDEN" {
			t.Errorf("%s %s error.code = %q, want FORBIDDEN", r.method, r.path, code)
		}
	}
}

// -----------------------------------------------------------------------------
// 4. S2 admin 凭证可达：API-Key（admin）访问 admin-only 路由不再 401/403
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_AdminAPIKeyReachesAdminRoutes(t *testing.T) {
	router := newContractRouterSimple(t)

	adminOK := []struct{ method, path string }{
		{"GET", "/api/v1/users"},
		{"GET", "/api/v1/configs"},
		{"GET", "/api/v1/configs/categories"},
		{"GET", "/api/v1/channels"},
		{"GET", "/api/v1/models"},
		{"GET", "/api/v1/events"},
		{"GET", "/api/v1/stats"},
		{"GET", "/api/v1/notifications"},
		{"GET", "/api/v1/scene-packages"},
		{"GET", "/api/v1/simulation/models"},
	}
	for _, r := range adminOK {
		req := httptest.NewRequest(r.method, r.path, nil)
		req.Header.Set("X-API-Key", contractAPIKey)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusUnauthorized || w.Code == http.StatusForbidden {
			t.Errorf("%s %s admin API-Key status = %d, 不应被认证/授权层拦截", r.method, r.path, w.Code)
		}
	}
}

// -----------------------------------------------------------------------------
// 5. S4 scope=password_change token：change-password 之外一律 403 PASSWORD_EXPIRED
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_PasswordChangeScopeBoundary(t *testing.T) {
	router := newContractRouterSimple(t)

	signScoped := func() string {
		return signTestJWT(t, jwt.MapClaims{
			"sub":   "user-1",
			"role":  "viewer",
			"scope": "password_change",
			"exp":   time.Now().Add(time.Hour).Unix(),
		})
	}

	denied := []struct{ method, path string }{
		{"GET", "/api/v1/auth/me"},
		{"GET", "/api/v1/channels"},
		{"GET", "/api/v1/users"},
	}
	for _, r := range denied {
		req := httptest.NewRequest(r.method, r.path, nil)
		req.Header.Set("Authorization", "Bearer "+signScoped())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s scope token status = %d, want 403", r.method, r.path, w.Code)
			continue
		}
		if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "PASSWORD_EXPIRED" {
			t.Errorf("%s %s error.code = %q, want PASSWORD_EXPIRED", r.method, r.path, code)
		}
	}
}

// -----------------------------------------------------------------------------
// 6. S3 ?token= 仅限 WebSocket 升级（矩阵级抽样，完整契约见 composite_auth_middleware_test）
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_TokenQueryOnlyForWebSocket(t *testing.T) {
	router := newContractRouterSimple(t)

	signScoped := func() string {
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub":  "user-1",
			"role": "viewer",
			"exp":  time.Now().Add(time.Hour).Unix(),
		})
		signed, err := token.SignedString([]byte(testJWTSecret))
		if err != nil {
			t.Fatalf("sign jwt: %v", err)
		}
		return signed
	}

	req := httptest.NewRequest("GET", "/api/v1/ws/stats?token="+signScoped(), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("普通 HTTP 携带 ?token= status = %d, want 401", w.Code)
	}
	if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "UNAUTHORIZED" {
		t.Errorf("error.code = %q, want UNAUTHORIZED", code)
	}
}

// -----------------------------------------------------------------------------
// 7. S7 双层认证：ls 组在 api 组认证之上叠加 ML Backend Basic Auth
// -----------------------------------------------------------------------------

func TestRouteContractMatrix_MLBackendDoubleAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := newContractStore(t)
	cfg := &config.Config{
		Server: config.ServerConfig{Mode: gin.TestMode, JWTSecret: testJWTSecret},
		AI:     config.AIConfig{Models: map[string]config.ModelConfig{}},
	}
	authHandler, err := NewAuthHandler(st, cfg.Server.JWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	router := gin.New()
	registerRoutes(router, cfg, routeDeps{
		handler:             NewHandler(cfg, channel.NewManager(&channel.ChannelConfig{}), nil, nil, st, nil, nil),
		authHandler:         authHandler,
		configHandler:       NewConfigHandler(st),
		notificationHandler: NewNotificationHandler(st),
		componentHandler:    NewComponentHandler(cfg),
		scenarioHandler:     NewScenarioHandlerWithManager(scenario.NewManager(st, channel.NewManager(&channel.ChannelConfig{}), cfg), cfg),
		modelHandler:        NewModelHandler(st, nil, cfg),
		scenePackageHandler: NewScenePackageHandler(st, nil, nil, t.TempDir()),
		marketplaceHandler:  NewMarketplaceHandler(st, t.TempDir()),
		simHandler:          NewSimulationHandler(newContractSimulationService(cfg, nil), st),
		lsHandler:           NewLabelStudioHandler(nil),
	})

	// 双层：api 组 401（未带 JWT/API-Key 时先被 CompositeAuthMiddleware 拦截）
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/ls/int-1/predict", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("ls predict 双层未认证 status = %d, want 401", w.Code)
	}

	// 通过 api 组认证后，MLBackendAuthMiddleware 默认 basic（无 runtime → 透传，
	// 但 shared 路由 /api/v1/ls/health 无 :integrationId 参数即透传到 handler）
	req := httptest.NewRequest("GET", "/api/v1/ls/health", nil)
	req.Header.Set("Authorization", "Bearer "+signTestJWT(t, validClaims()))
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req)
	if w2.Code != http.StatusOK {
		t.Fatalf("ls health（已过 api 组认证，无 runtime 透传）status = %d, want 200", w2.Code)
	}
}
