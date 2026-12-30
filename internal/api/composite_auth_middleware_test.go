package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"github.com/DavidSche/raven-go/internal/config"
)

// =============================================================================
// CompositeAuthMiddleware 安全回归测试（方案 doc/develop/TDD质量改进方案.md S1-S6）
//
// Oracle 维度（每个用例断言）：
//   - 状态码 + error.code（信封契约 success/data/error{code,message}）
//   - gin context 注入的身份键（userID/userRole/userName/passwordChangeScope）
//   - 后续 handler 是否被执行（c.Next 语义）
//
// Mutation Thinking：删除任一安全判断（签名校验/WS 升级检查/scope 限制/
// 匿名开关）时，对应用例必然失败。
// =============================================================================

const testJWTSecret = "test-jwt-secret-for-composite-auth"

// newAuthMiddleware 构造被测中间件。
func newAuthMiddleware(t *testing.T, cfg *config.Config) gin.HandlerFunc {
	t.Helper()
	cfg.Server.JWTSecret = testJWTSecret
	if cfg.Server.AuthKeys == nil {
		cfg.Server.AuthKeys = []string{"valid-api-key"}
	}
	authHandler, err := NewAuthHandler(nil, cfg.Server.JWTSecret)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	return CompositeAuthMiddleware(cfg, authHandler)
}

// newAuthTestRouter 挂载中间件 + 探针 endpoint，探针记录身份注入结果。
func newAuthTestRouter(t *testing.T, cfg *config.Config) (*gin.Engine, *authProbe) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	probe := &authProbe{}
	r := gin.New()
	r.Use(newAuthMiddleware(t, cfg))
	r.GET("/probe", func(c *gin.Context) {
		probe.record(c)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.POST("/probe", func(c *gin.Context) {
		probe.record(c)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r, probe
}

// authProbe 记录认证通过后 gin context 中的身份键。
type authProbe struct {
	hit                 bool
	hasUserID, hasRole  bool
	userID, userRole    string
	userName            string
	passwordChangeScope bool
}

func (p *authProbe) record(c *gin.Context) {
	p.hit = true
	id, ok := c.Get("userID")
	p.hasUserID = ok
	p.userID, _ = id.(string)
	role, ok := c.Get("userRole")
	p.hasRole = ok
	p.userRole, _ = role.(string)
	if name, exists := c.Get("userName"); exists {
		p.userName, _ = name.(string)
	}
	if scope, exists := c.Get("passwordChangeScope"); exists {
		p.passwordChangeScope, _ = scope.(bool)
	}
}

// signTestJWT 用测试密钥签发 token。
func signTestJWT(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("sign jwt failed: %v", err)
	}
	return signed
}

func validClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"sub":  "user-1",
		"role": "admin",
		"name": "alice",
		"exp":  time.Now().Add(time.Hour).Unix(),
		"iat":  time.Now().Unix(),
	}
}

// parseEnvelope 解析统一响应信封中的 error.code。
func parseEnvelopeCode(t *testing.T, body []byte) (success bool, code string) {
	t.Helper()
	var resp APIResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal envelope failed: %v\nbody: %s", err, body)
	}
	if resp.Error != nil {
		return resp.Success, resp.Error.Code
	}
	return resp.Success, ""
}

func doGet(r *gin.Engine, headers map[string]string, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/probe"+query, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// -----------------------------------------------------------------------------
// S1: 无有效凭证 → 401 UNAUTHORIZED，不降级匿名
// -----------------------------------------------------------------------------

func TestCompositeAuth_NoCredentials_Returns401AndBlocksHandler(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, nil, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	success, code := parseEnvelopeCode(t, w.Body.Bytes())
	if success || code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q (success=%v), want UNAUTHORIZED", code, success)
	}
	if probe.hit {
		t.Fatal("handler must not run when authentication fails")
	}
}

