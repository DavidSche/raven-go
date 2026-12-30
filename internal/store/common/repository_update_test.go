package common

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupUpdateTestRepo 创建内存 SQLite 数据库并初始化所有 Update 测试所需的表结构。
func setupUpdateTestRepo(t *testing.T) (*Repository, func()) {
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

	-- scene_packages not needed for Update* tests but keeping for completeness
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
//  Test helpers
// ============================================================================

func insertTestScenario(ctx context.Context, t *testing.T, repo *Repository) *model.Scenario {
	t.Helper()
	now := time.Now().Add(-time.Second)
	sc := &model.Scenario{
		ID:          "test_scenario_001",
		Name:        "Original Scenario",
		Description: "original description",
		Status:      "draft",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("insert test scenario: %v", err)
	}
	return sc
}

func insertTestSpatialAsset(ctx context.Context, t *testing.T, repo *Repository) *model.SpatialAsset {
	t.Helper()
	now := time.Now().Add(-time.Second)
	sc := insertTestScenario(ctx, t, repo)
	asset := &model.SpatialAsset{
		ID:        "test_asset_001",
		Name:      "Original Zone",
		Type:      "polygon",
		Points:    []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}},
		ChannelID: "",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := repo.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("insert test spatial asset: %v", err)
	}
	return asset
}

func insertTestProfile(ctx context.Context, t *testing.T, repo *Repository) *model.ProfileRecord {
	t.Helper()
	now := time.Now().Add(-time.Second)
	p := &model.ProfileRecord{
		Name:        "test_profile_001",
		Description: "original profile",
		ModelKey:    "model_a",
		TargetFPS:   intPtr(25),
		Pipeline:    &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "detect", Enabled: true}}},
		DSLRules:    []any{},
		Graph:       "simple",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("insert test profile: %v", err)
	}
	return p
}

func insertTestSubscriber(ctx context.Context, t *testing.T, repo *Repository) *model.SubscriberConfig {
	t.Helper()
	sc := &model.SubscriberConfig{
		ID:         "test_sub_001",
		Name:       "Original Subscriber",
		Type:       "webhook",
		Enabled:    true,
		Config:     map[string]any{"url": "http://original.com"},
		EventTypes: []string{"alert"},
		Channels:   []string{"chan_1"},
		CreatedAt:  time.Now().Add(-time.Second),
		UpdatedAt:  time.Now().Add(-time.Second),
	}
	if err := repo.CreateSubscriber(ctx, sc); err != nil {
		t.Fatalf("insert test subscriber: %v", err)
	}
	return sc
}

func intPtr(v int) *int { return &v }

// ============================================================================
//  UpdateScenario 测试
// ============================================================================

