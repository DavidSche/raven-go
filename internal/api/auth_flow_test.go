package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// =============================================================================
// 认证流程契约回归测试（方案 doc/develop/TDD质量改进方案.md S2/S5/S8）
//
// Oracle：除状态码与 error.code 外，还断言关键副作用——
//   - store 副作用（last_login 更新、用户保存、PasswordChangeRequired 清除）
//   - JWT claims（sub/role/scope）与 httpOnly cookie 签发
//   - 密码哈希状态（bcrypt 验证新旧密码）
//   - 响应信封不泄漏密码哈希（S8）
//
// Mutation Thinking：删除 scope 注入、标记清除、防枚举分支时，对应用例必然失败。
// =============================================================================

// -----------------------------------------------------------------------------
// fake store：只实现认证流程触达的方法；系统配置方法不应被认证流程调用
// -----------------------------------------------------------------------------

type fakeAuthStore struct {
	storeAdapter // nil；系统配置方法不被认证流程触达，误调用即 panic 暴露问题

	users            map[string]*model.UserRecord // by ID
	lastLoginPatched int
	updateCount      int
}

func newFakeAuthStore(users ...*model.UserRecord) *fakeAuthStore {
	s := &fakeAuthStore{users: make(map[string]*model.UserRecord)}
	for _, u := range users {
		s.users[u.ID] = u
	}
	return s
}

func (s *fakeAuthStore) SaveUser(_ context.Context, u *model.UserRecord) error {
	s.users[u.ID] = u
	return nil
}

func (s *fakeAuthStore) GetUser(_ context.Context, id string) (*model.UserRecord, error) {
	u, ok := s.users[id]
	if !ok {
		return nil, fmt.Errorf("user not found: %s", id)
	}
	return u, nil
}

func (s *fakeAuthStore) GetUserByUsername(_ context.Context, username string) (*model.UserRecord, error) {
	// 语义对齐 Login：未知用户返回 (nil, nil) → 401 分支
	for _, u := range s.users {
		if u.Username == username {
			return u, nil
		}
	}
	return nil, nil
}

func (s *fakeAuthStore) UpdateUser(_ context.Context, u *model.UserRecord) error {
	s.users[u.ID] = u
	s.updateCount++
	return nil
}

func (s *fakeAuthStore) PatchUserLastLogin(_ context.Context, _ string) error {
	s.lastLoginPatched++
	return nil
}

// -----------------------------------------------------------------------------
// 测试辅助
// -----------------------------------------------------------------------------

func hashForTest(t *testing.T, pwd string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password failed: %v", err)
	}
	return string(h)
}

func newTestUser(t *testing.T, id, username, password, role, status string, mustChange bool) *model.UserRecord {
	t.Helper()
	return &model.UserRecord{
		ID:                     id,
		Username:               username,
		PasswordHash:           hashForTest(t, password),
		Role:                   role,
		Status:                 status,
		PasswordChangeRequired: mustChange,
	}
}

// newAuthFlowRouter 组装真实 AuthHandler 路由。
// authedUserID 为空时 change-password 无身份注入（用于未认证 401 用例）。
func newAuthFlowRouter(t *testing.T, s *fakeAuthStore, authedUserID string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h, err := NewAuthHandler(s, testJWTSecret)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}

	r := gin.New()
	r.POST("/api/v1/auth/login", h.Login)
	r.POST("/api/v1/users", h.CreateUser)
	if authedUserID != "" {
		r.POST("/api/v1/auth/change-password",
			func(c *gin.Context) { c.Set("userID", authedUserID); c.Next() },
			h.ChangePassword)
	} else {
		r.POST("/api/v1/auth/change-password", h.ChangePassword)
	}
	return r
}

func postJSON(r *gin.Engine, path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func getWithQuery(r *gin.Engine, path, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path+query, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeAPIResponse(t *testing.T, w *httptest.ResponseRecorder) APIResponse {
	t.Helper()
	var resp APIResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal envelope failed: %v\nbody: %s", err, w.Body.String())
	}
	return resp
}

func decodeLoginData(t *testing.T, resp APIResponse) LoginResponse {
	t.Helper()
	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal data failed: %v", err)
	}
	var lr LoginResponse
	if err := json.Unmarshal(raw, &lr); err != nil {
		t.Fatalf("unmarshal LoginResponse failed: %v\ndata: %s", err, raw)
	}
	return lr
}

