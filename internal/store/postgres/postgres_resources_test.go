package postgres

import (
	"context"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestSpatialAsset_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "pg_sc_asset_1", Name: "PG Asset Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"scenario": {sc.ID}})

	asset := &model.SpatialAsset{
		ID: "pg_sa_1", Name: "PG Detection Zone", Type: "rectangle",
		Points:    []model.Point{{X: 10, Y: 20}, {X: 200, Y: 300}},
		ChannelID: "pg_chan_sa_1",
		Metadata:  map[string]any{"label": "entry"},
	}

	if err := s.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("CreateSpatialAsset failed: %v", err)
	}

	got, err := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if err != nil {
		t.Fatalf("GetSpatialAsset failed: %v", err)
	}
	if got.Name != "PG Detection Zone" || got.ChannelID != "pg_chan_sa_1" {
		t.Errorf("name=%q channel_id=%q", got.Name, got.ChannelID)
	}

	// UpdateSpatialAsset
	asset.Name = "PG Updated Zone"
	if err := s.UpdateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("UpdateSpatialAsset failed: %v", err)
	}
	got2, _ := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if got2.Name != "PG Updated Zone" {
		t.Errorf("name after update = %q", got2.Name)
	}

	// ListSpatialAssets
	list, err := s.ListSpatialAssets(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListSpatialAssets failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListSpatialAssets count = %d, want 1", len(list))
	}

	// DeleteSpatialAsset
	if err := s.DeleteSpatialAsset(ctx, sc.ID, asset.ID); err != nil {
		t.Fatalf("DeleteSpatialAsset failed: %v", err)
	}
	gotDeleted, _ := s.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if gotDeleted != nil {
		t.Error("GetSpatialAsset after delete should return nil")
	}
}

// ============================================================================
//  Subscriber CRUD 测试
// ============================================================================

func TestSubscriber_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sub := &model.SubscriberConfig{
		ID: "pg_sub_1", Name: "PG Webhook Subscriber", Type: "webhook",
		Enabled:    true,
		Config:     map[string]any{"url": "https://hooks.example.com/event"},
		EventTypes: []string{"alert", "warning"},
		Channels:   []string{"pg_chan_1"},
	}
	defer cleanupIDs(t, s, map[string][]string{"subscriber": {sub.ID}})

	if err := s.CreateSubscriber(ctx, sub); err != nil {
		t.Fatalf("CreateSubscriber failed: %v", err)
	}

	got, err := s.GetSubscriber(ctx, sub.ID)
	if err != nil {
		t.Fatalf("GetSubscriber failed: %v", err)
	}
	if !got.Enabled {
		t.Errorf("enabled = %v, want true", got.Enabled)
	}

	// UpdateSubscriber
	sub.Enabled = false
	if err := s.UpdateSubscriber(ctx, sub); err != nil {
		t.Fatalf("UpdateSubscriber failed: %v", err)
	}
	got2, _ := s.GetSubscriber(ctx, sub.ID)
	if got2.Enabled {
		t.Errorf("enabled after update = %v, want false", got2.Enabled)
	}

	// ListSubscribers
	list, err := s.ListSubscribers(ctx)
	if err != nil {
		t.Fatalf("ListSubscribers failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListSubscribers count = %d, want >= 1", len(list))
	}

	// DeleteSubscriber
	if err := s.DeleteSubscriber(ctx, sub.ID); err != nil {
		t.Fatalf("DeleteSubscriber failed: %v", err)
	}
}

// ============================================================================
//  Model CRUD 测试
// ============================================================================

