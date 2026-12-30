package api

// auth_sources_matrix_test.go — GO-07 回归测试。
//
// Bearer / Cookie / WebSocket ?token= 三个入口共用 parseAndApplyClaims，
// 这里用同一张表把三种来源 × {有效、过期、签名错误、password_change scope}
// 全部跑一遍：任何入口新增/遗漏限制都会让对应行失败，避免三份复制逻辑再次漂移。

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/DavidSche/raven-go/internal/config"
)

type authSource int

const (
	sourceBearer authSource = iota
	sourceCookie
	sourceWSToken
)

func (s authSource) String() string {
	switch s {
	case sourceBearer:
		return "bearer"
	case sourceCookie:
		return "cookie"
	case sourceWSToken:
		return "ws_token"
	default:
		return "unknown"
	}
}

// apply 把 token 放到该来源对应的位置（其他来源保持为空）。
func (s authSource) apply(req *http.Request, token string) {
	switch s {
	case sourceBearer:
		req.Header.Set("Authorization", "Bearer "+token)
	case sourceCookie:
		req.AddCookie(&http.Cookie{Name: jwtCookieName, Value: token})
	case sourceWSToken:
		q := req.URL.Query()
		q.Set("token", token)
		req.URL.RawQuery = q.Encode()
		req.Header.Set("Upgrade", "websocket")
	}
}

func TestCompositeAuth_SourceMatrix_SharedClaimPath(t *testing.T) {
	expired := validClaims()
	expired["exp"] = time.Now().Add(-time.Hour).Unix()

	passwordScope := validClaims()
	passwordScope["scope"] = "password_change"

	unknownRole := validClaims()
	unknownRole["role"] = "superuser" // 拼写/未知角色不得被当作高权限

	noSubject := validClaims()
	delete(noSubject, "sub")

	cases := []struct {
		name        string
		claims      jwt.MapClaims
		tamper      bool // 用另一个密钥签名，模拟签名错误
		wantStatus  int
		wantRole    string
		wantScopeOK bool
	}{
		{name: "valid", claims: validClaims(), wantStatus: http.StatusOK, wantRole: RoleAdmin},
		{name: "expired", claims: expired, wantStatus: http.StatusUnauthorized},
		{name: "tampered_signature", claims: validClaims(), tamper: true, wantStatus: http.StatusUnauthorized},
		// scope=password_change 的 token 只能访问改密端点，探针端点必须 403
		{name: "password_change_scope_blocked", claims: passwordScope, wantStatus: http.StatusForbidden, wantRole: RoleAdmin, wantScopeOK: true},
		{name: "missing_subject", claims: noSubject, wantStatus: http.StatusUnauthorized},
	}

	sources := []authSource{sourceBearer, sourceCookie, sourceWSToken}

	for _, tc := range cases {
		for _, src := range sources {
			t.Run(tc.name+"/"+src.String(), func(t *testing.T) {
				r, probe := newAuthTestRouter(t, &config.Config{})

				token := signTestJWT(t, tc.claims)
				if tc.tamper {
					other, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.claims).SignedString([]byte("wrong-secret"))
					if err != nil {
						t.Fatalf("sign with wrong secret: %v", err)
					}
					token = other
				}

				req := httptest.NewRequest(http.MethodGet, "/probe", nil)
				src.apply(req, token)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)

				if w.Code != tc.wantStatus {
					t.Fatalf("status = %d, want %d (source=%s)", w.Code, tc.wantStatus, src)
				}
				if tc.wantStatus != http.StatusOK {
					// scope 受限 token 允许进入上下文但不允许执行 handler（403）
					if tc.wantScopeOK && probe.hit {
						t.Fatal("password_change scope token must not reach non-password handlers")
					}
					if !tc.wantScopeOK && probe.hit {
						t.Fatal("rejected credentials must not reach the handler")
					}
					return
				}
				if !probe.hit || probe.userID != "user-1" {
					t.Fatalf("identity not applied: hit=%v userID=%q", probe.hit, probe.userID)
				}
				if probe.userRole != tc.wantRole {
					t.Fatalf("role = %q, want %q", probe.userRole, tc.wantRole)
				}
				if probe.passwordChangeScope != tc.wantScopeOK {
					t.Fatalf("passwordChangeScope = %v, want %v", probe.passwordChangeScope, tc.wantScopeOK)
				}
			})
		}
	}

	// 未知角色：三入口都必须落到 401（fail-closed），而不是带着未知角色放行
	for _, src := range sources {
		t.Run("unknown_role/"+src.String(), func(t *testing.T) {
			r, probe := newAuthTestRouter(t, &config.Config{})
			req := httptest.NewRequest(http.MethodGet, "/probe", nil)
			src.apply(req, signTestJWT(t, unknownRole))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if probe.hit {
				t.Fatalf("unknown role must not authenticate (source=%s)", src)
			}
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 401/403 for unknown role (source=%s)", w.Code, src)
			}
		})
	}
}

// ?token= 仅允许在 WebSocket 升级请求上使用（普通 HTTP 拒绝），
// 三种来源中只有它受该限制约束。
func TestCompositeAuth_TokenQuery_OnlyForWebSocketUpgrade(t *testing.T) {
	r, probe := newAuthTestRouter(t, &config.Config{})

	req := httptest.NewRequest(http.MethodGet, "/probe?token="+signTestJWT(t, validClaims()), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for ?token= without Upgrade", w.Code)
	}
	if probe.hit {
		t.Fatal("query token on plain HTTP must not authenticate")
	}
}