func parseTokenClaims(t *testing.T, tokenString string) jwt.MapClaims {
	t.Helper()
	token, err := jwt.Parse(tokenString, func(tk *jwt.Token) (interface{}, error) {
		if _, ok := tk.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", tk.Header["alg"])
		}
		return []byte(testJWTSecret), nil
	})
	if err != nil || !token.Valid {
		t.Fatalf("token invalid: %v", err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims type = %T, want jwt.MapClaims", token.Claims)
	}
	return claims
}

func findCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, ck := range w.Result().Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

// -----------------------------------------------------------------------------
// Login 契约
// -----------------------------------------------------------------------------

func TestLogin_Success_ReturnsTokenCookieAndPatchesLastLogin(t *testing.T) {
	alice := newTestUser(t, "user-1", "alice", "correct-password", "admin", "active", false)
	s := newFakeAuthStore(alice)
	r := newAuthFlowRouter(t, s, "")

	w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "correct-password"})

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", w.Code, w.Body.String())
	}
	resp := decodeAPIResponse(t, w)
	if !resp.Success {
		t.Fatal("success should be true")
	}
	lr := decodeLoginData(t, resp)
	if lr.Token == "" {
		t.Fatal("token must be returned for CLI/SDK usage")
	}
	if lr.User.Username != "alice" || lr.User.Role != "admin" {
		t.Fatalf("user payload = %+v, want alice/admin", lr.User)
	}

	// token claims：sub/role 正确，无 scope 限制
	claims := parseTokenClaims(t, lr.Token)
	if claims["sub"] != "user-1" || claims["role"] != "admin" {
		t.Fatalf("claims = %v, want sub=user-1 role=admin", claims)
	}
	if _, hasScope := claims["scope"]; hasScope {
		t.Fatal("normal login token must not carry scope claim")
	}

	// M24 副作用：httpOnly cookie 签发
	ck := findCookie(w, "raven_jwt_token")
	if ck == nil {
		t.Fatal("login must set raven_jwt_token cookie")
	}
	if !ck.HttpOnly {
		t.Fatal("session cookie must be httpOnly")
	}
	if ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie SameSite = %v, want Lax", ck.SameSite)
	}

	// store 副作用：last_login 更新
	if s.lastLoginPatched != 1 {
		t.Fatalf("lastLoginPatched = %d, want 1", s.lastLoginPatched)
	}
}

func TestLogin_WrongPassword_Returns401WithoutCookie(t *testing.T) {
	alice := &model.UserRecord{
		ID:           "user-1",
		Username:     "alice",
		PasswordHash: hashForTest(t, "correct-password"),
		Role:         "admin",
		Status:       "active",
	}
	s := newFakeAuthStore(alice)
	r := newAuthFlowRouter(t, s, "")

	w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "wrong-password"})

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q, want UNAUTHORIZED", code)
	}
	if findCookie(w, "raven_jwt_token") != nil {
		t.Fatal("failed login must not set session cookie")
	}
	if s.lastLoginPatched != 0 {
		t.Fatal("failed login must not patch last login")
	}
}

func TestLogout_ClearsSessionCookieWithSameSiteLax(t *testing.T) {
	alice := newTestUser(t, "user-1", "alice", "correct-password", "admin", "active", false)
	s := newFakeAuthStore(alice)
	h, err := NewAuthHandler(s, testJWTSecret)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := gin.New()
	r.POST("/api/v1/auth/logout", h.Logout)

	w := postJSON(r, "/api/v1/auth/logout", gin.H{})
	ck := findCookie(w, "raven_jwt_token")
	if ck == nil {
		t.Fatal("logout must clear the session cookie")
	}
	if ck.MaxAge >= 0 {
		t.Fatalf("logout cookie MaxAge = %d, want negative", ck.MaxAge)
	}
	if ck.SameSite != http.SameSiteLaxMode {
		t.Fatalf("logout cookie SameSite = %v, want Lax", ck.SameSite)
	}
}