func TestModel_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	m := &model.ModelRecord{
		ID: "pg_model_1", Type: "yolo", ModelPath: "/models/pg_yolov8n.onnx",
		NumThreads: 4, ConfThreshold: 0.5, IOUThreshold: 0.45,
		InputSize: 640, NumClasses: 80, Classes: []int{0, 1, 2},
		Half: true, Task: "detect", Description: "PG YOLOv8 nano",
	}
	defer cleanupIDs(t, s, map[string][]string{"model": {m.ID}})

	if err := s.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel failed: %v", err)
	}

	got, err := s.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel failed: %v", err)
	}
	if got.Type != "yolo" || got.ModelPath != "/models/pg_yolov8n.onnx" {
		t.Errorf("type=%q path=%q", got.Type, got.ModelPath)
	}

	// UpdateModel
	m.Description = "PG Updated YOLO model"
	if err := s.UpdateModel(ctx, m); err != nil {
		t.Fatalf("UpdateModel failed: %v", err)
	}
	got2, _ := s.GetModel(ctx, m.ID)
	if got2.Description != "PG Updated YOLO model" {
		t.Errorf("description = %q", got2.Description)
	}

	// PatchModelEnabled
	if err := s.PatchModelEnabled(ctx, m.ID, false); err != nil {
		t.Fatalf("PatchModelEnabled failed: %v", err)
	}
	got3, _ := s.GetModel(ctx, m.ID)
	if got3.Enabled {
		t.Errorf("enabled after patch = %v, want false", got3.Enabled)
	}

	// ListModels
	list, err := s.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListModels count = %d, want >= 1", len(list))
	}

	// DeleteModel
	if err := s.DeleteModel(ctx, m.ID); err != nil {
		t.Fatalf("DeleteModel failed: %v", err)
	}
}

// ============================================================================
//  Profile CRUD 测试
// ============================================================================

func TestProfile_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	targetFPS := 30
	p := &model.ProfileRecord{
		Name: "pg_high_perf", Description: "PG High perf profile",
		ModelKey: "pg_yolov8n", TargetFPS: &targetFPS, Version: 1,
	}
	defer cleanupIDs(t, s, map[string][]string{"profile": {p.Name}})

	if err := s.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}

	got, err := s.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile failed: %v", err)
	}
	if got.ModelKey != "pg_yolov8n" || *got.TargetFPS != 30 {
		t.Errorf("model_key=%q target_fps=%d", got.ModelKey, *got.TargetFPS)
	}

	// UpdateProfile
	p.Description = "PG Updated profile"
	if err := s.UpdateProfile(ctx, p); err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	got2, _ := s.GetProfile(ctx, p.Name)
	if got2.Description != "PG Updated profile" {
		t.Errorf("description = %q", got2.Description)
	}

	// ListProfiles
	list, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListProfiles count = %d", len(list))
	}

	// DeleteProfile
	if err := s.DeleteProfile(ctx, p.Name); err != nil {
		t.Fatalf("DeleteProfile failed: %v", err)
	}
}

// ============================================================================
//  User CRUD 测试
// ============================================================================

func TestUser_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	u := &model.UserRecord{
		ID: "pg_user_1", Username: "pg_admin", PasswordHash: "pg_hashed_pwd",
		DisplayName: "PG Admin User", Role: "admin", Status: "active",
	}
	defer cleanupIDs(t, s, map[string][]string{"user": {u.ID}})

	if err := s.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser failed: %v", err)
	}

	got, err := s.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if got.Username != "pg_admin" || got.Role != "admin" {
		t.Errorf("username=%q role=%q", got.Username, got.Role)
	}

	// GetUserByUsername
	got2, err := s.GetUserByUsername(ctx, "pg_admin")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	if got2.ID != u.ID {
		t.Errorf("GetUserByUsername ID = %q", got2.ID)
	}

	// UpdateUser
	u.DisplayName = "PG Super Admin"
	if err := s.UpdateUser(ctx, u); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}
	got3, _ := s.GetUser(ctx, u.ID)
	if got3.DisplayName != "PG Super Admin" {
		t.Errorf("display_name = %q", got3.DisplayName)
	}

	// PatchUserLastLogin
	if err := s.PatchUserLastLogin(ctx, u.ID); err != nil {
		t.Fatalf("PatchUserLastLogin failed: %v", err)
	}
	got4, _ := s.GetUser(ctx, u.ID)
	if got4.LastLoginAt == nil {
		t.Error("last_login_at should be set after PatchUserLastLogin")
	}

	// ListUsers
	list, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListUsers count = %d", len(list))
	}

	// DeleteUser
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
}

// ============================================================================
//  SystemConfig CRUD 测试
// ============================================================================

