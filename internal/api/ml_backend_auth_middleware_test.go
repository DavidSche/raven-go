package api

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// =============================================================================
// MLBackendAuthMiddleware 契约回归测试（方案 doc/develop/TDD质量改进方案.md S7 / P1-5）
//
// 被测契约（router.go MLBackendAuthMiddleware）：
//   1. 安全默认（S7）：runtime 存在但未配置 ls_ml_auth_mode 时，强制按 basic 处理
//      —— 无凭证 401 + WWW-Authenticate（原 "none" 默认曾构成认证绕过，已修复）。
//   2. basic 模式：校验 ls_ml_basic_user/ls_ml_basic_pass（constant-time 比较）；
//      凭证未配置时回退弱默认 raven/raven 并打印安全告警（当前契约，显式固定）。
//   3. 显式 none：放行并打印安全告警（必须显式配置才可达）。
//   4. 无 :integrationId 参数（旧版共享路由）与 runtime 不存在：透传——
//      生产环境中这些路由仍处于 api 组的 CompositeAuthMiddleware（JWT/API-Key）之后，
//      本中间件是第二层集成级认证，透传即"不做集成级检查"。
//   5. 自定义 authMode（default 分支）：携带 Basic 头时校验，未携带时透传。
//
// Oracle：状态码 + error.code + WWW-Authenticate 头 + handler 是否执行。
// =============================================================================

// stubMLDriver 最小 Driver 实现（不实现 HealthChecker，避免测试期启动健康检查 goroutine）。
type stubMLDriver struct{}

func (d *stubMLDriver) Type() string { return "mock" }
func (d *stubMLDriver) Start() error { return nil }
func (d *stubMLDriver) Stop() error  { return nil }

// mlAuthStore 只实现 Manager.Start/Stop 触达的 store 方法（嵌入接口 nil，误用即 panic 暴露）。
type mlAuthStore struct {
	store.Store
	integrations map[string]*model.Integration
}

func (s *mlAuthStore) GetIntegration(_ context.Context, id string) (*model.Integration, error) {
	i, ok := s.integrations[id]
	if !ok {
		return nil, context.DeadlineExceeded // store 语义：找不到返回 error
	}
	return i, nil
}

func (s *mlAuthStore) PatchIntegrationStatus(_ context.Context, _, _ string) error { return nil }

// newMLAuthManager 通过公开 API 构造含已启动 runtime 的 Manager。
func newMLAuthManager(t *testing.T, integrationID string, cfg map[string]any) *integration.Manager {
	t.Helper()

	st := &mlAuthStore{integrations: map[string]*model.Integration{
		integrationID: {
			ID:     integrationID,
			Name:   "ls-test",
			Type:   "mock",
			Status: "inactive",
			Config: cfg,
		},
	}}
	reg := integration.NewDriverRegistry()
	reg.Register("mock", func(_ map[string]any, _ *integration.InferenceService) (integration.Driver, error) {
		return &stubMLDriver{}, nil
	})
	reg.RegisterConfigValidator("mock", func(_ map[string]any) error {
		return nil
	})

	mgr := integration.NewManager(st, reg, nil, nil)
	ctx := context.Background()
	if err := mgr.Start(ctx, integrationID); err != nil {
		t.Fatalf("start integration runtime: %v", err)
	}
	t.Cleanup(func() {
		_ = mgr.Stop(ctx, integrationID)
	})
	return mgr
}

// newMLAuthRouter 组装中间件 + 探针路由，路由形态对齐 router.go 的 lsGroup。
func newMLAuthRouter(t *testing.T, cfg map[string]any) (*gin.Engine, *bool) {
	r, hit, _ := newMLAuthRouterFull(t, cfg)
	return r, hit
}

// newMLAuthRouterFull 同上，但额外返回共享路由（无 :integrationId）探针，
// 用于透传分支用例。
func newMLAuthRouterFull(t *testing.T, cfg map[string]any) (*gin.Engine, *bool, *bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	mgr := newMLAuthManager(t, "int-1", cfg)
	hit := new(bool)
	hitShared := new(bool)
	probe := func(c *gin.Context) {
		*hit = true
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}

	r := gin.New()
	ls := r.Group("/ls", MLBackendAuthMiddleware(mgr))
	{
		// 无 :integrationId → 共享路由透传分支（对齐 router.go lsGroup 的 /health）
		ls.GET("/health", func(c *gin.Context) {
			*hitShared = true
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		ls.POST("/:integrationId/predict", probe)
	}
	return r, hit, hitShared
}

func basicAuthHeader(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func postML(r *gin.Engine, path, authHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// -----------------------------------------------------------------------------
// S7 核心：未配置 ls_ml_auth_mode → 默认 basic（安全默认）
// -----------------------------------------------------------------------------

func TestMLBackendAuth_UnconfiguredMode_DefaultsToBasicAndRejectsAnonymous(t *testing.T) {
	// 关键 Oracle：config 中没有任何 ls_ml_auth_mode 键
	r, hit := newMLAuthRouter(t, map[string]any{"url": "http://example.com"})

	w := postML(r, "/ls/int-1/predict", "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (secure default must be basic, not none)", w.Code)
	}
	if got := w.Header().Get("WWW-Authenticate"); got != `Basic realm="raven-go ML Backend"` {
		t.Fatalf("WWW-Authenticate = %q, want Basic challenge", got)
	}
	success, code := parseEnvelopeCode(t, w.Body.Bytes())
	if success || code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q, want UNAUTHORIZED", code)
	}
	if *hit {
		t.Fatal("handler must not run without credentials under secure default")
	}
}

func TestMLBackendAuth_BasicMode_ValidCredentials_Pass(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{
		"ls_ml_auth_mode":  "basic",
		"ls_ml_basic_user": "svc-ls",
		"ls_ml_basic_pass": "s3cret",
	})

	w := postML(r, "/ls/int-1/predict", basicAuthHeader("svc-ls", "s3cret"))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", w.Code, w.Body.String())
	}
	if !*hit {
		t.Fatal("handler must run with valid basic credentials")
	}
}

