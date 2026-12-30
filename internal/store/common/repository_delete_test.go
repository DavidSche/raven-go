package common

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupDeleteTestRepo 创建内存 SQLite 数据库并初始化 Delete* 测试所需的完整表结构。
func setupDeleteTestRepo(t *testing.T) (*Repository, func()) {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}

	schema := `
	CREATE TABLE IF NOT EXISTS scenarios (
		id              TEXT PRIMARY KEY,
		name            TEXT NOT NULL,
		description     TEXT DEFAULT '',
		status          TEXT DEFAULT 'draft',
		channel_refs    TEXT DEFAULT '[]',
		channel_bindings TEXT DEFAULT '',
		pipeline        TEXT DEFAULT '',
		default_pipeline TEXT DEFAULT '',
		tags            TEXT DEFAULT '[]',
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS spatial_assets (
		id          TEXT PRIMARY KEY,
		scenario_id TEXT NOT NULL,
		name        TEXT NOT NULL,
		type        TEXT NOT NULL,
		points      TEXT NOT NULL,
		channel_id  TEXT DEFAULT '',
		metadata    TEXT DEFAULT '{}',
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS channels (
		id            TEXT PRIMARY KEY,
		source        TEXT NOT NULL,
		profile       TEXT DEFAULT '',
		status        TEXT DEFAULT 'created',
		desired_status TEXT NOT NULL DEFAULT 'running',
		width         INTEGER DEFAULT 0,
		height        INTEGER DEFAULT 0,
		config        TEXT DEFAULT '{}',
		roi           TEXT DEFAULT '',
		snapshot_at   DATETIME DEFAULT '',
		created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS models (
		id             TEXT PRIMARY KEY,
		type           TEXT NOT NULL,
		model_path     TEXT NOT NULL,
		num_threads    INTEGER DEFAULT 1,
		conf_threshold REAL DEFAULT 0.45,
		iou_threshold  REAL DEFAULT 0.5,
		mask_threshold REAL DEFAULT 0.5,
		input_size     INTEGER DEFAULT 640,
		num_classes    INTEGER DEFAULT 80,
		classes        TEXT DEFAULT '[]',
		half           INTEGER DEFAULT 1,
		int8           INTEGER DEFAULT 0,
		segmentation   INTEGER DEFAULT 0,
		task           TEXT DEFAULT 'detect',
		description    TEXT DEFAULT '',
		enabled        INTEGER DEFAULT 1,
		created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS profiles (
			name           TEXT PRIMARY KEY,
			description    TEXT DEFAULT '',
			model_key      TEXT DEFAULT '',
			version        INTEGER NOT NULL DEFAULT 1,
			target_fps     INTEGER,
			pipeline       TEXT DEFAULT '{}',
			dsl_rules      TEXT DEFAULT '[]',
			graph          TEXT DEFAULT '',
			pipeline_dag   TEXT DEFAULT '',
			created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
		);

	CREATE TABLE IF NOT EXISTS users (
		id            TEXT PRIMARY KEY,
		username      TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL,
		display_name  TEXT DEFAULT '',
		role          TEXT DEFAULT 'viewer',
		status        TEXT DEFAULT 'active',
		last_login_at DATETIME DEFAULT NULL,
		password_change_required INTEGER DEFAULT 0,
		created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS subscriber_configs (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		type        TEXT NOT NULL,
		enabled     INTEGER DEFAULT 1,
		config      TEXT DEFAULT '{}',
		event_types TEXT DEFAULT '[]',
		channels    TEXT DEFAULT '[]',
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS integrations (
		id            TEXT PRIMARY KEY,
		name          TEXT NOT NULL,
		type          TEXT NOT NULL,
		status        TEXT DEFAULT 'inactive',
		description   TEXT DEFAULT '',
		config        TEXT DEFAULT '{}',
		subscriptions TEXT DEFAULT '[]',
		tags          TEXT DEFAULT '[]',
		created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS scene_packages (
		id             TEXT PRIMARY KEY,
		pkg_id         TEXT NOT NULL,
		name           TEXT NOT NULL,
		version        TEXT NOT NULL,
		schema_version TEXT NOT NULL DEFAULT '1.0',
		description    TEXT DEFAULT '',
		category       TEXT DEFAULT '',
		thumbnail      TEXT DEFAULT '',
		author         TEXT DEFAULT '',
		tags           TEXT DEFAULT '[]',
		manifest       TEXT NOT NULL,
		status         TEXT DEFAULT 'imported',
		file_path      TEXT DEFAULT '',
		checksum       TEXT DEFAULT '',
		is_builtin     INTEGER DEFAULT 0,
		created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(pkg_id, version)
	);

	CREATE TABLE IF NOT EXISTS rules (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		enabled     INTEGER DEFAULT 1,
		channel_id  TEXT DEFAULT '',
		definition  TEXT NOT NULL,
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS actions (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		type        TEXT NOT NULL,
		params      TEXT DEFAULT '{}',
		created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS system_configs (
		id          TEXT PRIMARY KEY,
		category    TEXT NOT NULL,
		key         TEXT NOT NULL,
		value       TEXT NOT NULL DEFAULT '',
		value_type  TEXT NOT NULL DEFAULT 'string',
		description TEXT DEFAULT '',
		is_public   INTEGER DEFAULT 0,
		sort_order  INTEGER DEFAULT 0,
		updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(category, key)
	);

	CREATE TABLE IF NOT EXISTS notifications (
		id              TEXT PRIMARY KEY,
		type            TEXT NOT NULL,
		severity        TEXT NOT NULL DEFAULT 'info',
		title           TEXT NOT NULL,
		message         TEXT NOT NULL DEFAULT '',
		source          TEXT NOT NULL,
		channel_id      TEXT DEFAULT '',
		scenario_id     TEXT DEFAULT '',
		metadata        TEXT DEFAULT '{}',
		acknowledged    INTEGER DEFAULT 0,
		created_at      DATETIME NOT NULL,
		acknowledged_at DATETIME DEFAULT NULL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatalf("create test tables: %v", err)
	}

	repo := NewRepository(db, SQLiteDialect{}).
		WithSQLiteTime(ParseSQLiteTime, func(t time.Time) string {
			return t.Format("2006-01-02 15:04:05.999999999")
		})

	return repo, func() {
		db.Close()
	}
}

// ============================================================================
//  DeleteScenario 测试
// ============================================================================

func TestDeleteScenario_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.Scenario{
		ID:   "test_del_scenario",
		Name: "Test Scenario",
	}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario: %v", err)
	}

	// 验证创建成功
	if _, err := repo.GetScenario(ctx, sc.ID); err != nil {
		t.Fatalf("GetScenario before delete: %v", err)
	}

	// 删除
	if err := repo.DeleteScenario(ctx, sc.ID); err != nil {
		t.Fatalf("DeleteScenario failed: %v", err)
	}

	// 验证删除后 Get 返回 error
	_, err := repo.GetScenario(ctx, sc.ID)
	if err == nil {
		t.Fatal("GetScenario after delete: expected error, got nil")
	}
}

func TestDeleteScenario_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteScenario(ctx, "nonexistent")
	if err == nil {
		t.Fatal("DeleteScenario on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  DeleteSpatialAsset 测试
// ============================================================================

func TestDeleteSpatialAsset_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.Scenario{ID: "sc_for_asset", Name: "Test"}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario: %v", err)
	}
	asset := &model.SpatialAsset{
		ID:     "test_del_asset",
		Name:   "Zone",
		Type:   "polygon",
		Points: []model.Point{{X: 0, Y: 0}},
	}
	if err := repo.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("CreateSpatialAsset: %v", err)
	}

	// 删除
	if err := repo.DeleteSpatialAsset(ctx, sc.ID, asset.ID); err != nil {
		t.Fatalf("DeleteSpatialAsset failed: %v", err)
	}

	// 验证删除后 Get 返回 error
	_, err := repo.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if err == nil {
		t.Fatal("GetSpatialAsset after delete: expected error, got nil")
	}
}

func TestDeleteSpatialAsset_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteSpatialAsset(ctx, "scenario_x", "nonexistent")
	if err == nil {
		t.Fatal("DeleteSpatialAsset on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  DeleteChannel 测试
// ============================================================================

func TestDeleteChannel_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := &model.ChannelRecord{
		ID:     "test_del_chan",
		Source: "rtsp://test",
	}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel: %v", err)
	}

	if err := repo.DeleteChannel(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	_, err := repo.GetChannel(ctx, ch.ID)
	if err == nil {
		t.Fatal("GetChannel after delete: expected error, got nil")
	}
}

func TestDeleteChannel_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteChannel(ctx, "nonexistent")
	if err == nil {
		t.Fatal("DeleteChannel on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  DeleteModel 测试
// ============================================================================

func TestDeleteModel_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:        "test_del_model",
		Type:      "yolo",
		ModelPath: "/models/test.onnx",
	}
	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel: %v", err)
	}

	if err := repo.DeleteModel(ctx, m.ID); err != nil {
		t.Fatalf("DeleteModel failed: %v", err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetModel after delete: expected nil, got non-nil")
	}
}

// DeleteModel 引用检查：profile.model_key 引用该 model 时拒绝删除
func TestDeleteModel_ReferencedByProfile(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:        "test_del_model_ref",
		Type:      "yolo",
		ModelPath: "/models/ref.onnx",
	}
	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel: %v", err)
	}

	// 创建一个 profile 引用该 model
	p := &model.ProfileRecord{
		Name:        "profile_ref_model",
		Description: "referencing profile",
		ModelKey:    m.ID,
		TargetFPS:   intPtr(25),
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	// 删除 model 应失败（被 profile 引用）
	err := repo.DeleteModel(ctx, m.ID)
	if err == nil {
		t.Fatal("DeleteModel with profile reference: expected error, got nil")
	}
}

func TestDeleteModel_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteModel(ctx, "nonexistent")
	// DeleteModel 直接 Return err（不是 RowsAffected 检查），
	// 但 DELETE FROM 不存在的行不报错，所以预期返回 nil
	if err != nil {
		t.Logf("DeleteModel on non-existent: %v (no RowsAffected check)", err)
	}
}

// ============================================================================
//  DeleteProfile 测试
// ============================================================================

func TestDeleteProfile_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := &model.ProfileRecord{
		Name:        "test_del_profile",
		Description: "test",
		TargetFPS:   intPtr(25),
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	if err := repo.DeleteProfile(ctx, p.Name); err != nil {
		t.Fatalf("DeleteProfile failed: %v", err)
	}

	got, err := repo.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetProfile after delete: expected nil, got non-nil")
	}
}

// DeleteProfile 引用检查：channel.profile 引用该 profile 时拒绝删除
func TestDeleteProfile_ReferencedByChannel(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := &model.ProfileRecord{
		Name:        "profile_ref_chan",
		Description: "reference test",
		TargetFPS:   intPtr(30),
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	// 创建一个 channel 引用该 profile
	ch := &model.ChannelRecord{
		ID:      "chan_ref_profile",
		Source:  "rtsp://ref",
		Profile: p.Name,
	}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel: %v", err)
	}

	// 删除 profile 应失败（被 channel 引用）
	err := repo.DeleteProfile(ctx, p.Name)
	if err == nil {
		t.Fatal("DeleteProfile with channel reference: expected error, got nil")
	}
}

func TestDeleteProfile_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteProfile(ctx, "nonexistent")
	if err != nil {
		t.Logf("DeleteProfile on non-existent: %v (no RowsAffected check)", err)
	}
}

// ============================================================================
//  DeleteUser 测试
// ============================================================================

func TestDeleteUser_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	u := &model.UserRecord{
		ID:           "test_del_user",
		Username:     "deluser",
		PasswordHash: "hash",
	}
	if err := repo.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser: %v", err)
	}

	if err := repo.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	_, err := repo.GetUser(ctx, u.ID)
	if err == nil {
		t.Fatal("GetUser after delete: expected error, got nil")
	}
}

// DeleteUser 无 RowsAffected 检查，删除不存在记录不报错
func TestDeleteUser_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	if err := repo.DeleteUser(ctx, "nonexistent"); err != nil {
		t.Errorf("DeleteUser on non-existent: expected nil, got %v", err)
	}
}

// ============================================================================
//  DeleteSubscriber 测试
// ============================================================================

func TestDeleteSubscriber_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.SubscriberConfig{
		ID:        "test_del_sub",
		Name:      "Test Sub",
		Type:      "webhook",
		Config:    map[string]any{"url": "http://test.com"},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := repo.CreateSubscriber(ctx, sc); err != nil {
		t.Fatalf("CreateSubscriber: %v", err)
	}

	if err := repo.DeleteSubscriber(ctx, sc.ID); err != nil {
		t.Fatalf("DeleteSubscriber failed: %v", err)
	}

	got, err := repo.GetSubscriber(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetSubscriber after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetSubscriber after delete: expected nil, got non-nil")
	}
}

// DeleteSubscriber 无 RowsAffected 检查
func TestDeleteSubscriber_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	if err := repo.DeleteSubscriber(ctx, "nonexistent"); err != nil {
		t.Errorf("DeleteSubscriber on non-existent: expected nil, got %v", err)
	}
}

// ============================================================================
//  DeleteIntegration 测试
// ============================================================================

func TestDeleteIntegration_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := &model.Integration{
		ID:   "test_del_integ",
		Name: "Test Integ",
		Type: "webhook",
	}
	if err := repo.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("CreateIntegration: %v", err)
	}

	if err := repo.DeleteIntegration(ctx, integ.ID); err != nil {
		t.Fatalf("DeleteIntegration failed: %v", err)
	}

	_, err := repo.GetIntegration(ctx, integ.ID)
	if err == nil {
		t.Fatal("GetIntegration after delete: expected error, got nil")
	}
}

func TestDeleteIntegration_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteIntegration(ctx, "nonexistent")
	if err == nil {
		t.Fatal("DeleteIntegration on non-existent: expected error, got nil")
	}
}

// ============================================================================
//  DeleteRule 测试
// ============================================================================

func TestDeleteRule_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	rule := &model.RuleDef{
		ID:      "test_del_rule",
		Name:    "Test Rule",
		Enabled: true,
		Trigger: model.RuleTrigger{Event: "object_detected"},
		Then:    []model.ActionRef{{Action: "log"}},
	}
	if err := repo.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule: %v", err)
	}

	if err := repo.DeleteRule(ctx, rule.ID); err != nil {
		t.Fatalf("DeleteRule failed: %v", err)
	}

	_, err := repo.GetRule(ctx, rule.ID)
	if err == nil {
		t.Fatal("GetRule after delete: expected error, got nil")
	}
}

func TestDeleteRule_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteRule(ctx, "nonexistent")
	if err == nil {
		t.Fatal("DeleteRule on non-existent: expected error, got nil")
	}
}

// ============================================================================
//  DeleteAction 测试
// ============================================================================

func TestDeleteAction_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	action := &model.ActionDef{
		ID:   "test_del_action",
		Name: "Test Action",
		Type: "webhook",
	}
	if err := repo.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction: %v", err)
	}

	if err := repo.DeleteAction(ctx, action.ID); err != nil {
		t.Fatalf("DeleteAction failed: %v", err)
	}

	got, err := repo.GetAction(ctx, action.ID)
	if err != nil {
		t.Fatalf("GetAction after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetAction after delete: expected nil, got non-nil")
	}
}

// DeleteAction 无 RowsAffected 检查
func TestDeleteAction_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	if err := repo.DeleteAction(ctx, "nonexistent"); err != nil {
		t.Errorf("DeleteAction on non-existent: expected nil, got %v", err)
	}
}

// ============================================================================
//  DeleteScenePackage 测试
// ============================================================================

func TestDeleteScenePackage_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	pkg := &model.ScenePackageRecord{
		ID:       "test_del_pkg",
		PkgID:    "com.test.del",
		Name:     "Test Pkg",
		Version:  "1.0",
		Manifest: []byte(`{"name":"Test"}`),
	}
	if err := repo.SaveScenePackage(ctx, pkg); err != nil {
		t.Fatalf("SaveScenePackage: %v", err)
	}

	if err := repo.DeleteScenePackage(ctx, pkg.ID); err != nil {
		t.Fatalf("DeleteScenePackage failed: %v", err)
	}

	_, err := repo.GetScenePackage(ctx, pkg.ID)
	if err == nil {
		t.Fatal("GetScenePackage after delete: expected error, got nil")
	}
}

func TestDeleteScenePackage_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteScenePackage(ctx, "nonexistent")
	if err == nil {
		t.Fatal("DeleteScenePackage on non-existent: expected error, got nil")
	}
}

// ============================================================================
//  DeleteSystemConfig 测试
// ============================================================================

func TestDeleteSystemConfig_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	cfg := &model.SystemConfig{
		ID:        "test_del_cfg",
		Category:  "test",
		Key:       "delete_me",
		Value:     "yes",
		ValueType: "string",
	}
	if err := repo.SaveSystemConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveSystemConfig: %v", err)
	}

	if err := repo.DeleteSystemConfig(ctx, cfg.Category, cfg.Key); err != nil {
		t.Fatalf("DeleteSystemConfig failed: %v", err)
	}

	got, err := repo.GetSystemConfig(ctx, cfg.Category, cfg.Key)
	if err != nil {
		t.Fatalf("GetSystemConfig after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetSystemConfig after delete: expected nil, got non-nil")
	}
}

// DeleteSystemConfig 无 RowsAffected 检查
func TestDeleteSystemConfig_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	if err := repo.DeleteSystemConfig(ctx, "nonexistent", "key"); err != nil {
		t.Errorf("DeleteSystemConfig on non-existent: expected nil, got %v", err)
	}
}

// ============================================================================
//  DeleteNotification 测试
// ============================================================================

func TestDeleteNotification_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	now := time.Now()
	n := &model.Notification{
		ID:        "test_del_notif",
		Type:      "info",
		Severity:  "info",
		Title:     "Test",
		Message:   "test notification",
		Source:    "system",
		CreatedAt: now,
	}
	if err := repo.CreateNotification(ctx, n); err != nil {
		t.Fatalf("CreateNotification: %v", err)
	}

	if err := repo.DeleteNotification(ctx, n.ID); err != nil {
		t.Fatalf("DeleteNotification failed: %v", err)
	}

	got, err := repo.GetNotification(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNotification after delete: %v", err)
	}
	if got != nil {
		t.Fatal("GetNotification after delete: expected nil, got non-nil")
	}
}

// DeleteNotification 无 RowsAffected 检查
func TestDeleteNotification_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	if err := repo.DeleteNotification(ctx, "nonexistent"); err != nil {
		t.Errorf("DeleteNotification on non-existent: expected nil, got %v", err)
	}
}

// ============================================================================
//  DeleteChannelCascade 测试
// ============================================================================

// DeleteChannelCascade 级联删除测试：创建通道 + 场景绑定 + 空间资产引用 + 通知引用
func TestDeleteChannelCascade_Success(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// 1. 创建通道
	ch := &model.ChannelRecord{
		ID:     "test_cascade_chan",
		Source: "rtsp://cascade",
	}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel: %v", err)
	}
	now := time.Now()

	// 2. 创建场景并绑定该通道
	sc := &model.Scenario{
		ID:              "sc_cascade",
		Name:            "Cascade Scenario",
		ChannelBindings: []model.ChannelBinding{{ChannelID: ch.ID, Profile: "default"}},
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario: %v", err)
	}

	// 3. 创建空间资产引用该通道
	asset := &model.SpatialAsset{
		ID:        "asset_cascade",
		Name:      "Cascade Zone",
		Type:      "polygon",
		Points:    []model.Point{{X: 0, Y: 0}},
		ChannelID: ch.ID,
	}
	if err := repo.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("CreateSpatialAsset: %v", err)
	}

	// 4. 创建通知引用该通道
	n := &model.Notification{
		ID:        "notif_cascade",
		Type:      "info",
		Severity:  "info",
		Title:     "Cascade",
		Message:   "test cascade",
		Source:    "system",
		ChannelID: ch.ID,
		CreatedAt: now,
	}
	if err := repo.CreateNotification(ctx, n); err != nil {
		t.Fatalf("CreateNotification: %v", err)
	}

	// 5. 执行级联删除
	if err := repo.DeleteChannelCascade(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannelCascade failed: %v", err)
	}

	// 6. 验证：通道记录已删除
	_, err := repo.GetChannel(ctx, ch.ID)
	if err == nil {
		t.Fatal("GetChannel after cascade: expected error, got nil")
	}

	// 7. 验证：空间资产 channel_id 已置空
	gotAsset, err := repo.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if err != nil {
		t.Fatalf("GetSpatialAsset after cascade: %v", err)
	}
	if gotAsset.ChannelID != "" {
		t.Errorf("spatial asset channel_id = %q, want empty after cascade", gotAsset.ChannelID)
	}

	// 8. 验证：通知 channel_id 已置空
	gotNotif, err := repo.GetNotification(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNotification after cascade: %v", err)
	}
	if gotNotif.ChannelID != "" {
		t.Errorf("notification channel_id = %q, want empty after cascade", gotNotif.ChannelID)
	}

	// 9. 验证：场景的 channel_bindings 已移除该通道
	gotSC, err := repo.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario after cascade: %v", err)
	}
	for _, b := range gotSC.ChannelBindings {
		if b.ChannelID == ch.ID {
			t.Errorf("scenario channel_bindings still contains channel %s after cascade", ch.ID)
		}
	}
}

func TestDeleteChannelCascade_NotFound(t *testing.T) {
	repo, cleanup := setupDeleteTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.DeleteChannelCascade(ctx, "nonexistent")
	if err != nil {
		t.Errorf("DeleteChannelCascade on non-existent channel: expected nil, got %v", err)
	}
}
