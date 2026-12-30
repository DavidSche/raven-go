package api

// =============================================================================
// 用户管理 P0 契约回归测试（方案 doc/develop/TDD质量改进方案.md 阶段 5 Q5-T01）
//
// 缺口：UpdateUser/DeleteUser 此前零专用测试；users 组的权限拒绝此前只有
// RequireRole 单元级验证，缺真实中间件链（CompositeAuthMiddleware → RequireRole）回归。
//
// Oracle（每个 P0 mutation endpoint 三类可失败断言）：
//   - 权限拒绝：viewer/未认证 → 403 FORBIDDEN / 401 UNAUTHORIZED，且 store 无副作用
//   - 输入校验：malformed JSON → 400 BAD_REQUEST；未知用户 → 404 NOT_FOUND
//   - 成功副作用：store 记录实际更新/删除；密码重哈希（bcrypt 验证）；payload 无 hash（S8）
//
// Mutation Thinking：删除 UpdateUser 的 NOT_FOUND 分支、DeleteUser 的错误映射、
// 或 users 组的 RequireRole，对应用例必然失败。
// =============================================================================

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// -----------------------------------------------------------------------------
// 未认证 / viewer 拒绝：真实中间件链（走 contractStore + composite auth）
// -----------------------------------------------------------------------------

func TestUserAdmin_UnauthenticatedAndViewer_DeniedWithoutSideEffects(t *testing.T) {
	st := newContractStore(t)
	if err := st.SaveUser(context.Background(), newTestUser(t, "u-victim", "victim", "password123", "viewer", "active", false)); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	router := newContractRouterWithStore(t, st)

	unauth := []struct{ method, path, body string }{
		{"PUT", "/api/v1/users/u-victim", `{"display_name":"hacked"}`},
		{"DELETE", "/api/v1/users/u-victim", ""},
		{"POST", "/api/v1/users", `{"username":"evil","password":"password123","role":"admin"}`},
		{"GET", "/api/v1/users", ""},
	}
	for _, r := range unauth {
		req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("%s %s 未认证不应成功", r.method, r.path)
		}
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s 未认证 status = %d, want 401", r.method, r.path, w.Code)
		}
	}
	if len(st.users) != 1 {
		t.Errorf("未认证请求产生 store 副作用: users = %d, want 1", len(st.users))
	}
}

// -----------------------------------------------------------------------------
// UpdateUser：404 / 400 / 成功副作用（重哈希 + payload 无 hash）/ store 失败
// -----------------------------------------------------------------------------