func TestSystemConfig_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	cfg := &model.SystemConfig{
		ID: "pg_cfg_1", Category: "pg_test", Key: "model_path",
		Value: "/models/pg_yolov8n.onnx", ValueType: "string",
		Description: "PG Default model path", IsPublic: true, SortOrder: 1,
	}
	defer cleanupIDs(t, s, map[string][]string{"system_config": {"model_path"}})

	if err := s.SaveSystemConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveSystemConfig failed: %v", err)
	}

	got, err := s.GetSystemConfig(ctx, cfg.Category, cfg.Key)
	if err != nil {
		t.Fatalf("GetSystemConfig failed: %v", err)
	}
	if got.Value != "/models/pg_yolov8n.onnx" {
		t.Errorf("value = %q", got.Value)
	}

	// ListSystemConfigs（可能有先前测试残留，只验证包含刚创建的配置）
	list, err := s.ListSystemConfigs(ctx, cfg.Category)
	if err != nil {
		t.Fatalf("ListSystemConfigs failed: %v", err)
	}
	foundCfg := false
	for _, c := range list {
		if c.Key == "model_path" {
			foundCfg = true
			break
		}
	}
	if !foundCfg {
		t.Errorf("ListSystemConfigs should contain 'model_path' key, got %d configs", len(list))
	}

	// ListSystemConfigCategories
	categories, err := s.ListSystemConfigCategories(ctx)
	if err != nil {
		t.Fatalf("ListSystemConfigCategories failed: %v", err)
	}
	found := false
	for _, c := range categories {
		if c == "pg_test" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("ListSystemConfigCategories = %v, want includes 'pg_test'", categories)
	}

	// BatchSaveSystemConfigs
	cfg2 := &model.SystemConfig{
		ID: "pg_cfg_2", Category: "pg_test", Key: "conf_threshold",
		Value: "0.5", ValueType: "float",
	}
	if err := s.BatchSaveSystemConfigs(ctx, []*model.SystemConfig{cfg2}); err != nil {
		t.Fatalf("BatchSaveSystemConfigs failed: %v", err)
	}

	// DeleteSystemConfig
	if err := s.DeleteSystemConfig(ctx, cfg.Category, cfg.Key); err != nil {
		t.Fatalf("DeleteSystemConfig failed: %v", err)
	}
	gotDeleted, _ := s.GetSystemConfig(ctx, cfg.Category, cfg.Key)
	if gotDeleted != nil {
		t.Error("GetSystemConfig after delete should return nil")
	}
}

// ============================================================================
//  Integration CRUD 测试
// ============================================================================

func TestIntegration_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	integ := &model.Integration{
		ID: "pg_integ_1", Name: "PG Test Integration", Type: "webhook",
		Status: "inactive", Description: "PG test webhook",
		Config: map[string]any{"url": "https://pg.example.com/api"},
		Subscriptions: []model.EventSubscription{
			{ScenarioID: "pg_sc_1", EventTypes: []string{"intrusion"}},
		},
		Tags: []string{"pg_test"},
	}
	defer cleanupIDs(t, s, map[string][]string{"integration": {integ.ID}})

	if err := s.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("CreateIntegration failed: %v", err)
	}

	got, err := s.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration failed: %v", err)
	}
	if got.Name != "PG Test Integration" || got.Type != "webhook" {
		t.Errorf("name=%q type=%q", got.Name, got.Type)
	}

	// ListIntegrations
	list, err := s.ListIntegrations(ctx)
	if err != nil {
		t.Fatalf("ListIntegrations failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListIntegrations count = %d", len(list))
	}

	// ListIntegrationsByType
	byType, err := s.ListIntegrationsByType(ctx, "webhook")
	if err != nil {
		t.Fatalf("ListIntegrationsByType failed: %v", err)
	}
	if len(byType) < 1 {
		t.Errorf("ListIntegrationsByType(webhook) count = %d", len(byType))
	}

	// UpdateIntegration
	integ.Status = "active"
	if err := s.UpdateIntegration(ctx, integ); err != nil {
		t.Fatalf("UpdateIntegration failed: %v", err)
	}

	// PatchIntegrationStatus
	if err := s.PatchIntegrationStatus(ctx, integ.ID, "error"); err != nil {
		t.Fatalf("PatchIntegrationStatus failed: %v", err)
	}

	// DeleteIntegration
	if err := s.DeleteIntegration(ctx, integ.ID); err != nil {
		t.Fatalf("DeleteIntegration failed: %v", err)
	}
}