func TestLogin_UnknownUser_SameGenericErrorAsWrongPassword(t *testing.T) {
	alice := &model.UserRecord{
		ID:           "user-1",
		Username:     "alice",
		PasswordHash: hashForTest(t, "correct-password"),
		Role:         "admin",
		Status:       "active",
	}
	s := newFakeAuthStore(alice)
	r := newAuthFlowRouter(t, s, "")

	// 未知用户与错误密码必须返回一致的通用消息（防用户枚举）
	wUnknown := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "nobody", Password: "whatever"})
	wWrongPwd := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "wrong"})

	for name, w := range map[string]*httptest.ResponseRecorder{"unknown_user": wUnknown, "wrong_password": wWrongPwd} {
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", name, w.Code)
		}
		if !strings.Contains(w.Body.String(), "invalid username or password") {
			t.Fatalf("%s: must return generic message, got %s", name, w.Body.String())
		}
	}
}

func TestLogin_DisabledAccount_Returns403(t *testing.T) {
	bob := &model.UserRecord{
		ID:           "user-2",
		Username:     "bob",
		PasswordHash: hashForTest(t, "correct-password"),
		Role:         "admin",
		Status:       "disabled",
	}
	r := newAuthFlowRouter(t, newFakeAuthStore(bob), "")

	w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "bob", Password: "correct-password"})

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (disabled account)", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "FORBIDDEN" {
		t.Fatalf("error.code = %q, want FORBIDDEN", code)
	}
}

func TestLogin_PasswordChangeRequired_Returns403WithScopedToken(t *testing.T) {
	carol := &model.UserRecord{
		ID:                     "user-3",
		Username:               "carol",
		PasswordHash:           hashForTest(t, "default-password"),
		Role:                   "viewer",
		Status:                 "active",
		PasswordChangeRequired: true,
	}
	s := newFakeAuthStore(carol)
	r := newAuthFlowRouter(t, s, "")

	w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "carol", Password: "default-password"})

	// P0-3/S5：认证通过但强制改密 → 403 PASSWORD_EXPIRED + 受限 token
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (password change required)", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "PASSWORD_EXPIRED" {
		t.Fatalf("error.code = %q, want PASSWORD_EXPIRED", code)
	}

	lr := decodeLoginData(t, decodeAPIResponse(t, w))
	if lr.Token == "" {
		t.Fatal("scoped token must still be issued (client can reach change-password)")
	}
	claims := parseTokenClaims(t, lr.Token)
	if claims["scope"] != "password_change" {
		t.Fatalf("scope claim = %v, want password_change", claims["scope"])
	}
	if claims["sub"] != "user-3" {
		t.Fatalf("sub = %v, want user-3", claims["sub"])
	}

	// 副作用：cookie 签发 + last_login 更新均照常
	if findCookie(w, "raven_jwt_token") == nil {
		t.Fatal("scoped login must still set session cookie")
	}
	if s.lastLoginPatched != 1 {
		t.Fatalf("lastLoginPatched = %d, want 1", s.lastLoginPatched)
	}
}

func TestLogin_MalformedBody_Returns400(t *testing.T) {
	r := newAuthFlowRouter(t, newFakeAuthStore(), "")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader("{invalid json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "BAD_REQUEST" {
		t.Fatalf("error.code = %q, want BAD_REQUEST", code)
	}
}

func TestLogin_FailedAttempts_AreRateLimited(t *testing.T) {
	alice := newTestUser(t, "user-1", "alice", "correct-password", "admin", "active", false)
	r := newAuthFlowRouter(t, newFakeAuthStore(alice), "")

	for attempt := 1; attempt <= 5; attempt++ {
		w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "wrong-password"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d: status = %d, want 401", attempt, w.Code)
		}
	}

	blocked := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "correct-password"})
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked status = %d, want 429\nbody: %s", blocked.Code, blocked.Body.String())
	}
	_, code := parseEnvelopeCode(t, blocked.Body.Bytes())
	if code != "TOO_MANY_ATTEMPTS" {
		t.Fatalf("error.code = %q, want TOO_MANY_ATTEMPTS", code)
	}
	if retryAfter := blocked.Header().Get("Retry-After"); retryAfter == "" {
		t.Fatal("blocked login must return Retry-After")
	}
	if findCookie(blocked, "raven_jwt_token") != nil {
		t.Fatal("blocked login must not set session cookie")
	}
}