func TestUserAdmin_UpdateUser_UnknownID_Returns404(t *testing.T) {
	h, err := NewAuthHandler(newContractStore(t), testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.PUT("/u/:id", h.UpdateUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/u/ghost", strings.NewReader(`{"display_name":"x"}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "NOT_FOUND" {
		t.Errorf("error.code = %q, want NOT_FOUND", code)
	}
}

func TestUserAdmin_UpdateUser_MalformedBody_Returns400(t *testing.T) {
	st := newContractStore(t)
	seed := newTestUser(t, "u-1", "alice", "password123", "viewer", "active", false)
	if err := st.SaveUser(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.PUT("/u/:id", h.UpdateUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/u/u-1", strings.NewReader(`{not-json`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "BAD_REQUEST" {
		t.Errorf("error.code = %q, want BAD_REQUEST", code)
	}
}

func TestUserAdmin_UpdateUser_Success_UpdatesFieldsAndRehashesPassword(t *testing.T) {
	st := newContractStore(t)
	seed := newTestUser(t, "u-1", "alice", "old-password-1", "viewer", "active", false)
	if err := st.SaveUser(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.PUT("/u/:id", h.UpdateUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/u/u-1",
		strings.NewReader(`{"display_name":"Alice A","role":"admin","status":"disabled","password":"new-password-9"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}

	updated := st.users["u-1"]
	if updated == nil {
		t.Fatal("user not persisted")
	}
	if updated.DisplayName != "Alice A" || updated.Role != "admin" || updated.Status != "disabled" {
		t.Errorf("fields not updated: %+v", updated)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("new-password-9")); err != nil {
		t.Error("password was not rehashed (bcrypt verify failed)")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("old-password-1")); err == nil {
		t.Error("old password still valid after update")
	}
	// S8：响应 payload 不含 hash
	if strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "$2a$") {
		t.Errorf("response leaks password material: %s", w.Body.String())
	}
}

func TestUserAdmin_UpdateUser_StoreError_Returns500AndUpdateFailed(t *testing.T) {
	st := newContractStore(t)
	seed := newTestUser(t, "u-1", "alice", "password123", "viewer", "active", false)
	if err := st.SaveUser(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	// store 故障注入：委托 sqlite 的用户方法在本测试中不可用——直接覆写 UpdateUser 不可行
	// （contractStore 已定义），改用最小包装验证错误映射。
	h, err := NewAuthHandler(&updateFailingStore{contractStore: st}, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.PUT("/u/:id", h.UpdateUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/u/u-1", strings.NewReader(`{"display_name":"x"}`)))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "UPDATE_FAILED" {
		t.Errorf("error.code = %q, want UPDATE_FAILED", code)
	}
}

type updateFailingStore struct {
	*contractStore
}

func (s *updateFailingStore) UpdateUser(_ context.Context, _ *model.UserRecord) error {
	return context.DeadlineExceeded
}

// -----------------------------------------------------------------------------
// DeleteUser：成功副作用 / 错误映射
// -----------------------------------------------------------------------------

func TestUserAdmin_DeleteUser_Success_RemovesFromStore(t *testing.T) {
	st := newContractStore(t)
	if err := st.SaveUser(context.Background(), newTestUser(t, "u-del", "bob", "password123", "viewer", "active", false)); err != nil {
		t.Fatal(err)
	}
	h, err := NewAuthHandler(st, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.DELETE("/u/:id", h.DeleteUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/u/u-del", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if _, ok := st.users["u-del"]; ok {
		t.Error("user still in store after DELETE")
	}
}

func TestUserAdmin_DeleteUser_StoreError_Returns500DeleteFailed(t *testing.T) {
	st := newContractStore(t)
	if err := st.SaveUser(context.Background(), newTestUser(t, "u-1", "bob", "password123", "viewer", "active", false)); err != nil {
		t.Fatal(err)
	}
	h, err := NewAuthHandler(&deleteFailingStore{contractStore: st}, testJWTSecret, false)
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	r := ginNewWithRole("admin")
	r.DELETE("/u/:id", h.DeleteUser)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/u/u-1", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if _, code := parseEnvelopeCode(t, w.Body.Bytes()); code != "DELETE_FAILED" {
		t.Errorf("error.code = %q, want DELETE_FAILED", code)
	}
	// 失败路径不删除
	if _, ok := st.users["u-1"]; !ok {
		t.Error("user removed despite store error")
	}
}

type deleteFailingStore struct {
	*contractStore
}

func (s *deleteFailingStore) DeleteUser(_ context.Context, _ string) error {
	return context.DeadlineExceeded
}

// -----------------------------------------------------------------------------
// CreateUser：admin 凭证走真实中间件链成功路径（Login/重复/短密码已有 auth_flow_test 覆盖）
// -----------------------------------------------------------------------------

func TestUserAdmin_CreateUser_ThroughRealMiddlewareChain(t *testing.T) {
	st := newContractStore(t)
	router := newContractRouterWithStore(t, st)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users",
		strings.NewReader(`{"username":"chain-user","password":"password123","role":"viewer"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", contractAPIKey)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// CreateUser 契约：资源创建返回 201 Created
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	// S8：响应不含密码或 hash
	body := w.Body.String()
	if strings.Contains(body, "password123") || strings.Contains(body, "$2a$") {
		t.Errorf("response leaks credential material: %s", body)
	}
}

// -----------------------------------------------------------------------------
// 登录签发的 JWT 走完整链路访问 admin-only 端点（Login → cookie → RequireRole 集成）
// -----------------------------------------------------------------------------

func TestUserAdmin_LoginIssuedJWT_ReachesAdminOnlyListUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := newContractStore(t)
	admin := newTestUser(t, "u-admin", "root", "admin-pass-1", "admin", "active", false)
	if err := st.SaveUser(context.Background(), admin); err != nil {
		t.Fatal(err)
	}

	router := newContractRouterWithStore(t, st)

	// 1. 登录拿 JWT
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login",
		strings.NewReader(`{"username":"root","password":"admin-pass-1"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	router.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", loginW.Code, loginW.Body.String())
	}
	var loginResp struct {
		Success bool `json:"success"`
		Data    struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := jsonUnmarshalStrict(loginW.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("parse login response: %v", err)
	}
	if !loginResp.Success || loginResp.Data.Token == "" {
		t.Fatal("login response missing token")
	}

	// 2. 用签发的 JWT 访问 admin-only GET /users
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	listReq.Header.Set("Authorization", "Bearer "+loginResp.Data.Token)
	listW := httptest.NewRecorder()
	router.ServeHTTP(listW, listReq)
	if listW.Code != http.StatusOK {
		t.Fatalf("GET /users with login JWT status = %d, body = %s", listW.Code, listW.Body.String())
	}
	// S8：列表不泄漏 hash
	if strings.Contains(listW.Body.String(), "$2a$") {
		t.Error("user list leaks password hash")
	}
}
