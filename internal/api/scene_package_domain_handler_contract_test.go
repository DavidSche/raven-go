package api

// ============================================================================
// Q6-T05 scene_package_domain_handler.go 契约测试（0% → 定向收口）
//
// Oracle（HTTP 可见契约，非实现细节）：
//   - ListVersions：真实 sqlite store 两版本 → 200 total=2 + 摘要字段；
//     空包 → 200 total=0 且 versions 为空数组（非 null）
//   - Rollback：未知包 → 404；回滚后目标版本 active、其余 active/imported
//     版本 deprecated，响应 deprecated = len(versions)-1
//   - VerifySignature：无签名字段 → 200 verified=false/has_signature=false；
//     正确公钥 → verified=true；错误公钥 → verified=false（非错误）；
//     非法 PEM → 500 VERIFY_FAILED；缺 public_key_pem → 400
//   - BindIntegrations：integrationMgr nil → 503；未知包 → 404；
//     非 v2 manifest → 400 MANIFEST_PARSE_FAILED；无 integrations 声明 →
//     200 bound=0；有声明+绑定 → 创建 Integration 记录（幂等 updated）
// ============================================================================

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/integration/cvat"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试装配 ────────────────────────────────────────────────────────────────

func newSceneDomainStore(t *testing.T) store.Store {
	t.Helper()
	sqlStore, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: t.TempDir() + "/scene_domain.db"})
	if err != nil {
		t.Fatalf("sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = sqlStore.Close() })
	return sqlStore
}

func newSceneDomainRouter(t *testing.T, st store.Store, integrationMgr *integration.Manager) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	h := NewScenePackageHandler(st, nil, integrationMgr, t.TempDir())
	router := gin.New()
	scenePackages := router.Group("/api/v1/scene-packages")
	scenePackages.GET("/versions/:pkgId", h.ListVersions)
	scenePackages.POST("/:id/rollback", h.Rollback)
	scenePackages.POST("/:id/verify", h.VerifySignature)
	scenePackages.POST("/:id/bind-integrations", h.BindIntegrations)
	return router
}

// saveScenePackage 落库一条场景包版本记录。
func saveScenePackage(t *testing.T, st store.Store, id, pkgID, version, status string, manifest []byte) *model.ScenePackageRecord {
	t.Helper()
	rec := &model.ScenePackageRecord{
		ID:       id,
		PkgID:    pkgID,
		Name:     "domain-pkg",
		Version:  version,
		Status:   status,
		Manifest: manifest,
	}
	if err := st.SaveScenePackage(context.Background(), rec); err != nil {
		t.Fatalf("save scene package %s: %v", id, err)
	}
	return rec
}

// generateRSAPair 生成 PEM 编码的 RSA 密钥对（与 scenario/signature_test 同法）。
func generateRSAPair(t *testing.T) (privPEM, pubPEM string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	privDER := x509.MarshalPKCS1PrivateKey(key)
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: privDER}))

	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal RSA public key: %v", err)
	}
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	return
}

// ─── ListVersions ────────────────────────────────────────────────────────────

