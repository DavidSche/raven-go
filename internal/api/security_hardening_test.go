package api

// security_hardening_test.go — 代码评审（2026-10-30）安全/生命周期问题的回归测试。
//
// 覆盖：
//   GO-01 CORS fail-closed（空白名单不回显 Origin、不与 credentials 组合成 "*"）
//   GO-03 角色矩阵（viewer 不能写、operator 不能管理）
//   GO-04 API Key 不接受 ?api_key= 查询参数
//   GO-06 密码策略（≥8、拒绝与原密码相同）
//   GO-09 /metrics 默认要求 admin
//   GO-10 CORS 方法列表覆盖路由表实际方法
//   GO-14/15 JWT 密钥熵源失败返回错误、generateID 不为空

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// -----------------------------------------------------------------------------
// GO-01 CORS fail-closed
// -----------------------------------------------------------------------------

func newCORSRouter(t *testing.T, allowed []string, reflect bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS(allowed, reflect))
	r.GET("/probe", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.POST("/probe", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	return r
}

func doCORS(r *gin.Engine, method, origin, host string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/probe", nil)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCORS_NoOriginHeader_NoWildcardAllowOrigin(t *testing.T) {
	r := newCORSRouter(t, nil, false)
	w := doCORS(r, http.MethodGet, "", "raven.local")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty (must not fall back to \"*\")", got)
	}
	for _, v := range w.Header().Values("Access-Control-Allow-Credentials") {
		if v == "true" {
			t.Fatal("credentials must not be enabled without an explicit Origin")
		}
	}
}

func TestCORS_EmptyWhitelist_ReleaseMode_RejectsCrossOrigin(t *testing.T) {
	r := newCORSRouter(t, nil, false)

	w := doCORS(r, http.MethodGet, "https://evil.example", "raven.local")
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (fail-closed for unknown cross-origin)", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty for rejected origin", got)
	}

	// 同源请求即使携带 Origin 也必须放行（浏览器对同源 POST 也发送 Origin）。
	w = doCORS(r, http.MethodPost, "http://raven.local", "raven.local")
	if w.Code != http.StatusOK {
		t.Fatalf("same-origin status = %d, want 200", w.Code)
	}
}

func TestCORS_WhitelistMatch_EchoesOriginWithCredentials(t *testing.T) {
	r := newCORSRouter(t, []string{"https://console.example"}, false)

	w := doCORS(r, http.MethodGet, "https://console.example", "raven.local")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://console.example" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want echoed origin", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("Access-Control-Allow-Credentials = %q, want true", got)
	}
	if got := w.Header().Get("Vary"); !strings.Contains(got, "Origin") {
		t.Fatalf("Vary = %q, want to contain Origin (cache poisoning guard)", got)
	}

	w = doCORS(r, http.MethodGet, "https://other.example", "raven.local")
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for non-whitelisted origin", w.Code)
	}
}

func TestCORS_DebugReflect_AllowsAnyOrigin(t *testing.T) {
	r := newCORSRouter(t, nil, true)

	w := doCORS(r, http.MethodGet, "http://localhost:5173", "localhost:7070")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 in debug reflect mode", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want reflected origin", got)
	}
}

func TestCORS_Preflight(t *testing.T) {
	r := newCORSRouter(t, []string{"https://console.example"}, false)

	w := doCORS(r, http.MethodOptions, "https://console.example", "raven.local")
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", w.Code)
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("Access-Control-Allow-Methods = %q, want PATCH included", w.Header().Get("Access-Control-Allow-Methods"))
	}

	w = doCORS(r, http.MethodOptions, "https://evil.example", "raven.local")
	if w.Code != http.StatusForbidden {
		t.Fatalf("preflight status = %d, want 403 for rejected origin", w.Code)
	}
}

// GO-10: CORS 方法列表必须覆盖路由表实际使用的方法（否则跨域预检通过、实际请求被浏览器拦截）。
func TestCORS_AllowedMethodsCoverRouterMethods(t *testing.T) {
	r := newContractRouterSimple(t)
	allowed := map[string]bool{}
	for _, m := range strings.Split(corsAllowedMethods, ",") {
		allowed[strings.TrimSpace(m)] = true
	}
	for _, route := range r.Routes() {
		if route.Method == http.MethodHead || route.Method == http.MethodOptions {
			continue
		}
		if !allowed[route.Method] {
			t.Errorf("route %s %s uses method missing from CORS allow-list %q", route.Method, route.Path, corsAllowedMethods)
		}
	}
}

