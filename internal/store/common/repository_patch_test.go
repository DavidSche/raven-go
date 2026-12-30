package common

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupTestRepo 创建内存 SQLite 数据库并初始化测试所需的表结构。
// 返回的 cleanup 函数由调用方 defer 执行。
func setupTestRepo(t *testing.T) (*Repository, func()) {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}

	// 创建测试所需的表（仅创建与测试方法相关的表）
	schema := `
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

// insertTestChannel 向 test DB 插入一条通道记录，返回完整对象。
func insertTestChannel(ctx context.Context, t *testing.T, repo *Repository) *model.ChannelRecord {
	t.Helper()
	now := time.Now().Add(-time.Second)
	ch := &model.ChannelRecord{
		ID:            "test_chan_001",
		Source:        "rtsp://test.stream",
		Profile:       "default",
		Status:        "created",
		DesiredStatus: "running",
		Width:         1920,
		Height:        1080,
		Config:        map[string]any{"url": "rtsp://test.stream"},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("insert test channel: %v", err)
	}
	return ch
}

// insertTestModel 向 test DB 插入一条模型记录，返回完整对象。
func insertTestModel(ctx context.Context, t *testing.T, repo *Repository) *model.ModelRecord {
	t.Helper()
	now := time.Now().Add(-time.Second)
	m := &model.ModelRecord{
		ID:            "test_model_001",
		Type:          "yolo",
		ModelPath:     "/models/test.onnx",
		NumThreads:    4,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0, 1, 2},
		Half:          true,
		Segmentation:  false,
		Task:          "detect",
		Description:   "Test model",
		Enabled:       true,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("insert test model: %v", err)
	}
	return m
}

// insertTestIntegration 向 test DB 插入一条集成记录，返回完整对象。
func insertTestIntegration(ctx context.Context, t *testing.T, repo *Repository) *model.Integration {
	t.Helper()
	now := time.Now().Add(-time.Second)
	integ := &model.Integration{
		ID:          "test_integ_001",
		Name:        "Test Integration",
		Type:        "webhook",
		Status:      "inactive",
		Description: "test",
		Config:      map[string]any{"url": "http://example.com"},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := repo.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("insert test integration: %v", err)
	}
	return integ
}

// insertTestScenePackage 向 test DB 插入一条场景包记录，返回完整对象。
func insertTestScenePackage(ctx context.Context, t *testing.T, repo *Repository) *model.ScenePackageRecord {
	t.Helper()
	now := time.Now().Add(-time.Second)
	pkg := &model.ScenePackageRecord{
		ID:        "test_pkg_001",
		PkgID:     "com.example.test",
		Name:      "Test Package",
		Version:   "1.0.0",
		Status:    "imported",
		Manifest:  []byte(`{"name":"Test","version":"1.0.0"}`),
		FilePath:  "/tmp/test.zip",
		Checksum:  "abc123",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := repo.SaveScenePackage(ctx, pkg); err != nil {
		t.Fatalf("insert test scene package: %v", err)
	}
	return pkg
}

// insertTestUser 向 test DB 插入一条用户记录，返回完整对象。
func insertTestUser(ctx context.Context, t *testing.T, repo *Repository) *model.UserRecord {
	t.Helper()
	now := time.Now().Add(-time.Second)
	user := &model.UserRecord{
		ID:           "test_user_001",
		Username:     "testuser",
		PasswordHash: "hashed_password",
		DisplayName:  "Test User",
		Role:         "admin",
		Status:       "active",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.SaveUser(ctx, user); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	return user
}

// ============================================================================
//  PatchIntegrationStatus 测试
// ============================================================================

func TestPatchIntegrationStatus_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := insertTestIntegration(ctx, t, repo)

	// Patch status → active
	if err := repo.PatchIntegrationStatus(ctx, integ.ID, "active"); err != nil {
		t.Fatalf("PatchIntegrationStatus(active) failed: %v", err)
	}

	// 验证 status 已更新
	got, err := repo.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration after patch: %v", err)
	}
	if got.Status != "active" {
		t.Errorf("PatchIntegrationStatus: status = %q, want %q", got.Status, "active")
	}

	// 验证 updated_at 已被刷新
	if !got.UpdatedAt.After(integ.UpdatedAt) {
		t.Errorf("PatchIntegrationStatus: updated_at not refreshed (before=%v, after=%v)", integ.UpdatedAt, got.UpdatedAt)
	}

	// 验证其他字段未被覆盖
	if got.Name != integ.Name {
		t.Errorf("PatchIntegrationStatus: name corrupted: %q, want %q", got.Name, integ.Name)
	}
	if got.Type != integ.Type {
		t.Errorf("PatchIntegrationStatus: type corrupted: %q, want %q", got.Type, integ.Type)
	}
}

func TestPatchIntegrationStatus_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := insertTestIntegration(ctx, t, repo)

	// 连续两次 patch
	if err := repo.PatchIntegrationStatus(ctx, integ.ID, "active"); err != nil {
		t.Fatalf("First patch: %v", err)
	}
	if err := repo.PatchIntegrationStatus(ctx, integ.ID, "error"); err != nil {
		t.Fatalf("Second patch: %v", err)
	}

	got, err := repo.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration after patches: %v", err)
	}
	if got.Status != "error" {
		t.Errorf("status = %q, want %q after second patch", got.Status, "error")
	}
}

func TestPatchIntegrationStatus_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchIntegrationStatus(ctx, "nonexistent_id", "active")
	if err == nil {
		t.Fatal("PatchIntegrationStatus on non-existent integration: expected error, got nil")
	}
}

// ============================================================================
//  PatchScenePackageStatus 测试
// ============================================================================

func TestPatchScenePackageStatus_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	pkg := insertTestScenePackage(ctx, t, repo)

	// Patch 从 imported → active
	if err := repo.PatchScenePackageStatus(ctx, pkg.ID, "active"); err != nil {
		t.Fatalf("PatchScenePackageStatus(active) failed: %v", err)
	}

	got, err := repo.GetScenePackage(ctx, pkg.ID)
	if err != nil {
		t.Fatalf("GetScenePackage after patch: %v", err)
	}
	if got.Status != "active" {
		t.Errorf("status = %q, want %q", got.Status, "active")
	}

	// 验证 updated_at 刷新
	if !got.UpdatedAt.After(pkg.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", pkg.UpdatedAt, got.UpdatedAt)
	}

	// 验证其他字段未被覆盖
	if got.Name != pkg.Name {
		t.Errorf("name corrupted: %q, want %q", got.Name, pkg.Name)
	}
	if got.Checksum != pkg.Checksum {
		t.Errorf("checksum corrupted: %q, want %q", got.Checksum, pkg.Checksum)
	}
}

func TestPatchScenePackageStatus_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	pkg := insertTestScenePackage(ctx, t, repo)

	if err := repo.PatchScenePackageStatus(ctx, pkg.ID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchScenePackageStatus(ctx, pkg.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchScenePackageStatus(ctx, pkg.ID, "error"); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetScenePackage(ctx, pkg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "error" {
		t.Errorf("status = %q, want %q", got.Status, "error")
	}
}

func TestPatchScenePackageStatus_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchScenePackageStatus(ctx, "nonexistent_id", "active")
	if err == nil {
		t.Fatal("PatchScenePackageStatus on non-existent package: expected error, got nil")
	}
}

// ============================================================================
//  PatchChannelStatus 测试
// ============================================================================

func TestPatchChannelStatus_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelStatus(ctx, ch.ID, "running"); err != nil {
		t.Fatalf("PatchChannelStatus(running) failed: %v", err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel after patch: %v", err)
	}
	if got.Status != "running" {
		t.Errorf("status = %q, want %q", got.Status, "running")
	}
	if !got.UpdatedAt.After(ch.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", ch.UpdatedAt, got.UpdatedAt)
	}
	// 验证其他字段未被覆盖
	if got.Source != ch.Source {
		t.Errorf("source corrupted: %q, want %q", got.Source, ch.Source)
	}
	if got.DesiredStatus != ch.DesiredStatus {
		t.Errorf("desired_status corrupted: %q, want %q", got.DesiredStatus, ch.DesiredStatus)
	}
}

func TestPatchChannelStatus_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelStatus(ctx, ch.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchChannelStatus(ctx, ch.ID, "stopped"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchChannelStatus(ctx, ch.ID, "failed"); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "failed" {
		t.Errorf("status = %q, want %q", got.Status, "failed")
	}
}

func TestPatchChannelStatus_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchChannelStatus(ctx, "nonexistent_id", "running")
	if err == nil {
		t.Fatal("PatchChannelStatus on non-existent channel: expected error, got nil")
	}
}

// ============================================================================
//  PatchChannelDesiredStatus 测试
// ============================================================================

func TestPatchChannelDesiredStatus_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelDesiredStatus(ctx, ch.ID, "stopped"); err != nil {
		t.Fatalf("PatchChannelDesiredStatus(stopped) failed: %v", err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel after patch: %v", err)
	}
	if got.DesiredStatus != "stopped" {
		t.Errorf("desired_status = %q, want %q", got.DesiredStatus, "stopped")
	}
	if !got.UpdatedAt.After(ch.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", ch.UpdatedAt, got.UpdatedAt)
	}
	// 验证其他字段未被覆盖
	if got.Source != ch.Source {
		t.Errorf("source corrupted: %q, want %q", got.Source, ch.Source)
	}
	if got.Status != ch.Status {
		t.Errorf("status corrupted: %q, want %q", got.Status, ch.Status)
	}
}

func TestPatchChannelDesiredStatus_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelDesiredStatus(ctx, ch.ID, "stopped"); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchChannelDesiredStatus(ctx, ch.ID, "running"); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DesiredStatus != "running" {
		t.Errorf("desired_status = %q, want %q", got.DesiredStatus, "running")
	}
}

func TestPatchChannelDesiredStatus_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchChannelDesiredStatus(ctx, "nonexistent_id", "stopped")
	if err == nil {
		t.Fatal("PatchChannelDesiredStatus on non-existent channel: expected error, got nil")
	}
}

// ============================================================================
//  PatchChannelResolution 测试
// ============================================================================

func TestPatchChannelResolution_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelResolution(ctx, ch.ID, 640, 480); err != nil {
		t.Fatalf("PatchChannelResolution(640,480) failed: %v", err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatalf("GetChannel after patch: %v", err)
	}
	if got.Width != 640 {
		t.Errorf("width = %d, want %d", got.Width, 640)
	}
	if got.Height != 480 {
		t.Errorf("height = %d, want %d", got.Height, 480)
	}
	// snapshot_at 应为非零值（PatchChannelResolution 写入 now）
	if got.SnapshotAt.IsZero() {
		t.Error("snapshot_at should be set after PatchChannelResolution")
	}
	if !got.UpdatedAt.After(ch.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", ch.UpdatedAt, got.UpdatedAt)
	}
	// 验证其他字段未被覆盖
	if got.Source != ch.Source {
		t.Errorf("source corrupted: %q, want %q", got.Source, ch.Source)
	}
	if got.Status != ch.Status {
		t.Errorf("status corrupted: %q, want %q", got.Status, ch.Status)
	}
}

func TestPatchChannelResolution_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	ch := insertTestChannel(ctx, t, repo)

	if err := repo.PatchChannelResolution(ctx, ch.ID, 640, 480); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchChannelResolution(ctx, ch.ID, 1280, 720); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetChannel(ctx, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 1280 {
		t.Errorf("width = %d, want %d", got.Width, 1280)
	}
	if got.Height != 720 {
		t.Errorf("height = %d, want %d", got.Height, 720)
	}
}

func TestPatchChannelResolution_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchChannelResolution(ctx, "nonexistent_id", 640, 480)
	if err == nil {
		t.Fatal("PatchChannelResolution on non-existent channel: expected error, got nil")
	}
}

// ============================================================================
//  PatchModelEnabled 测试
// ============================================================================

func TestPatchModelEnabled_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := insertTestModel(ctx, t, repo)

	// 从 true → false
	if err := repo.PatchModelEnabled(ctx, m.ID, false); err != nil {
		t.Fatalf("PatchModelEnabled(false) failed: %v", err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after patch: %v", err)
	}
	if got.Enabled != false {
		t.Errorf("enabled = %v, want false", got.Enabled)
	}
	if !got.UpdatedAt.After(m.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", m.UpdatedAt, got.UpdatedAt)
	}
	// 验证其他字段未被覆盖
	if got.Type != m.Type {
		t.Errorf("type corrupted: %q, want %q", got.Type, m.Type)
	}
	if got.ModelPath != m.ModelPath {
		t.Errorf("model_path corrupted: %q, want %q", got.ModelPath, m.ModelPath)
	}
}

func TestPatchModelEnabled_Success_MultipleTimes(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := insertTestModel(ctx, t, repo)

	if err := repo.PatchModelEnabled(ctx, m.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.PatchModelEnabled(ctx, m.ID, true); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled != true {
		t.Errorf("enabled = %v, want true after second patch", got.Enabled)
	}
}

func TestPatchModelEnabled_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchModelEnabled(ctx, "nonexistent_id", true)
	if err == nil {
		t.Fatal("PatchModelEnabled on non-existent model: expected error, got nil")
	}
}

// ============================================================================
//  PatchUserLastLogin 测试
// ============================================================================

func TestPatchUserLastLogin_Success(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	user := insertTestUser(ctx, t, repo)

	// 验证初始 last_login_at 为 nil
	before, err := repo.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUser before patch: %v", err)
	}
	if before.LastLoginAt != nil {
		t.Fatalf("initial LastLoginAt should be nil, got %v", before.LastLoginAt)
	}

	// Patch last login
	if err := repo.PatchUserLastLogin(ctx, user.ID); err != nil {
		t.Fatalf("PatchUserLastLogin failed: %v", err)
	}

	got, err := repo.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUser after patch: %v", err)
	}

	// 验证 last_login_at 已被设置
	if got.LastLoginAt == nil {
		t.Fatal("PatchUserLastLogin: LastLoginAt is still nil after patch")
	}
	if got.LastLoginAt.IsZero() {
		t.Fatal("PatchUserLastLogin: LastLoginAt is zero time")
	}
	if got.LastLoginAt.Before(time.Now().Add(-time.Minute)) {
		t.Errorf("LastLoginAt is too old: %v", got.LastLoginAt)
	}

	// 验证 updated_at 刷新
	if !got.UpdatedAt.After(user.UpdatedAt) {
		t.Errorf("updated_at not refreshed (before=%v, after=%v)", user.UpdatedAt, got.UpdatedAt)
	}

	// 验证其他字段未被覆盖
	if got.Username != user.Username {
		t.Errorf("username corrupted: %q, want %q", got.Username, user.Username)
	}
	if got.Role != user.Role {
		t.Errorf("role corrupted: %q, want %q", got.Role, user.Role)
	}
}

func TestPatchUserLastLogin_StoresNewerTime(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	user := insertTestUser(ctx, t, repo)

	// 第一次 patch
	if err := repo.PatchUserLastLogin(ctx, user.ID); err != nil {
		t.Fatalf("First patch: %v", err)
	}
	first, err := repo.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 第二次 patch
	if err := repo.PatchUserLastLogin(ctx, user.ID); err != nil {
		t.Fatalf("Second patch: %v", err)
	}
	second, err := repo.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	if first.LastLoginAt == nil || second.LastLoginAt == nil {
		t.Fatal("LastLoginAt should not be nil")
	}
	if !second.LastLoginAt.After(*first.LastLoginAt) {
		t.Errorf("second LastLoginAt (%v) should be after first (%v)",
			second.LastLoginAt, first.LastLoginAt)
	}
}

func TestPatchUserLastLogin_NotFound(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	err := repo.PatchUserLastLogin(ctx, "nonexistent_id")
	if err == nil {
		t.Fatal("PatchUserLastLogin on non-existent user: expected error, got nil")
	}
}