func TestMLBackendAuth_BasicMode_WrongPassword_Rejected(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{
		"ls_ml_auth_mode":  "basic",
		"ls_ml_basic_user": "svc-ls",
		"ls_ml_basic_pass": "s3cret",
	})

	w := postML(r, "/ls/int-1/predict", basicAuthHeader("svc-ls", "wrong-pass"))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if got := w.Header().Get("WWW-Authenticate"); got == "" {
		t.Fatal("401 must include WWW-Authenticate challenge")
	}
	if *hit {
		t.Fatal("handler must not run with wrong password")
	}
}

func TestMLBackendAuth_BasicMode_UnknownUser_Rejected(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{
		"ls_ml_auth_mode":  "basic",
		"ls_ml_basic_user": "svc-ls",
		"ls_ml_basic_pass": "s3cret",
	})

	w := postML(r, "/ls/int-1/predict", basicAuthHeader("attacker", "s3cret"))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if *hit {
		t.Fatal("handler must not run for unknown user")
	}
}

// -----------------------------------------------------------------------------
// fail-closed：mode=basic 但凭证未配置 → 503，绝不回退到公开默认凭证
// （raven/raven 之类默认值等价于把 /predict、/webhook 开放给任何读过文档的人）
// -----------------------------------------------------------------------------

func TestMLBackendAuth_BasicMode_MissingCredentials_FailsClosed(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{"ls_ml_auth_mode": "basic"})

	for _, header := range []string{
		basicAuthHeader("raven", "raven"),
		basicAuthHeader("admin", "admin"),
		basicAuthHeader("anything", "anything"),
	} {
		w := postML(r, "/ls/int-1/predict", header)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 when credentials are not configured", w.Code)
		}
		if !strings.Contains(w.Body.String(), "ML_BACKEND_NOT_CONFIGURED") {
			t.Fatalf("body = %s, want ML_BACKEND_NOT_CONFIGURED", w.Body.String())
		}
	}
	if *hit {
		t.Fatal("handler must not run when ML backend credentials are unconfigured")
	}
}

// -----------------------------------------------------------------------------
// 显式 none：唯一放行匿名的路径（必须显式配置）
// -----------------------------------------------------------------------------

func TestMLBackendAuth_ExplicitNone_AllowsAnonymous(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{"ls_ml_auth_mode": "none"})

	w := postML(r, "/ls/int-1/predict", "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (explicit none is opt-in)", w.Code)
	}
	if !*hit {
		t.Fatal("handler must run under explicit none mode")
	}
}

// -----------------------------------------------------------------------------
// 自定义 authMode（default 分支）：携带 Basic 头时校验，未携带时透传
// -----------------------------------------------------------------------------

func TestMLBackendAuth_CustomMode_WithBasicHeader_ValidateCredentials(t *testing.T) {
	cfg := map[string]any{
		"ls_ml_auth_mode":  "custom-scheme",
		"ls_ml_basic_user": "svc-ls",
		"ls_ml_basic_pass": "s3cret",
	}
	r, hit := newMLAuthRouter(t, cfg)

	// 正确凭证 → 通过
	w := postML(r, "/ls/int-1/predict", basicAuthHeader("svc-ls", "s3cret"))
	if w.Code != http.StatusOK || !*hit {
		t.Fatalf("status = %d hit = %v, want 200/true (custom mode validates Basic when present)", w.Code, *hit)
	}

	// 错误凭证 → 拒绝
	*hit = false
	w2 := postML(r, "/ls/int-1/predict", basicAuthHeader("svc-ls", "nope"))
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w2.Code)
	}
	if *hit {
		t.Fatal("handler must not run with wrong credentials in custom mode")
	}
}

// -----------------------------------------------------------------------------
// 透传分支：无 :integrationId（共享路由）与未知 runtime
// 生产环境中这些路由位于 api 组 CompositeAuthMiddleware 之后，此处只固定
// 本中间件"不做集成级检查"的语义。
// -----------------------------------------------------------------------------

func TestMLBackendAuth_NoIntegrationParam_PassesThrough(t *testing.T) {
	r, _, hitShared := newMLAuthRouterFull(t, map[string]any{})

	req := httptest.NewRequest(http.MethodGet, "/ls/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (shared routes pass through this middleware)", w.Code)
	}
	if !*hitShared {
		t.Fatal("shared-route handler must run (no integration param)")
	}
}

func TestMLBackendAuth_UnknownRuntime_PassesThrough(t *testing.T) {
	r, hit := newMLAuthRouter(t, map[string]any{})

	w := postML(r, "/ls/int-unknown/predict", "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (unknown runtime passes through)", w.Code)
	}
	if !*hit {
		t.Fatal("handler must run for unknown runtime (outer CompositeAuth is the gate)")
	}
}