func TestLogin_Success_ResetsFailedAttempts(t *testing.T) {
	alice := newTestUser(t, "user-1", "alice", "correct-password", "admin", "active", false)
	r := newAuthFlowRouter(t, newFakeAuthStore(alice), "")

	for attempt := 1; attempt <= 4; attempt++ {
		w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "wrong-password"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d: status = %d, want 401", attempt, w.Code)
		}
	}

	success := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "correct-password"})
	if success.Code != http.StatusOK {
		t.Fatalf("successful login status = %d, want 200", success.Code)
	}

	for attempt := 1; attempt <= 5; attempt++ {
		w := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "wrong-password"})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("post-reset failed attempt %d: status = %d, want 401", attempt, w.Code)
		}
	}

	blocked := postJSON(r, "/api/v1/auth/login", LoginRequest{Username: "alice", Password: "correct-password"})
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("post-reset blocked status = %d, want 429", blocked.Code)
	}
}

// -----------------------------------------------------------------------------
// CreateUser 契约
// -----------------------------------------------------------------------------

func TestCreateUser_Success_DefaultsToViewerAndNeverLeaksHash(t *testing.T) {
	s := newFakeAuthStore()
	r := newAuthFlowRouter(t, s, "")

	w := postJSON(r, "/api/v1/users", CreateUserRequest{Username: "dave", Password: "secret123"})

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201\nbody: %s", w.Code, w.Body.String())
	}
	resp := decodeAPIResponse(t, w)
	raw, _ := json.Marshal(resp.Data)
	var payload UserPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal UserPayload failed: %v", err)
	}
	if !strings.HasPrefix(payload.ID, "user_") {
		t.Fatalf("id = %q, want user_ prefix", payload.ID)
	}
	if payload.Role != "viewer" {
		t.Fatalf("default role = %q, want viewer", payload.Role)
	}

	// S8：响应体不得包含密码哈希
	if strings.Contains(w.Body.String(), "password_hash") || strings.Contains(w.Body.String(), "secret123") {
		t.Fatal("response must not contain password hash or plaintext password")
	}

	// store 副作用：用户已保存且密码已哈希
	saved := s.users[payload.ID]
	if saved == nil {
		t.Fatal("user must be persisted")
	}
	if saved.PasswordHash == "secret123" {
		t.Fatal("password must be hashed before persistence")
	}
	if bcrypt.CompareHashAndPassword([]byte(saved.PasswordHash), []byte("secret123")) != nil {
		t.Fatal("stored hash must verify against the original password")
	}
}

func TestCreateUser_DuplicateUsername_Returns409(t *testing.T) {
	existing := &model.UserRecord{
		ID:           "user-1",
		Username:     "dave",
		PasswordHash: hashForTest(t, "secret123"),
		Role:         "viewer",
		Status:       "active",
	}
	r := newAuthFlowRouter(t, newFakeAuthStore(existing), "")

	w := postJSON(r, "/api/v1/users", CreateUserRequest{Username: "dave", Password: "another123"})

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "CONFLICT" {
		t.Fatalf("error.code = %q, want CONFLICT", code)
	}
}

func TestCreateUser_ShortPassword_Returns400(t *testing.T) {
	r := newAuthFlowRouter(t, newFakeAuthStore(), "")

	w := postJSON(r, "/api/v1/users", CreateUserRequest{Username: "dave", Password: "12345"})

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (binding min=6)", w.Code)
	}
}

// -----------------------------------------------------------------------------
// ChangePassword 契约
// -----------------------------------------------------------------------------

func TestChangePassword_Success_ClearsScopeFlagAndReissuesToken(t *testing.T) {
	carol := &model.UserRecord{
		ID:                     "user-3",
		Username:               "carol",
		PasswordHash:           hashForTest(t, "old-password"),
		Role:                   "viewer",
		Status:                 "active",
		PasswordChangeRequired: true,
	}
	s := newFakeAuthStore(carol)
	r := newAuthFlowRouter(t, s, "user-3")

	w := postJSON(r, "/api/v1/auth/change-password", ChangePasswordRequest{
		OldPassword: "old-password",
		NewPassword: "brand-new-password",
	})

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\nbody: %s", w.Code, w.Body.String())
	}

	// 新 token 不再携带 scope 限制
	lr := decodeLoginData(t, decodeAPIResponse(t, w))
	claims := parseTokenClaims(t, lr.Token)
	if _, hasScope := claims["scope"]; hasScope {
		t.Fatal("reissued token must not carry password_change scope")
	}

	// store 副作用：标记清除 + 密码轮换
	updated := s.users["user-3"]
	if updated.PasswordChangeRequired {
		t.Fatal("PasswordChangeRequired must be cleared after successful change")
	}
	if s.updateCount != 1 {
		t.Fatalf("updateCount = %d, want 1", s.updateCount)
	}
	if bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("brand-new-password")) != nil {
		t.Fatal("stored hash must verify against the new password")
	}
	if bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("old-password")) == nil {
		t.Fatal("old password must no longer verify")
	}

	// cookie 已轮换
	if findCookie(w, "raven_jwt_token") == nil {
		t.Fatal("change-password must refresh the session cookie")
	}
}