func TestCompositeAuth_InvalidBearerToken_Returns401WithoutFallback(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	// 错误签名 token：显式提供了 Bearer → 必须直接 401，不得降级到 cookie/anonymous
	w := doGet(r, map[string]string{"Authorization": "Bearer " + strings.Repeat("x", 32)}, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (invalid Bearer must not fall back)", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q, want UNAUTHORIZED", code)
	}
	if probe.hit {
		t.Fatal("handler must not run for invalid Bearer token")
	}
}

func TestCompositeAuth_TamperedSignature_Returns401(t *testing.T) {
	r, _ := newAuthTestRouter(t, &config.Config{})

	// 有效 claims + 错误密钥签名 → 401
	foreign := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims())
	signed, err := foreign.SignedString([]byte("wrong-secret"))
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	w := doGet(r, map[string]string{"Authorization": "Bearer " + signed}, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (signature must be verified)", w.Code)
	}
}

func TestCompositeAuth_ExpiredToken_Returns401(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	expired := validClaims()
	expired["exp"] = time.Now().Add(-time.Hour).Unix()
	w := doGet(r, map[string]string{"Authorization": "Bearer " + signTestJWT(t, expired)}, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (expired token)", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run for expired token")
	}
}

func TestCompositeAuth_UnexpectedSigningMethod_Rejected(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	// none/RS256 等非 HMAC 签名方法必须被拒绝（alg 混淆攻击面）
	token := jwt.NewWithClaims(jwt.SigningMethodNone, validClaims())
	signed, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none failed: %v", err)
	}
	w := doGet(r, map[string]string{"Authorization": "Bearer " + signed}, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (non-HMAC alg must be rejected)", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run for non-HMAC token")
	}
}

// -----------------------------------------------------------------------------
// 有效 JWT（Bearer / cookie）→ 身份注入 + handler 执行
// -----------------------------------------------------------------------------

func TestCompositeAuth_ValidBearerToken_InjectsIdentityAndContinues(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, map[string]string{"Authorization": "Bearer " + signTestJWT(t, validClaims())}, "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !probe.hit {
		t.Fatal("handler must run for valid token")
	}
	if !probe.hasUserID || probe.userID != "user-1" {
		t.Fatalf("userID = %v, want user-1", probe.userID)
	}
	if !probe.hasRole || probe.userRole != "admin" {
		t.Fatalf("userRole = %v, want admin", probe.userRole)
	}
	if probe.userName != "alice" {
		t.Fatalf("userName = %q, want alice", probe.userName)
	}
}

func TestCompositeAuth_ValidCookieToken_Authenticates(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	// 通过 cookie 传递 token（无 Authorization 头分支）
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.AddCookie(&http.Cookie{Name: "raven_jwt_token", Value: signTestJWT(t, validClaims())})
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (valid cookie should authenticate)", w.Code)
	}
	if !probe.hit || !probe.hasUserID || probe.userID != "user-1" {
		t.Fatalf("cookie auth failed: hit=%v userID=%v", probe.hit, probe.userID)
	}
}

// -----------------------------------------------------------------------------
// API-Key → admin 身份（S2 角色语义）
// -----------------------------------------------------------------------------

func TestCompositeAuth_ValidAPIKey_GrantsAdminRole(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, map[string]string{"X-API-Key": "valid-api-key"}, "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !probe.hasUserID || probe.userID != "api_key" {
		t.Fatalf("userID = %v, want api_key", probe.userID)
	}
	if !probe.hasRole || probe.userRole != "admin" {
		t.Fatalf("API key must map to admin role, got %v", probe.userRole)
	}
}

func TestCompositeAuth_InvalidAPIKey_FallsThroughTo401(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, map[string]string{"X-API-Key": "wrong-key"}, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run for invalid API key")
	}
}

// -----------------------------------------------------------------------------
// S3: ?token= 仅允许 WebSocket 升级（M30）
// -----------------------------------------------------------------------------

