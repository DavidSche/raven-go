package common

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupCreateTestRepo 创建内存 SQLite 数据库并初始化 Create* 测试所需的表结构。
func setupCreateTestRepo(t *testing.T) (*Repository, func()) {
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
//  CreateScenario 测试
// ============================================================================

func TestCreateScenario_Success(t *testing.T) {
	repo, cleanup := setupCreateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sc := &model.Scenario{
		ID:          "test_create_scenario",
		Name:        "Test Scenario",
		Description: "a test scenario",
		Status:      "draft",
		Tags:        []string{"test", "demo"},
	}

	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	got, err := repo.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario after create: %v", err)
	}
	if got.Name != "Test Scenario" {
		t.Errorf("name = %q, want %q", got.Name, "Test Scenario")
	}
	if got.Description != "a test scenario" {
		t.Errorf("description = %q", got.Description)
	}
	if got.Status != "draft" {
		t.Errorf("status = %q", got.Status)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "test" {
		t.Errorf("tags = %v, want [test demo]", got.Tags)
	}
	// CreateScenario 内部使用 time.Now()
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}
	if got.UpdatedAt.IsZero() {
		t.Error("updated_at should be set")
	}
}

// ============================================================================
//  CreateSpatialAsset 测试
// ============================================================================

func TestCreateSpatialAsset_Success(t *testing.T) {
	repo, cleanup := setupCreateTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// 先创建 scenario（spatial_asset 依赖 scenario_id）
	sc := &model.Scenario{
		ID:   "test_scenario_for_asset",
		Name: "Asset Scenario",
	}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario for asset: %v", err)
	}

	asset := &model.SpatialAsset{
		ID:        "test_create_asset",
		Name:      "Zone A",
		Type:      "polygon",
		Points:    []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}, {X: 100, Y: 0}},
		ChannelID: "",
		Metadata:  map[string]any{"color": "red"},
	}

	if err := repo.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		t.Fatalf("CreateSpatialAsset failed: %v", err)
	}

	got, err := repo.GetSpatialAsset(ctx, sc.ID, asset.ID)
	if err != nil {
		t.Fatalf("GetSpatialAsset after create: %v", err)
	}
	if got.Name != "Zone A" {
		t.Errorf("name = %q, want %q", got.Name, "Zone A")
	}
	if got.Type != "polygon" {
		t.Errorf("type = %q, want %q", got.Type, "polygon")
	}
	if len(got.Points) != 3 {
		t.Errorf("points length = %d, want 3", len(got.Points))
	}
	if got.ChannelID != "" {
		t.Errorf("channel_id = %q, want empty", got.ChannelID)
	}
	if got.Metadata == nil || got.Metadata["color"] != "red" {
		t.Errorf("metadata.color = %v, want red", got.Metadata["color"])
	}
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}
	if got.UpdatedAt.IsZero() {
		t.Error("updated_at should be set")
	}
}

// ============================================================================
//  CreateSubscriber 测试
// ============================================================================

func TestCreateSubscriber_Success(t *testing.T) {
	repo, cleanup := setupCreateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	now := time.Now()
	sc := &model.SubscriberConfig{
		ID:         "test_create_sub",
		Name:       "Test Subscriber",
		Type:       "webhook",
		Enabled:    true,
		Config:     map[string]any{"url": "https://hooks.example.com"},
		EventTypes: []string{"alert", "warning"},
		Channels:   []string{"chan_1"},
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	if err := repo.CreateSubscriber(ctx, sc); err != nil {
		t.Fatalf("CreateSubscriber failed: %v", err)
	}

	got, err := repo.GetSubscriber(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetSubscriber after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetSubscriber returned nil after create")
	}
	if got.Name != "Test Subscriber" {
		t.Errorf("name = %q, want %q", got.Name, "Test Subscriber")
	}
	if got.Type != "webhook" {
		t.Errorf("type = %q, want %q", got.Type, "webhook")
	}
	if got.Enabled != true {
		t.Errorf("enabled = %v, want true", got.Enabled)
	}
	if got.Config == nil || got.Config["url"] != "https://hooks.example.com" {
		t.Errorf("config.url = %v, want %v", got.Config["url"], "https://hooks.example.com")
	}
	if len(got.EventTypes) != 2 || got.EventTypes[0] != "alert" {
		t.Errorf("event_types = %v, want [alert warning]", got.EventTypes)
	}
	if len(got.Channels) != 1 || got.Channels[0] != "chan_1" {
		t.Errorf("channels = %v, want [chan_1]", got.Channels)
	}
	// created_at/updated_at 由调用方传入，不会被覆盖
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}
	if got.UpdatedAt.IsZero() {
		t.Error("updated_at should be set")
	}
}