func TestChangePassword_WrongOldPassword_Returns400AndKeepsHash(t *testing.T) {
	carol := &model.UserRecord{
		ID:           "user-3",
		Username:     "carol",
		PasswordHash: hashForTest(t, "old-password"),
		Role:         "viewer",
		Status:       "active",
	}
	s := newFakeAuthStore(carol)
	r := newAuthFlowRouter(t, s, "user-3")

	w := postJSON(r, "/api/v1/auth/change-password", ChangePasswordRequest{
		OldPassword: "wrong-old-password",
		NewPassword: "brand-new-password",
	})

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "BAD_REQUEST" {
		t.Fatalf("error.code = %q, want BAD_REQUEST", code)
	}

	// 副作用：密码未变、标记未清除
	updated := s.users["user-3"]
	if bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("old-password")) != nil {
		t.Fatal("password must remain unchanged on failed verification")
	}
	if s.updateCount != 0 {
		t.Fatal("UpdateUser must not be called on failed verification")
	}
}

func TestChangePassword_Unauthenticated_Returns401(t *testing.T) {
	r := newAuthFlowRouter(t, newFakeAuthStore(), "")

	w := postJSON(r, "/api/v1/auth/change-password", ChangePasswordRequest{
		OldPassword: "old-password",
		NewPassword: "brand-new-password",
	})

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	_, code := parseEnvelopeCode(t, w.Body.Bytes())
	if code != "UNAUTHORIZED" {
		t.Fatalf("error.code = %q, want UNAUTHORIZED", code)
	}
}

// -----------------------------------------------------------------------------
// RequireRole 契约（S2 角色授权）
// -----------------------------------------------------------------------------

func TestRequireRole(t *testing.T) {
	gin.SetMode(gin.TestMode)

	buildRouter := func(t *testing.T, setRole bool, role string) (*gin.Engine, *bool) {
		t.Helper()
		hit := new(bool)
		authHandler, err := NewAuthHandler(nil, testJWTSecret)
		if err != nil {
			t.Fatalf("NewAuthHandler: %v", err)
		}
		r := gin.New()
		r.GET("/admin-only",
			func(c *gin.Context) {
				if setRole {
					c.Set("userRole", role)
				}
				c.Next()
			},
			authHandler.RequireRole("admin"),
			func(c *gin.Context) {
				*hit = true
				c.JSON(http.StatusOK, gin.H{"ok": true})
			},
		)
		return r, hit
	}

	t.Run("admin role is allowed", func(t *testing.T) {
		r, hit := buildRouter(t, true, "admin")
		w := getWithQuery(r, "/admin-only", "")
		if w.Code != http.StatusOK || !*hit {
			t.Fatalf("status = %d hit = %v, want 200/true", w.Code, *hit)
		}
	})

	t.Run("viewer role is forbidden", func(t *testing.T) {
		r, hit := buildRouter(t, true, "viewer")
		w := getWithQuery(r, "/admin-only", "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", w.Code)
		}
		_, code := parseEnvelopeCode(t, w.Body.Bytes())
		if code != "FORBIDDEN" {
			t.Fatalf("error.code = %q, want FORBIDDEN", code)
		}
		if *hit {
			t.Fatal("handler must not run for insufficient role")
		}
	})

	t.Run("missing role is forbidden", func(t *testing.T) {
		r, hit := buildRouter(t, false, "")
		w := getWithQuery(r, "/admin-only", "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", w.Code)
		}
		if *hit {
			t.Fatal("handler must not run when userRole is absent")
		}
	})
}