// -----------------------------------------------------------------------------
// GO-04 API Key 仅接受请求头
// -----------------------------------------------------------------------------

func TestCompositeAuth_APIKeyInQueryString_Rejected(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, nil, "?api_key=valid-api-key")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (API key must not be accepted via query string)", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run for API key passed as query parameter")
	}
}

// -----------------------------------------------------------------------------
// GO-09 /metrics 默认需要 admin
// -----------------------------------------------------------------------------

func newMetricsRouter(t *testing.T, cfg *config.Config) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	authHandler, err := NewAuthHandler(nil, testJWTSecret)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := gin.New()
	registerMetricsRoute(r, cfg, authHandler, CompositeAuthMiddleware(cfg, authHandler))
	return r
}

func TestMetrics_RequiresAdminByDefault(t *testing.T) {
	r := newMetricsRouter(t, &config.Config{Server: config.ServerConfig{
		JWTSecret: testJWTSecret,
		AuthKeys:  []string{"valid-api-key"},
	}})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", w.Code)
	}

	// viewer 也无权读取运行态指标
	viewerToken := signTestJWT(t, jwt.MapClaims{
		"sub": "user-viewer", "role": RoleViewer, "name": "viewer",
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
	})
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.AddCookie(&http.Cookie{Name: jwtCookieName, Value: viewerToken})
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer status = %d, want 403", w.Code)
	}

	// admin（X-API-Key）可抓取
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("X-API-Key", "valid-api-key")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("api key status = %d, want 200", w.Code)
	}
}

func TestMetrics_PublicOptIn(t *testing.T) {
	r := newMetricsRouter(t, &config.Config{Server: config.ServerConfig{
		JWTSecret:     testJWTSecret,
		MetricsPublic: true,
	}})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 when metrics_public=true", w.Code)
	}
}

// -----------------------------------------------------------------------------
// GO-03 角色矩阵：viewer 只读、operator 不能管理
// -----------------------------------------------------------------------------

func roleToken(t *testing.T, role string) *http.Cookie {
	t.Helper()
	token := signTestJWT(t, jwt.MapClaims{
		"sub": "user-" + role, "role": role, "name": role,
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
	})
	return &http.Cookie{Name: jwtCookieName, Value: token}
}

func doAuthed(r *gin.Engine, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoleMatrix_ViewerCannotWrite(t *testing.T) {
	r := newContractRouterSimple(t)
	viewer := roleToken(t, RoleViewer)

	cases := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/channels"},
		{http.MethodPut, "/api/v1/channels/ch-1"},
		{http.MethodPost, "/api/v1/channels/ch-1/start"},
		{http.MethodPut, "/api/v1/channels/ch-1/pipeline"},
		{http.MethodPut, "/api/v1/channels/ch-1/roi"},
		{http.MethodPost, "/api/v1/profiles"},
		{http.MethodPost, "/api/v1/rules"},
		{http.MethodPost, "/api/v1/actions"},
		{http.MethodPost, "/api/v1/subscribers"},
		{http.MethodPost, "/api/v1/scenarios"},
		{http.MethodPost, "/api/v1/models"},
		{http.MethodPost, "/api/v1/integrations"},
	}
	for _, tc := range cases {
		w := doAuthed(r, viewer, tc.method, tc.path, "{}")
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s status = %d, want 403 for viewer", tc.method, tc.path, w.Code)
		}
	}
}

func TestRoleMatrix_ViewerCanRead(t *testing.T) {
	r := newContractRouterSimple(t)
	viewer := roleToken(t, RoleViewer)

	for _, path := range []string{"/api/v1/channels", "/api/v1/rules", "/api/v1/scenarios", "/api/v1/events", "/api/v1/ws/events"} {
		w := doAuthed(r, viewer, http.MethodGet, path, "")
		if w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
			t.Errorf("GET %s status = %d, want readable by viewer", path, w.Code)
		}
	}
}