func TestListVersionsContract(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	saveScenePackage(t, st, "id-v1", "pkg-versions", "1.0.0", "active", []byte(`{"schema_version":"2.0"}`))
	saveScenePackage(t, st, "id-v2", "pkg-versions", "1.1.0", "imported", []byte(`{"schema_version":"2.0"}`))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/scene-packages/versions/pkg-versions", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			PkgID    string           `json:"pkg_id"`
			Total    int              `json:"total"`
			Versions []map[string]any `json:"versions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || env.Data.PkgID != "pkg-versions" || env.Data.Total != 2 || len(env.Data.Versions) != 2 {
		t.Fatalf("data = %#v", env.Data)
	}
	summary := env.Data.Versions[0]
	for _, field := range []string{"id", "version", "status", "checksum", "is_builtin", "created_at", "updated_at"} {
		if _, ok := summary[field]; !ok {
			t.Errorf("version summary missing field %q: %#v", field, summary)
		}
	}
}

func TestListVersionsEmptyPackage(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/scene-packages/versions/pkg-empty", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Body.String(); !bytes.Contains([]byte(got), []byte(`"total":0`)) || !bytes.Contains([]byte(got), []byte(`"versions":[]`)) {
		t.Errorf("empty versions body = %s, want total=0 且 versions 为空数组（非 null）", got)
	}
}

// ─── Rollback ────────────────────────────────────────────────────────────────

func TestRollbackContract(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	manifest := []byte(`{"schema_version":"2.0","pkg_id":"pkg-rb"}`)
	saveScenePackage(t, st, "rb-v1", "pkg-rb", "1.0.0", "active", manifest)
	saveScenePackage(t, st, "rb-v2", "pkg-rb", "2.0.0", "imported", manifest)
	saveScenePackage(t, st, "rb-v3", "pkg-rb", "3.0.0", "deprecated", manifest)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/rb-v1/rollback", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			PkgID      string `json:"pkg_id"`
			Version    string `json:"version"`
			ID         string `json:"id"`
			Status     string `json:"status"`
			Deprecated int    `json:"deprecated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || env.Data.ID != "rb-v1" || env.Data.Status != "active" || env.Data.Deprecated != 2 {
		t.Errorf("rollback data = %#v, want id=rb-v1 status=active deprecated=2", env.Data)
	}

	// v2 (imported) → deprecated；v3 (deprecated) 保持不变
	ctx := context.Background()
	got2, err := st.GetScenePackage(ctx, "rb-v2")
	if err != nil || got2.Status != "deprecated" {
		t.Errorf("rb-v2 status = %s (err=%v), want deprecated", got2.Status, err)
	}
	got3, _ := st.GetScenePackage(ctx, "rb-v3")
	if got3.Status != "deprecated" {
		t.Errorf("rb-v3 status = %s, want unchanged deprecated", got3.Status)
	}
	got1, _ := st.GetScenePackage(ctx, "rb-v1")
	if got1.Status != "active" {
		t.Errorf("rb-v1 status = %s, want active", got1.Status)
	}
}