func TestCompositeAuth_TokenQueryOnPlainHTTP_Rejected(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	// 普通 HTTP 请求带 ?token= → 401（防止 token 泄露到访问日志/浏览器历史）
	w := doGet(r, nil, "?token="+signTestJWT(t, validClaims()))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (token query param is WS-only)", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q, want UNAUTHORIZED", code)
	}
	if probe.hit {
		t.Fatal("handler must not run for token query on plain HTTP")
	}
}

func TestCompositeAuth_TokenQueryOnWebSocketUpgrade_Authenticates(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, map[string]string{"Upgrade": "websocket"}, "?token="+signTestJWT(t, validClaims()))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (WS upgrade may use ?token=)", w.Code)
	}
	if !probe.hit || !probe.hasUserID || probe.userID != "user-1" {
		t.Fatalf("WS token auth failed: hit=%v userID=%v", probe.hit, probe.userID)
	}
}

func TestCompositeAuth_TokenQueryOnWebSocketUpgrade_InvalidTokenRejected(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, map[string]string{"Upgrade": "websocket"}, "?token=tampered-token")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (invalid WS token)", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run for invalid WS token")
	}
}

// -----------------------------------------------------------------------------
// S4: scope=password_change token 只能访问 change-password（P0-3）
// -----------------------------------------------------------------------------

func newScopeRouter(t *testing.T) (*gin.Engine, *authProbe) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	probe := &authProbe{}
	r := gin.New()
	r.Use(newAuthMiddleware(t, &config.Config{}))
	// change-password 路径（受限 token 唯一允许的路径）
	r.POST("/api/v1/auth/change-password", func(c *gin.Context) {
		probe.record(c)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	// 任意其他受保护路径
	r.GET("/api/v1/scenarios", func(c *gin.Context) {
		probe.record(c)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r, probe
}

func scopedClaims() jwt.MapClaims {
	claims := validClaims()
	claims["scope"] = "password_change"
	return claims
}

func TestCompositeAuth_PasswordChangeScope_BlockedOnOtherEndpoints(t *testing.T) {
	r, probe := newScopeRouter(t)

	w := doGet(r, map[string]string{"Authorization": "Bearer " + signTestJWT(t, scopedClaims())}, "")

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	success, code := parseEnvelopeCode(t, w.Body.Bytes())
	if success || code != "PASSWORD_EXPIRED" {
		t.Fatalf("error.code = %q, want PASSWORD_EXPIRED", code)
	}
	if probe.hit {
		t.Fatal("handler must not run for scope-restricted token on non-change-password endpoint")
	}
}

func TestCompositeAuth_PasswordChangeScope_AllowedOnChangePassword(t *testing.T) {
	r, probe := newScopeRouter(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/change-password", nil)
	req.Header.Set("Authorization", "Bearer "+signTestJWT(t, scopedClaims()))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !probe.hit || !probe.passwordChangeScope {
		t.Fatalf("change-password must run with scope flag, hit=%v scope=%v", probe.hit, probe.passwordChangeScope)
	}
}

// -----------------------------------------------------------------------------
// S6: 匿名访问必须显式开启，开启后角色固定 viewer
// -----------------------------------------------------------------------------

func TestCompositeAuth_AnonymousDisabledByDefault_Returns401(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	w := doGet(r, nil, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (anonymous must be opt-in)", w.Code)
	}
	if probe.hit {
		t.Fatal("handler must not run when anonymous disabled")
	}
}

func TestCompositeAuth_AnonymousEnabled_GrantsViewerRoleOnly(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{Server: config.ServerConfig{AllowAnonymous: true}})

	w := doGet(r, nil, "")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !probe.hit {
		t.Fatal("handler must run when anonymous enabled")
	}
	if probe.userID != "anonymous" {
		t.Fatalf("userID = %v, want anonymous", probe.userID)
	}
	if !probe.hasRole || probe.userRole != "viewer" {
		t.Fatalf("anonymous must be viewer role, got %v (never admin)", probe.userRole)
	}
}