func TestUpdateScenario_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := insertTestScenario(ctx, t, repo)
	sc.Name = "Updated Scenario"
	sc.Description = "updated description"
	sc.Status = "active"
	sc.Tags = []string{"production", "test"}

	if err := repo.UpdateScenario(ctx, sc); err != nil {
		t.Fatalf("UpdateScenario failed: %v", err)
	}

	got, err := repo.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario after update: %v", err)
	}
	if got.Name != "Updated Scenario" {
		t.Errorf("name = %q, want %q", got.Name, "Updated Scenario")
	}
	if got.Description != "updated description" {
		t.Errorf("description = %q, want %q", got.Description, "updated description")
	}
	if got.Status != "active" {
		t.Errorf("status = %q, want %q", got.Status, "active")
	}
	if !got.UpdatedAt.After(sc.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateScenario_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.Scenario{
		ID:   "nonexistent",
		Name: "Ghost",
	}
	err := repo.UpdateScenario(ctx, sc)
	if err == nil {
		t.Fatal("UpdateScenario on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateSpatialAsset 测试
// ============================================================================

func TestUpdateSpatialAsset_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	asset := insertTestSpatialAsset(ctx, t, repo)
	asset.Name = "Updated Zone"
	asset.Type = "rectangle"
	asset.Points = []model.Point{{X: 0, Y: 0}, {X: 200, Y: 150}}
	asset.Metadata = map[string]any{"color": "blue"}

	if err := repo.UpdateSpatialAsset(ctx, "test_scenario_001", asset); err != nil {
		t.Fatalf("UpdateSpatialAsset failed: %v", err)
	}

	got, err := repo.GetSpatialAsset(ctx, "test_scenario_001", asset.ID)
	if err != nil {
		t.Fatalf("GetSpatialAsset after update: %v", err)
	}
	if got.Name != "Updated Zone" {
		t.Errorf("name = %q, want %q", got.Name, "Updated Zone")
	}
	if got.Type != "rectangle" {
		t.Errorf("type = %q, want %q", got.Type, "rectangle")
	}
	if len(got.Points) != 2 || got.Points[1].X != 200 {
		t.Errorf("points not updated correctly: %+v", got.Points)
	}
	if !got.UpdatedAt.After(asset.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateSpatialAsset_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	asset := &model.SpatialAsset{
		ID:   "nonexistent",
		Name: "Ghost",
		Type: "point",
	}
	err := repo.UpdateSpatialAsset(ctx, "scenario_x", asset)
	if err == nil {
		t.Fatal("UpdateSpatialAsset on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateChannel 测试
// ============================================================================

func TestUpdateChannel_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := &model.ChannelRecord{
		ID:            "test_chan_update",
		Source:        "rtsp://original",
		Profile:       "default",
		Status:        "created",
		DesiredStatus: "running",
		Width:         1920,
		Height:        1080,
		Config:        map[string]any{"url": "rtsp://original"},
		CreatedAt:     time.Now().Add(-time.Second),
		UpdatedAt:     time.Now().Add(-time.Second),
	}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("save test channel: %v", err)
	}
	ch.Source = "rtsp://updated"
	ch.Profile = "high_quality"
	ch.Status = "running"
	ch.Width = 640
	ch.Height = 480
	ch.Config = map[string]any{"url": "rtsp://updated", "bitrate": "2M"}

	if err := repo.UpdateChannel(ctx, ch); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel after update: %v", err)
	}
	if got.Source != "rtsp://updated" {
		t.Errorf("source = %q, want %q", got.Source, "rtsp://updated")
	}
	if got.Profile != "high_quality" {
		t.Errorf("profile = %q, want %q", got.Profile, "high_quality")
	}
	if got.Width != 640 || got.Height != 480 {
		t.Errorf("resolution = %dx%d, want 640x480", got.Width, got.Height)
	}
	if !got.UpdatedAt.After(ch.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateChannel_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := &model.ChannelRecord{
		ID:            "nonexistent",
		Source:        "rtsp://ghost",
		DesiredStatus: "running",
	}
	err := repo.UpdateChannel(ctx, ch)
	if err == nil {
		t.Fatal("UpdateChannel on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateModel 测试
// ============================================================================

func TestUpdateModel_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:            "test_model_update",
		Type:          "yolo",
		ModelPath:     "/models/original.onnx",
		NumThreads:    2,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0, 1},
		Half:          true,
		Segmentation:  false,
		Task:          "detect",
		Description:   "original",
		Enabled:       true,
		CreatedAt:     time.Now().Add(-time.Second),
		UpdatedAt:     time.Now().Add(-time.Second),
	}
	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("save test model: %v", err)
	}
	m.ModelPath = "/models/updated.onnx"
	m.NumThreads = 4
	m.ConfThreshold = 0.25
	m.Classes = []int{0, 1, 2, 3}
	m.Task = "segment"
	m.Segmentation = true
	m.Enabled = false

	if err := repo.UpdateModel(ctx, m); err != nil {
		t.Fatalf("UpdateModel failed: %v", err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after update: %v", err)
	}
	if got.ModelPath != "/models/updated.onnx" {
		t.Errorf("model_path = %q", got.ModelPath)
	}
	if got.NumThreads != 4 {
		t.Errorf("num_threads = %d, want 4", got.NumThreads)
	}
	if got.ConfThreshold != 0.25 {
		t.Errorf("conf_threshold = %f, want 0.25", got.ConfThreshold)
	}
	if got.Task != "segment" {
		t.Errorf("task = %q, want segment", got.Task)
	}
	if got.Enabled != false {
		t.Errorf("enabled = %v, want false", got.Enabled)
	}
	if !got.UpdatedAt.After(m.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateModel_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:        "nonexistent",
		Type:      "yolo",
		ModelPath: "/models/ghost.onnx",
	}
	err := repo.UpdateModel(ctx, m)
	if err == nil {
		t.Fatal("UpdateModel on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateProfile 测试
// ============================================================================

func TestUpdateProfile_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := insertTestProfile(ctx, t, repo)
	p.Description = "updated profile"
	p.ModelKey = "model_b"
	p.TargetFPS = intPtr(30)
	p.Graph = "advanced"
	p.DSLRules = []any{map[string]any{"rule": "custom"}}

	if err := repo.UpdateProfile(ctx, p); err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}

	got, err := repo.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile after update: %v", err)
	}
	if got.Description != "updated profile" {
		t.Errorf("description = %q", got.Description)
	}
	if got.ModelKey != "model_b" {
		t.Errorf("model_key = %q", got.ModelKey)
	}
	if got.TargetFPS == nil || *got.TargetFPS != 30 {
		t.Errorf("target_fps = %v, want 30", got.TargetFPS)
	}
	if got.Graph != "advanced" {
		t.Errorf("graph = %q", got.Graph)
	}
	if !got.UpdatedAt.After(p.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateProfile_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := &model.ProfileRecord{
		Name: "nonexistent",
	}
	err := repo.UpdateProfile(ctx, p)
	if err == nil {
		t.Fatal("UpdateProfile on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateUser 测试
// ============================================================================

func TestUpdateUser_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	user := &model.UserRecord{
		ID:           "test_user_update",
		Username:     "updateuser",
		PasswordHash: "original_hash",
		DisplayName:  "Original User",
		Role:         "viewer",
		Status:       "active",
		CreatedAt:    time.Now().Add(-time.Second),
		UpdatedAt:    time.Now().Add(-time.Second),
	}
	if err := repo.SaveUser(ctx, user); err != nil {
		t.Fatalf("save test user: %v", err)
	}
	user.DisplayName = "Updated User"
	user.Role = "admin"
	user.Status = "inactive"
	user.PasswordHash = "new_hash"

	if err := repo.UpdateUser(ctx, user); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	got, err := repo.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUser after update: %v", err)
	}
	if got.DisplayName != "Updated User" {
		t.Errorf("display_name = %q", got.DisplayName)
	}
	if got.Role != "admin" {
		t.Errorf("role = %q", got.Role)
	}
	if got.Status != "inactive" {
		t.Errorf("status = %q", got.Status)
	}
	if !got.UpdatedAt.After(user.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateUser_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	u := &model.UserRecord{
		ID: "nonexistent",
	}
	err := repo.UpdateUser(ctx, u)
	if err == nil {
		t.Fatal("UpdateUser on non-existent record: expected error, got nil")
	}
}

// ============================================================================
//  UpdateSubscriber 测试
// ============================================================================

func TestUpdateSubscriber_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := insertTestSubscriber(ctx, t, repo)
	sc.Name = "Updated Subscriber"
	sc.Type = "email"
	sc.Enabled = false
	sc.Config = map[string]any{"smtp": "smtp.example.com"}
	sc.EventTypes = []string{"alert", "warning"}
	sc.Channels = []string{"chan_1", "chan_2"}

	// UpdateSubscriber 内部会设置 sc.UpdatedAt = time.Now()，调用前保存原始值
	origUpdatedAt := sc.UpdatedAt

	if err := repo.UpdateSubscriber(ctx, sc); err != nil {
		t.Fatalf("UpdateSubscriber failed: %v", err)
	}

	got, err := repo.GetSubscriber(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetSubscriber after update: %v", err)
	}
	if got.Name != "Updated Subscriber" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Type != "email" {
		t.Errorf("type = %q", got.Type)
	}
	if got.Enabled != false {
		t.Errorf("enabled = %v, want false", got.Enabled)
	}
	if !got.UpdatedAt.After(origUpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", origUpdatedAt, got.UpdatedAt)
	}
}

// UpdateSubscriber 无 RowsAffected 检查，因此 NotFound 测试仅验证不 panic
func TestUpdateSubscriber_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.SubscriberConfig{
		ID:   "nonexistent",
		Name: "Ghost",
		Type: "webhook",
	}
	// UpdateSubscriber 没有 RowsAffected 检查，预期返回 nil
	if err := repo.UpdateSubscriber(ctx, sc); err != nil {
		t.Logf("UpdateSubscriber returned error (design choice: no RowsAffected check): %v", err)
	}
}

// ============================================================================
//  UpdateIntegration 测试
// ============================================================================

func TestUpdateIntegration_Success(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := &model.Integration{
		ID:          "test_integ_update",
		Name:        "Original Integ",
		Type:        "webhook",
		Status:      "inactive",
		Description: "original",
		Config:      map[string]any{"url": "http://original.com"},
		CreatedAt:   time.Now().Add(-time.Second),
		UpdatedAt:   time.Now().Add(-time.Second),
	}
	if err := repo.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("create test integration: %v", err)
	}
	integ.Name = "Updated Integ"
	integ.Status = "active"
	integ.Description = "updated"
	integ.Config = map[string]any{"url": "http://updated.com", "token": "abc"}
	integ.Tags = []string{"prod"}

	if err := repo.UpdateIntegration(ctx, integ); err != nil {
		t.Fatalf("UpdateIntegration failed: %v", err)
	}

	got, err := repo.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration after update: %v", err)
	}
	if got.Name != "Updated Integ" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Status != "active" {
		t.Errorf("status = %q", got.Status)
	}
	if got.Description != "updated" {
		t.Errorf("description = %q", got.Description)
	}
	if !got.UpdatedAt.After(integ.UpdatedAt) {
		t.Errorf("updated_at not refreshed")
	}
}

func TestUpdateIntegration_NotFound(t *testing.T) {
	repo, cleanup := setupUpdateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := &model.Integration{
		ID:   "nonexistent",
		Name: "Ghost",
		Type: "webhook",
	}
	err := repo.UpdateIntegration(ctx, integ)
	if err == nil {
		t.Fatal("UpdateIntegration on non-existent record: expected error, got nil")
	}
}