// ============================================================================
//  CreateIntegration 测试
// ============================================================================

func TestCreateIntegration_Success(t *testing.T) {
	repo, cleanup := setupCreateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	integ := &model.Integration{
		ID:          "test_create_integ",
		Name:        "Test Integration",
		Type:        "webhook",
		Status:      "inactive",
		Description: "test integration",
		Config:      map[string]any{"url": "https://example.com/api"},
		Subscriptions: []model.EventSubscription{
			{ScenarioID: "sc_1", EventTypes: []string{"alert"}},
		},
		Tags: []string{"test"},
	}

	if err := repo.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("CreateIntegration failed: %v", err)
	}

	got, err := repo.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration after create: %v", err)
	}
	if got.Name != "Test Integration" {
		t.Errorf("name = %q, want %q", got.Name, "Test Integration")
	}
	if got.Type != "webhook" {
		t.Errorf("type = %q, want %q", got.Type, "webhook")
	}
	if got.Status != "inactive" {
		t.Errorf("status = %q, want %q", got.Status, "inactive")
	}
	if got.Description != "test integration" {
		t.Errorf("description = %q, want %q", got.Description, "test integration")
	}
	if got.Config == nil || got.Config["url"] != "https://example.com/api" {
		t.Errorf("config.url = %v, want %v", got.Config["url"], "https://example.com/api")
	}
	if len(got.Subscriptions) != 1 || got.Subscriptions[0].ScenarioID != "sc_1" {
		t.Errorf("subscriptions = %+v, want sc_1 alert", got.Subscriptions)
	}
	if len(got.Tags) != 1 || got.Tags[0] != "test" {
		t.Errorf("tags = %v, want [test]", got.Tags)
	}
	// CreateIntegration 内部使用 time.Now()
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}
	if got.UpdatedAt.IsZero() {
		t.Error("updated_at should be set")
	}
}

// ============================================================================
//  CreateNotification 测试
// ============================================================================

func TestCreateNotification_Success(t *testing.T) {
	repo, cleanup := setupCreateTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	now := time.Now()
	n := &model.Notification{
		ID:           "test_create_notif",
		Type:         "channel_disconnected",
		Severity:     "critical",
		Title:        "Channel Lost",
		Message:      "Channel chan_1 disconnected unexpectedly",
		Source:       "channel",
		ChannelID:    "chan_1",
		ScenarioID:   "",
		Metadata:     map[string]any{"reconnect_count": 3},
		Acknowledged: false,
		CreatedAt:    now,
	}

	if err := repo.CreateNotification(ctx, n); err != nil {
		t.Fatalf("CreateNotification failed: %v", err)
	}

	got, err := repo.GetNotification(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNotification after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetNotification returned nil after create")
	}
	if got.Type != "channel_disconnected" {
		t.Errorf("type = %q, want %q", got.Type, "channel_disconnected")
	}
	if got.Severity != "critical" {
		t.Errorf("severity = %q, want %q", got.Severity, "critical")
	}
	if got.Title != "Channel Lost" {
		t.Errorf("title = %q, want %q", got.Title, "Channel Lost")
	}
	if got.Message != "Channel chan_1 disconnected unexpectedly" {
		t.Errorf("message = %q", got.Message)
	}
	if got.Source != "channel" {
		t.Errorf("source = %q, want %q", got.Source, "channel")
	}
	if got.Acknowledged != false {
		t.Errorf("acknowledged = %v, want false", got.Acknowledged)
	}
	if got.Metadata == nil || got.Metadata["reconnect_count"] != float64(3) {
		t.Errorf("metadata.reconnect_count = %v (type=%T), want 3",
			got.Metadata["reconnect_count"], got.Metadata["reconnect_count"])
	}
	// created_at 由调用方传入，CreateNotification 不会覆盖
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set (passed by caller)")
	}
	// acknowledged_at 应为 nil（未确认的通知）
	if got.AcknowledgedAt != nil {
		t.Errorf("acknowledged_at should be nil for unacknowledged notification, got %v", got.AcknowledgedAt)
	}
}