func TestRoleMatrix_OperatorCannotManageUsersOrDelete(t *testing.T) {
	r := newContractRouterSimple(t)
	operator := roleToken(t, RoleOperator)

	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/users"},
		{http.MethodGet, "/api/v1/configs"},
		{http.MethodDelete, "/api/v1/channels/ch-1"},
		{http.MethodDelete, "/api/v1/rules/r-1"},
		{http.MethodDelete, "/api/v1/scenarios/s-1"},
		{http.MethodPost, "/api/v1/integrations/int-1/restart"},
	}
	for _, tc := range cases {
		w := doAuthed(r, operator, tc.method, tc.path, "{}")
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s status = %d, want 403 for operator", tc.method, tc.path, w.Code)
		}
	}
}

// -----------------------------------------------------------------------------
// GO-06 密码策略
// -----------------------------------------------------------------------------

func TestPasswordPolicy_RejectsTooShort(t *testing.T) {
	if err := validatePasswordPolicy("short12"); err == nil {
		t.Fatal("7-character password must be rejected")
	}
	if err := validatePasswordPolicy("12345678"); err != nil {
		t.Fatalf("8-character password must be accepted, got %v", err)
	}
	if err := validatePasswordPolicy(strings.Repeat("a", maxPasswordLength+1)); err == nil {
		t.Fatal("over-long password must be rejected")
	}
	if err := validatePasswordPolicy("        "); err == nil {
		t.Fatal("blank password must be rejected")
	}
}

func TestCreateUser_RejectsShortPassword(t *testing.T) {
	st := newContractStore(t)
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := gin.New()
	r.POST("/users", h.CreateUser)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"username":"shorty","password":"1234567"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for 7-character password", w.Code)
	}
}

func TestCreateUser_RejectsUnknownRole(t *testing.T) {
	st := newContractStore(t)
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := gin.New()
	r.POST("/users", h.CreateUser)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"username":"typo","password":"password-1","role":"Admin"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for unknown role", w.Code)
	}
}

func TestChangePassword_RejectsSameAsOld(t *testing.T) {
	st := newContractStore(t)
	st.users["user-1"] = &model.UserRecord{
		ID:           "user-1",
		Username:     "alice",
		PasswordHash: hashForTest(t, "same-password-1"),
		Role:         RoleAdmin,
		Status:       "active",
	}
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := gin.New()
	r.POST("/change-password", func(c *gin.Context) { c.Set("userID", "user-1"); c.Next() }, h.ChangePassword)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/change-password",
		strings.NewReader(`{"old_password":"same-password-1","new_password":"same-password-1"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 when new password equals old", w.Code)
	}
}

// -----------------------------------------------------------------------------
// GO-14/15 密钥与随机 ID 降级
// -----------------------------------------------------------------------------

func TestGetJWTSecret_PrefersConfigThenEnv(t *testing.T) {
	secret, err := getJWTSecret("configured-secret")
	if err != nil {
		t.Fatalf("getJWTSecret: %v", err)
	}
	if string(secret) != "configured-secret" {
		t.Fatalf("secret = %q, want configured value", secret)
	}

	t.Setenv(jwtSecretEnvKey, "env-secret")
	secret, err = getJWTSecret("")
	if err != nil {
		t.Fatalf("getJWTSecret(env): %v", err)
	}
	if string(secret) != "env-secret" {
		t.Fatalf("secret = %q, want env value", secret)
	}
}

func TestGetJWTSecret_RandomFallbackIsLongEnough(t *testing.T) {
	t.Setenv(jwtSecretEnvKey, "")
	secret, err := getJWTSecret("")
	if err != nil {
		t.Fatalf("getJWTSecret: %v", err)
	}
	if len(secret) < 32 {
		t.Fatalf("random fallback secret length = %d, want >= 32", len(secret))
	}
}

func TestGenerateID_NonEmptyAndUnique(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := generateID()
		if id == "" {
			t.Fatal("generateID must never return empty string")
		}
		if seen[id] {
			t.Fatalf("duplicate id generated: %s", id)
		}
		seen[id] = true
	}
	if len(generateTraceID()) != 16 {
		t.Fatalf("generateTraceID length = %d, want 16 hex chars", len(generateTraceID()))
	}
}