// ============================================================================
//  ScenePackage CRUD 测试
// ============================================================================

func TestScenePackage_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	pkg := &model.ScenePackageRecord{
		ID: "pg_pkg_1", PkgID: "pg_scene_pkg_001", Name: "PG Test Package",
		Version: "1.0.0", SchemaVersion: "1.0", Description: "PG package",
		Category: "surveillance", Author: "pg_tester",
		Tags: []string{"pg_test", "demo"}, Manifest: []byte(`{"files":["scene.json"]}`),
		Status: "imported", FilePath: "/packages/pg_test.zip", Checksum: "abc123",
	}
	defer cleanupIDs(t, s, map[string][]string{"scene_package": {pkg.ID}})

	if err := s.SaveScenePackage(ctx, pkg); err != nil {
		t.Fatalf("SaveScenePackage failed: %v", err)
	}

	got, err := s.GetScenePackage(ctx, pkg.ID)
	if err != nil {
		t.Fatalf("GetScenePackage failed: %v", err)
	}
	if got.Name != "PG Test Package" || got.Version != "1.0.0" {
		t.Errorf("name=%q version=%q", got.Name, got.Version)
	}

	// GetScenePackageByPkgID
	got2, err := s.GetScenePackageByPkgID(ctx, pkg.PkgID, pkg.Version)
	if err != nil {
		t.Fatalf("GetScenePackageByPkgID failed: %v", err)
	}
	if got2.ID != pkg.ID {
		t.Errorf("GetScenePackageByPkgID ID = %q", got2.ID)
	}

	// ListScenePackages
	list, err := s.ListScenePackages(ctx)
	if err != nil {
		t.Fatalf("ListScenePackages failed: %v", err)
	}
	if len(list) < 1 {
		t.Errorf("ListScenePackages count = %d", len(list))
	}

	// PatchScenePackageStatus
	if err := s.PatchScenePackageStatus(ctx, pkg.ID, "active"); err != nil {
		t.Fatalf("PatchScenePackageStatus failed: %v", err)
	}

	// DeleteScenePackage
	if err := s.DeleteScenePackage(ctx, pkg.ID); err != nil {
		t.Fatalf("DeleteScenePackage failed: %v", err)
	}
}

// ============================================================================
//  ScenePackage Version Listing 测试
// ============================================================================

func TestScenePackage_VersionListing(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	pkgID := "pg_multi_version_pkg"
	versions := []string{"1.0.0", "1.1.0", "2.0.0"}
	ids := make([]string, len(versions))
	for i, ver := range versions {
		id := "pg_pkg_v_" + ver
		ids[i] = id
		pkg := &model.ScenePackageRecord{
			ID: id, PkgID: pkgID, Name: "PG Versioned " + ver,
			Version: ver, SchemaVersion: "1.0",
			Manifest: []byte(`{}`), Status: "imported",
		}
		if err := s.SaveScenePackage(ctx, pkg); err != nil {
			t.Fatalf("SaveScenePackage v%s failed: %v", ver, err)
		}
	}
	defer cleanupIDs(t, s, map[string][]string{"scene_package": ids})

	list, err := s.ListScenePackageVersions(ctx, pkgID)
	if err != nil {
		t.Fatalf("ListScenePackageVersions failed: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("ListScenePackageVersions count = %d, want 3", len(list))
	}

	foundVer := make(map[string]bool)
	for _, p := range list {
		foundVer[p.Version] = true
	}
	for _, ver := range versions {
		if !foundVer[ver] {
			t.Errorf("version %q not found", ver)
		}
	}

	// 空结果
	emptyList, err := s.ListScenePackageVersions(ctx, "pg_nonexistent_pkg")
	if err != nil {
		t.Fatalf("ListScenePackageVersions empty failed: %v", err)
	}
	if len(emptyList) != 0 {
		t.Errorf("empty result = %d, want 0", len(emptyList))
	}
}

// ============================================================================
//  Notification CRUD 测试
// ============================================================================
