package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/events"
)

type marketplaceStore struct {
	store.Store

	packages map[string]*model.ScenePackageRecord
}

func newMarketplaceStore() *marketplaceStore {
	return &marketplaceStore{packages: make(map[string]*model.ScenePackageRecord)}
}

func (s *marketplaceStore) ListChannels(_ context.Context) ([]*store.ChannelRecord, error) {
	return nil, nil
}

func (s *marketplaceStore) SaveScenePackage(_ context.Context, pkg *model.ScenePackageRecord) error {
	if pkg == nil || pkg.ID == "" {
		return fmt.Errorf("scene package id is required")
	}
	s.packages[pkg.ID] = pkg
	return nil
}

func (s *marketplaceStore) GetScenePackageByPkgID(_ context.Context, pkgID, version string) (*model.ScenePackageRecord, error) {
	for _, pkg := range s.packages {
		if pkg.PkgID == pkgID && pkg.Version == version {
			return pkg, nil
		}
	}
	return nil, nil
}

func (s *marketplaceStore) ListScenePackages(_ context.Context) ([]*model.ScenePackageRecord, error) {
	packages := make([]*model.ScenePackageRecord, 0, len(s.packages))
	for _, pkg := range s.packages {
		packages = append(packages, pkg)
	}
	return packages, nil
}

func (s *marketplaceStore) ListScenePackageVersions(_ context.Context, pkgID string) ([]*model.ScenePackageRecord, error) {
	var packages []*model.ScenePackageRecord
	for _, pkg := range s.packages {
		if pkg.PkgID == pkgID {
			packages = append(packages, pkg)
		}
	}
	return packages, nil
}

func validMarketplaceManifest(pkgID, version string) []byte {
	manifest := map[string]any{
		"schema_version": "2.0",
		"pkg_id":         pkgID,
		"version":        version,
		"name":           "Trusted Package",
		"description":    "Manifest-derived metadata",
		"category":       "security",
		"thumbnail":      "https://example.com/thumbnail.png",
		"author":         "manifest-author",
		"tags":           []string{"trusted"},
		"required_channels": []map[string]any{
			{"key": "primary", "name": "Primary channel", "required": true, "is_primary": true},
		},
	}
	data, _ := json.Marshal(manifest)
	return data
}

func marketplaceZip(t *testing.T, manifest []byte) []byte {
	t.Helper()

	var zipData bytes.Buffer
	writer := zip.NewWriter(&zipData)
	entry, err := writer.Create("manifest.json")
	if err != nil {
		t.Fatalf("create zip entry failed: %v", err)
	}
	if _, err := entry.Write(manifest); err != nil {
		t.Fatalf("write zip entry failed: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip failed: %v", err)
	}
	return zipData.Bytes()
}

func newMarketplaceRemote(t *testing.T, pkgID, version string, packageData []byte) *httptest.Server {
	t.Helper()

	summary := map[string]any{
		"pkg_id":         pkgID,
		"version":        version,
		"name":           "Untrusted Remote Name",
		"schema_version": "2.0",
	}
	summaryData, err := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": []any{summary}}})
	if err != nil {
		t.Fatalf("marshal remote summary failed: %v", err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/marketplace/packages":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(summaryData)
		case "/api/v1/marketplace/packages/" + pkgID + "/download":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(packageData)
		default:
			http.NotFound(w, r)
		}
	}))
}

func newMarketplaceSyncRouter(t *testing.T, dataStore *marketplaceStore, dataDir string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/v1/marketplace/sync", NewMarketplaceHandler(dataStore, dataDir).Sync)
	return router
}

func postMarketplaceSync(t *testing.T, router *gin.Engine, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/sync", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func requireMarketplaceResponse(t *testing.T, body []byte) (success bool, code string, data map[string]any) {
	t.Helper()
	var envelope APIResponse
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("unmarshal response failed: %v\nbody: %s", err, body)
	}
	if envelope.Error != nil {
		return envelope.Success, envelope.Error.Code, nil
	}
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		t.Fatalf("response data is not an object: %s", body)
	}
	return envelope.Success, "", data
}