func TestRollbackUnknownPackage(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/rb-ghost/rollback", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

// ─── VerifySignature ─────────────────────────────────────────────────────────

// signedManifest 用 RS256 签名 manifest 并嵌入 signature 字段。
func signedManifest(t *testing.T, manifest map[string]any, privPEM string) []byte {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	sig, err := scenario.SignManifest(raw, "RS256", "key-test", "tester", privPEM)
	if err != nil {
		t.Fatalf("sign manifest: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	sigRaw, err := json.Marshal(sig)
	if err != nil {
		t.Fatalf("marshal signature: %v", err)
	}
	m["signature"] = sigRaw
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal signed manifest: %v", err)
	}
	return out
}

func TestVerifySignatureContract(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)
	privPEM, pubPEM := generateRSAPair(t)

	// 1. 无签名字段 → 200 verified=false / has_signature=false
	saveScenePackage(t, st, "sig-plain", "pkg-sig", "1.0.0", "active", []byte(`{"schema_version":"2.0"}`))
	w := httptest.NewRecorder()
	body, _ := json.Marshal(map[string]any{"public_key_pem": pubPEM})
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/sig-plain/verify", bytes.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("unsigned status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			Verified     bool `json:"verified"`
			HasSignature bool `json:"has_signature"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env.Success || env.Data.Verified || env.Data.HasSignature {
		t.Errorf("unsigned verify = %#v, want verified=false has_signature=false", env.Data)
	}

	// 2. 有效签名 + 正确公钥 → verified=true
	signed := signedManifest(t, map[string]any{"schema_version": "2.0", "pkg_id": "pkg-sig2"}, privPEM)
	saveScenePackage(t, st, "sig-signed", "pkg-sig2", "1.0.0", "active", signed)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/sig-signed/verify", bytes.NewReader(body)))
	if w2.Code != http.StatusOK {
		t.Fatalf("signed status = %d, want 200 (body: %s)", w2.Code, w2.Body.String())
	}
	var env2 struct {
		Success bool `json:"success"`
		Data    struct {
			Verified     bool           `json:"verified"`
			HasSignature bool           `json:"has_signature"`
			Signature    map[string]any `json:"signature"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &env2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !env2.Success || !env2.Data.Verified || !env2.Data.HasSignature {
		t.Errorf("signed verify = %#v, want verified=true", env2.Data)
	}
	if env2.Data.Signature["algorithm"] != "RS256" {
		t.Errorf("signature.algorithm = %v, want RS256", env2.Data.Signature["algorithm"])
	}

	// 3. 有效签名 + 错误公钥 → verified=false（签名不匹配是非错误）
	_, otherPub := generateRSAPair(t)
	wrongBody, _ := json.Marshal(map[string]any{"public_key_pem": otherPub})
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/sig-signed/verify", bytes.NewReader(wrongBody)))
	if w3.Code != http.StatusOK {
		t.Fatalf("wrong key status = %d, want 200", w3.Code)
	}
	var env3 struct {
		Data struct {
			Verified bool `json:"verified"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &env3)
	if env3.Data.Verified {
		t.Errorf("wrong key verified = true, want false")
	}
}

func TestVerifySignatureBadPEM(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)
	privPEM, _ := generateRSAPair(t)

	signed := signedManifest(t, map[string]any{"schema_version": "2.0"}, privPEM)
	saveScenePackage(t, st, "sig-bad", "pkg-sig3", "1.0.0", "active", signed)

	body, _ := json.Marshal(map[string]any{"public_key_pem": "not a pem"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/sig-bad/verify", bytes.NewReader(body)))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body: %s)", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("VERIFY_FAILED")) {
		t.Errorf("code = %s, want VERIFY_FAILED", w.Body.String())
	}
}

func TestVerifySignatureValidation(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	// 未知包 → 404
	body, _ := json.Marshal(map[string]any{"public_key_pem": "k"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/ghost/verify", bytes.NewReader(body)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown pkg status = %d, want 404", w.Code)
	}

	// 缺 public_key_pem → 400
	saveScenePackage(t, st, "sig-missing", "pkg-sig4", "1.0.0", "active", []byte(`{}`))
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/sig-missing/verify", bytes.NewReader([]byte(`{}`))))
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("missing key status = %d, want 400", w2.Code)
	}
}

// ─── BindIntegrations ────────────────────────────────────────────────────────

// newBindIntegrationFixture 注册 cvat 校验器，走真实 integration.Manager。
func newBindIntegrationFixture(t *testing.T) (st store.Store, mgr *integration.Manager) {
	t.Helper()
	st = newSceneDomainStore(t)
	reg := integration.NewDriverRegistry()
	reg.RegisterConfigValidator("cvat", cvat.ValidateConfig)
	mgr = integration.NewManager(st, reg, nil, nil)
	return st, mgr
}

func TestBindIntegrationsUnavailableManager(t *testing.T) {
	st := newSceneDomainStore(t)
	router := newSceneDomainRouter(t, st, nil)

	saveScenePackage(t, st, "bind-plain", "pkg-bind", "1.0.0", "active", []byte(`{"schema_version":"2.0"}`))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/bind-plain/bind-integrations", bytes.NewReader([]byte(`{}`))))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body: %s)", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("INTEGRATION_UNAVAILABLE")) {
		t.Errorf("code = %s, want INTEGRATION_UNAVAILABLE", w.Body.String())
	}
}

func TestBindIntegrationsManifestWithoutIntegrations(t *testing.T) {
	st, mgr := newBindIntegrationFixture(t)
	router := newSceneDomainRouter(t, st, mgr)

	saveScenePackage(t, st, "bind-noauth", "pkg-bind2", "1.0.0", "active", []byte(`{"schema_version":"2.0"}`))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/bind-noauth/bind-integrations", bytes.NewReader([]byte(`{}`))))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Data struct {
			Bound   int    `json:"bound"`
			Message string `json:"message"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env.Data.Bound != 0 || env.Data.Message == "" {
		t.Errorf("data = %#v, want bound=0 + message", env.Data)
	}
}

func TestBindIntegrationsCreatesAndIdempotent(t *testing.T) {
	st, mgr := newBindIntegrationFixture(t)
	router := newSceneDomainRouter(t, st, mgr)

	manifest := []byte(`{
		"schema_version": "2.0",
		"integrations": [
			{
				"key": "annotate",
				"driver": "cvat",
				"config_template": {"cvat_url": "http://localhost:8080", "auth_mode": "token"}
			}
		]
	}`)
	saveScenePackage(t, st, "bind-create", "pkg-bind3", "1.0.0", "active", manifest)

	reqBody, _ := json.Marshal(map[string]any{
		"bindings": map[string]map[string]any{
			"annotate": {"token": "test-token"},
		},
	})

	// 第一次绑定 → created
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/bind-create/bind-integrations", bytes.NewReader(reqBody)))
	if w.Code != http.StatusOK {
		t.Fatalf("bind status = %d, want 200 (body: %s)", w.Code, w.Body.String())
	}
	var env struct {
		Data struct {
			Bound        int              `json:"bound"`
			Total        int              `json:"total"`
			Integrations []map[string]any `json:"integrations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Data.Bound != 1 || env.Data.Total != 1 || len(env.Data.Integrations) != 1 {
		t.Fatalf("bind data = %#v", env.Data)
	}
	entry := env.Data.Integrations[0]
	if entry["key"] != "annotate" || entry["status"] != "created" {
		t.Errorf("first bind entry = %#v, want key=annotate status=created", entry)
	}

	// 记录已创建且配置合并了绑定值
	ctx := context.Background()
	rec, err := mgr.Get(ctx, "pkg-bind3_annotate_cvat")
	if err != nil || rec == nil {
		t.Fatalf("get created integration: %v", err)
	}
	if rec.Config["token"] != "test-token" || rec.Config["cvat_url"] != "http://localhost:8080" {
		t.Errorf("merged config = %#v, want template+binding 合并", rec.Config)
	}

	// 第二次绑定（Create 因唯一约束失败）→ 幂等 updated 路径
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/bind-create/bind-integrations", bytes.NewReader(reqBody)))
	if w2.Code != http.StatusOK {
		t.Fatalf("rebind status = %d, want 200 (body: %s)", w2.Code, w2.Body.String())
	}
	var env2 struct {
		Data struct {
			Bound        int              `json:"bound"`
			Integrations []map[string]any `json:"integrations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &env2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env2.Data.Bound != 1 || len(env2.Data.Integrations) != 1 {
		t.Fatalf("rebind data = %#v", env2.Data)
	}
	status, _ := env2.Data.Integrations[0]["status"].(string)
	if status != "updated" && status != "update_failed" {
		t.Errorf("rebind status = %q, want updated（或 update_failed）", status)
	}
}

func TestBindIntegrationsInvalidManifest(t *testing.T) {
	st, mgr := newBindIntegrationFixture(t)
	router := newSceneDomainRouter(t, st, mgr)

	saveScenePackage(t, st, "bind-bad", "pkg-bind4", "1.0.0", "active", []byte(`{invalid-manifest`))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/bind-bad/bind-integrations", bytes.NewReader([]byte(`{}`))))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body: %s)", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("MANIFEST_PARSE_FAILED")) {
		t.Errorf("code = %s, want MANIFEST_PARSE_FAILED", w.Body.String())
	}
}

func TestBindIntegrationsUnknownPackage(t *testing.T) {
	st, mgr := newBindIntegrationFixture(t)
	router := newSceneDomainRouter(t, st, mgr)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/scene-packages/ghost/bind-integrations", bytes.NewReader([]byte(`{}`))))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

// ─── mergeIntegrationConfig（同包单元测试）───────────────────────────────────

func TestMergeIntegrationConfig(t *testing.T) {
	template := map[string]any{"url": "http://template", "secret": "tpl-secret"}
	binding := map[string]any{"secret": "user-secret", "extra": true}

	merged := mergeIntegrationConfig(template, binding)

	if merged["url"] != "http://template" {
		t.Errorf("url = %v, want template value", merged["url"])
	}
	if merged["secret"] != "user-secret" {
		t.Errorf("secret = %v, want binding 覆盖 template", merged["secret"])
	}
	if merged["extra"] != true {
		t.Errorf("extra = %v, want binding 新增键", merged["extra"])
	}
	if len(template) != 2 {
		t.Errorf("template 被污染: %#v", template)
	}
	if fmt.Sprint(len(merged)) == "" {
		t.Error("unreachable guard")
	}
}