func TestMarketplaceSyncRejectsUnsafeRemoteURL(t *testing.T) {
	store := newMarketplaceStore()
	router := newMarketplaceSyncRouter(t, store, t.TempDir())

	for _, remoteURL := range []string{
		"file:///C:/Windows/win.ini",
		"ftp://example.com/packages",
		"http://127.0.0.1:8080/api",
		"http://[::1]/packages",
		"http://169.254.169.254/latest/meta-data",
	} {
		t.Run(remoteURL, func(t *testing.T) {
			recorder := postMarketplaceSync(t, router, fmt.Sprintf(`{"remote_url":%q}`, remoteURL))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body = %s, want 400", recorder.Code, recorder.Body.String())
			}
			_, code, _ := requireMarketplaceResponse(t, recorder.Body.Bytes())
			if code != "INVALID_REMOTE_URL" {
				t.Fatalf("error.code = %q, want INVALID_REMOTE_URL", code)
			}
		})
	}
	if len(store.packages) != 0 {
		t.Fatalf("unsafe remote must not import packages, got %d", len(store.packages))
	}
}

func TestMarketplaceSyncAcceptsConfiguredPrivateHTTPRemote(t *testing.T) {
	t.Setenv("RAVEN_MARKETPLACE_ALLOW_PRIVATE_NETWORKS", "true")
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/marketplace/packages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"success":true,"data":{"items":[]}}`)
	}))
	defer remote.Close()

	store := newMarketplaceStore()
	router := newMarketplaceSyncRouter(t, store, t.TempDir())
	recorder := postMarketplaceSync(t, router, fmt.Sprintf(`{"remote_url":%q}`, remote.URL))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", recorder.Code, recorder.Body.String())
	}
}

func TestMarketplaceSyncRejectsPathTraversalIdentity(t *testing.T) {
	t.Setenv("RAVEN_MARKETPLACE_ALLOW_PRIVATE_NETWORKS", "true")
	var downloadCount int
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/marketplace/packages" {
			fmt.Fprint(w, `{"success":true,"data":{"items":[{"pkg_id":"../../escaped","version":"1.0/../escape"}]}}`)
			return
		}
		downloadCount++
		http.NotFound(w, r)
	}))
	defer remote.Close()

	dataDir := t.TempDir()
	store := newMarketplaceStore()
	router := newMarketplaceSyncRouter(t, store, dataDir)
	recorder := postMarketplaceSync(t, router, fmt.Sprintf(`{"remote_url":%q}`, remote.URL))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s, want 400", recorder.Code, recorder.Body.String())
	}
	_, code, _ := requireMarketplaceResponse(t, recorder.Body.Bytes())
	if code != "INVALID_PACKAGE_IDENTITY" {
		t.Fatalf("error.code = %q, want INVALID_PACKAGE_IDENTITY", code)
	}
	if downloadCount != 0 {
		t.Fatalf("package download count = %d, want 0", downloadCount)
	}
	if len(store.packages) != 0 {
		t.Fatalf("package records = %d, want 0", len(store.packages))
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, "scene-packages"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read package directory failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("package files = %d, want 0", len(entries))
	}
}

func TestMarketplaceSyncRejectsInvalidManifest(t *testing.T) {
	t.Setenv("RAVEN_MARKETPLACE_ALLOW_PRIVATE_NETWORKS", "true")
	manifest := []byte(`{"schema_version":"2.0","pkg_id":"example.trusted","version":"1.0.0","name":"Broken","required_channels":[]}`)
	remote := newMarketplaceRemote(t, "example.trusted", "1.0.0", marketplaceZip(t, manifest))
	defer remote.Close()

	store := newMarketplaceStore()
	router := newMarketplaceSyncRouter(t, store, t.TempDir())
	recorder := postMarketplaceSync(t, router, fmt.Sprintf(`{"remote_url":%q}`, remote.URL))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", recorder.Code, recorder.Body.String())
	}
	_, _, data := requireMarketplaceResponse(t, recorder.Body.Bytes())
	if failed, _ := data["failed"].(float64); failed != 1 {
		t.Fatalf("failed count = %v, want 1", data["failed"])
	}
	if len(store.packages) != 0 {
		t.Fatalf("invalid manifest was saved: %v", store.packages)
	}
}

func TestMarketplaceSyncUsesManifestIdentityAndValidatesImport(t *testing.T) {
	t.Setenv("RAVEN_MARKETPLACE_ALLOW_PRIVATE_NETWORKS", "true")
	pkgID := "example.trusted"
	version := "1.0.0"
	manifest := validMarketplaceManifest(pkgID, version)
	remote := newMarketplaceRemote(t, pkgID, version, marketplaceZip(t, manifest))
	defer remote.Close()

	store := newMarketplaceStore()
	router := newMarketplaceSyncRouter(t, store, t.TempDir())
	recorder := postMarketplaceSync(t, router, fmt.Sprintf(`{"remote_url":%q}`, remote.URL))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", recorder.Code, recorder.Body.String())
	}
	_, _, data := requireMarketplaceResponse(t, recorder.Body.Bytes())
	if synced, _ := data["synced"].(float64); synced != 1 {
		t.Fatalf("synced count = %v, want 1", data["synced"])
	}
	if len(store.packages) != 1 {
		t.Fatalf("package records = %d, want 1", len(store.packages))
	}
	var saved *model.ScenePackageRecord
	for _, pkg := range store.packages {
		saved = pkg
	}
	if saved.PkgID != pkgID || saved.Version != version {
		t.Fatalf("identity = %s@%s, want %s@%s", saved.PkgID, saved.Version, pkgID, version)
	}
	if saved.Name != "Trusted Package" || saved.Author != "manifest-author" {
		t.Fatalf("metadata was not derived from manifest: %+v", saved)
	}
	if saved.FilePath == "" {
		t.Fatal("saved FilePath is empty")
	}
	if _, err := os.Stat(saved.FilePath); err != nil {
		t.Fatalf("stored package file missing: %v", err)
	}
	if !json.Valid(saved.Manifest) {
		t.Fatal("stored Manifest is invalid JSON")
	}
}

func TestMarketplaceDownloadRejectsPathOutsideStorageRoot(t *testing.T) {
	dataDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.zip")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0600); err != nil {
		t.Fatalf("write outside file failed: %v", err)
	}

	store := newMarketplaceStore()
	store.packages["pkg-1"] = &model.ScenePackageRecord{
		ID:       "pkg-1",
		PkgID:    "example.trusted",
		Version:  "1.0.0",
		FilePath: outsideFile,
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/marketplace/packages/:pkgId/download", NewMarketplaceHandler(store, dataDir).Download)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/marketplace/packages/example.trusted/download", nil)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s, want 404", recorder.Code, recorder.Body.String())
	}
	_, code, _ := requireMarketplaceResponse(t, recorder.Body.Bytes())
	if code != "FILE_PATH_INVALID" {
		t.Fatalf("error.code = %q, want FILE_PATH_INVALID", code)
	}
	if recorder.Body.String() == "secret" {
		t.Fatal("outside file contents were served")
	}
}

func TestMarketplaceSyncRouteRequiresAdminRole(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &config.Config{
		Server: config.ServerConfig{
			Mode:      gin.TestMode,
			JWTSecret: testJWTSecret,
		},
		Channel: config.ChannelConfig{FrameQueueSize: 1},
	}
	store := newMarketplaceStore()
	channelManager := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 1})
	scenarioManager := scenario.NewManager(store, channelManager, cfg)
	router := SetupRouter(
		ctx,
		cfg,
		channelManager,
		nil,
		nil,
		store,
		nil,
		scenarioManager,
		events.NewEventBus(),
		nil,
	)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  "user-1",
		"role": "viewer",
		"exp":  time.Now().Add(time.Hour).Unix(),
	})
	signedToken, err := token.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("sign token failed: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/marketplace/sync", bytes.NewBufferString(`{"remote_url":"http://127.0.0.1:1"}`))
	request.Header.Set("Authorization", "Bearer "+signedToken)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s, want 403", recorder.Code, recorder.Body.String())
	}
	_, code, _ := requireMarketplaceResponse(t, recorder.Body.Bytes())
	if code != "FORBIDDEN" {
		t.Fatalf("error.code = %q, want FORBIDDEN", code)
	}
}
