package common

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupSaveTestRepo 创建内存 SQLite 数据库，包含 rules 和 actions 表（Save* 测试专用）。
func setupSaveTestRepo(t *testing.T) (*Repository, func()) {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory sqlite: %v", err)
	}

	schema := `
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
//  SaveModel 测试
// ============================================================================

func TestSaveModel_Create(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:            "test_save_model",
		Type:          "yolo",
		ModelPath:     "/models/test.onnx",
		NumThreads:    4,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		MaskThreshold: 0.35,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0, 1, 2},
		Half:          true,
		Segmentation:  false,
		Task:          "detect",
		Description:   "Test model",
		Enabled:       true,
		CreatedAt:     time.Now().Add(-time.Second),
		UpdatedAt:     time.Now().Add(-time.Second),
	}

	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel create failed: %v", err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetModel returned nil after create")
	}
	if got.Type != m.Type {
		t.Errorf("type = %q, want %q", got.Type, m.Type)
	}
	if got.ModelPath != m.ModelPath {
		t.Errorf("model_path = %q, want %q", got.ModelPath, m.ModelPath)
	}
	if got.NumThreads != m.NumThreads {
		t.Errorf("num_threads = %d, want %d", got.NumThreads, m.NumThreads)
	}
	if got.ConfThreshold != m.ConfThreshold {
		t.Errorf("conf_threshold = %f, want %f", got.ConfThreshold, m.ConfThreshold)
	}
	if got.MaskThreshold != m.MaskThreshold {
		t.Errorf("mask_threshold = %f, want %f", got.MaskThreshold, m.MaskThreshold)
	}
	if got.Enabled != m.Enabled {
		t.Errorf("enabled = %v, want %v", got.Enabled, m.Enabled)
	}
	if len(got.Classes) != 3 || got.Classes[0] != 0 {
		t.Errorf("classes = %v, want [0 1 2]", got.Classes)
	}
}

func TestSaveModel_Upsert(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	m := &model.ModelRecord{
		ID:            "test_save_model_up",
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
		t.Fatalf("SaveModel initial: %v", err)
	}

	first, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after initial save: %v", err)
	}
	// 修改字段后再次 SaveModel（Upsert）
	m.ModelPath = "/models/updated.onnx"
	m.NumThreads = 8
	m.ConfThreshold = 0.25
	m.Classes = []int{0, 1, 2, 3}
	m.Task = "segment"
	m.Segmentation = true
	m.Enabled = false
	m.Description = "updated"

	if err := repo.SaveModel(ctx, m); err != nil {
		t.Fatalf("SaveModel upsert failed: %v", err)
	}

	got, err := repo.GetModel(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetModel after upsert: %v", err)
	}
	if got.ModelPath != "/models/updated.onnx" {
		t.Errorf("model_path = %q, want %q", got.ModelPath, "/models/updated.onnx")
	}
	if got.NumThreads != 8 {
		t.Errorf("num_threads = %d, want 8", got.NumThreads)
	}
	if got.ConfThreshold != 0.25 {
		t.Errorf("conf_threshold = %f, want 0.25", got.ConfThreshold)
	}
	if got.Enabled != false {
		t.Errorf("enabled = %v, want false", got.Enabled)
	}
	if got.Task != "segment" {
		t.Errorf("task = %q, want segment", got.Task)
	}
	if len(got.Classes) != 4 {
		t.Errorf("classes = %v, want 4 elements", got.Classes)
	}

	// created_at 不应被 upsert 覆盖
	if !got.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("created_at changed after upsert (before=%v, after=%v)", first.CreatedAt, got.CreatedAt)
	}
	// updated_at 应被刷新
	if !got.UpdatedAt.After(m.UpdatedAt) {
		t.Errorf("updated_at not refreshed after upsert")
	}
}

// ============================================================================
//  SaveProfile 测试
// ============================================================================

func TestSaveProfile_Create(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := &model.ProfileRecord{
		Name:        "test_save_profile",
		Description: "test profile",
		ModelKey:    "model_a",
		Version:     2,
		TargetFPS:   intPtr(25),
		Pipeline: &model.PipelineDef{
			Stages: []model.PipelineStageDef{
				{Name: "detect", Enabled: true},
			},
		},
		DSLRules:  []any{},
		Graph:     "simple",
		CreatedAt: time.Now().Add(-time.Second),
		UpdatedAt: time.Now().Add(-time.Second),
	}

	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile create failed: %v", err)
	}

	got, err := repo.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetProfile returned nil after create")
	}
	if got.Description != "test profile" {
		t.Errorf("description = %q", got.Description)
	}
	if got.ModelKey != "model_a" {
		t.Errorf("model_key = %q", got.ModelKey)
	}
	if got.TargetFPS == nil || *got.TargetFPS != 25 {
		t.Errorf("target_fps = %v, want 25", got.TargetFPS)
	}
	if got.Graph != "simple" {
		t.Errorf("graph = %q", got.Graph)
	}
	if got.Pipeline == nil || len(got.Pipeline.Stages) != 1 {
		t.Errorf("pipeline stages = %v, want 1 stage", got.Pipeline)
	}
	if got.Version != 2 {
		t.Errorf("version = %d, want 2", got.Version)
	}
}

func TestSaveProfile_Upsert(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	p := &model.ProfileRecord{
		Name:        "test_save_profile_up",
		Description: "original",
		ModelKey:    "model_a",
		TargetFPS:   intPtr(25),
		Pipeline:    &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "detect", Enabled: true}}},
		DSLRules:    []any{},
		Graph:       "simple",
		CreatedAt:   time.Now().Add(-time.Second),
		UpdatedAt:   time.Now().Add(-time.Second),
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile initial: %v", err)
	}

	first, err := repo.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile after initial: %v", err)
	}
	p.Description = "updated"
	p.ModelKey = "model_b"
	p.TargetFPS = intPtr(30)
	p.Graph = "advanced"
	p.DSLRules = []any{map[string]any{"rule": "custom"}}

	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile upsert failed: %v", err)
	}

	got, err := repo.GetProfile(ctx, p.Name)
	if err != nil {
		t.Fatalf("GetProfile after upsert: %v", err)
	}
	if got.Description != "updated" {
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

	// created_at 不应被 upsert 覆盖
	if !got.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("created_at changed after upsert (before=%v, after=%v)", first.CreatedAt, got.CreatedAt)
	}
	if !got.UpdatedAt.After(p.UpdatedAt) {
		t.Errorf("updated_at not refreshed after upsert")
	}
}

// ============================================================================
//  SaveUser 测试
// ============================================================================

func TestSaveUser_Create(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	u := &model.UserRecord{
		ID:           "test_save_user",
		Username:     "saveuser",
		PasswordHash: "hashed_password",
		DisplayName:  "Test User",
		Role:         "admin",
		Status:       "active",
		CreatedAt:    time.Now().Add(-time.Second),
		UpdatedAt:    time.Now().Add(-time.Second),
	}

	if err := repo.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser create failed: %v", err)
	}

	got, err := repo.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUser after create: %v", err)
	}
	if got.DisplayName != "Test User" {
		t.Errorf("display_name = %q", got.DisplayName)
	}
	if got.Role != "admin" {
		t.Errorf("role = %q", got.Role)
	}
	if got.Status != "active" {
		t.Errorf("status = %q", got.Status)
	}
	if got.LastLoginAt != nil {
		t.Errorf("last_login_at should be nil, got %v", got.LastLoginAt)
	}
	if got.PasswordChangeRequired {
		t.Errorf("password_change_required should be false")
	}
}

func TestSaveUser_Upsert(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	u := &model.UserRecord{
		ID:           "test_save_user_up",
		Username:     "saveuserup",
		PasswordHash: "original_hash",
		DisplayName:  "Original User",
		Role:         "viewer",
		Status:       "active",
		CreatedAt:    time.Now().Add(-time.Second),
		UpdatedAt:    time.Now().Add(-time.Second),
	}
	if err := repo.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser initial: %v", err)
	}

	first, err := repo.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUser after initial: %v", err)
	}
	u.DisplayName = "Updated User"
	u.Role = "admin"
	u.Status = "inactive"
	u.PasswordHash = "new_hash"
	now := time.Now()
	u.LastLoginAt = &now
	u.PasswordChangeRequired = true

	if err := repo.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser upsert failed: %v", err)
	}

	got, err := repo.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUser after upsert: %v", err)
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
	if got.LastLoginAt == nil {
		t.Error("last_login_at should be set after upsert")
	}
	if !got.PasswordChangeRequired {
		t.Error("password_change_required should be true after upsert")
	}

	// created_at 不应被 upsert 覆盖
	if !got.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("created_at changed after upsert (before=%v, after=%v)", first.CreatedAt, got.CreatedAt)
	}
	if !got.UpdatedAt.After(u.UpdatedAt) {
		t.Errorf("updated_at not refreshed after upsert")
	}
}

// ============================================================================
//  SaveRule 测试
// ============================================================================

func TestSaveRule_Create(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	rule := &model.RuleDef{
		ID:        "test_save_rule",
		Name:      "Test Rule",
		Enabled:   true,
		ChannelID: "chan_1",
		Trigger: model.RuleTrigger{
			Event: "object_detected",
		},
		When: model.RuleCondition{
			Fact:     "class",
			Operator: "==",
			Value:    "person",
		},
		Then: []model.ActionRef{
			{Action: "notify", Params: map[string]any{"severity": "high"}},
		},
	}

	if err := repo.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule create failed: %v", err)
	}

	got, err := repo.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetRule returned nil after create")
	}
	if got.Name != "Test Rule" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Enabled != true {
		t.Errorf("enabled = %v, want true", got.Enabled)
	}
	if got.Trigger.Event != "object_detected" {
		t.Errorf("trigger.event = %q", got.Trigger.Event)
	}
	if len(got.Then) != 1 || got.Then[0].Action != "notify" {
		t.Errorf("then = %+v, want notify action", got.Then)
	}
}

func TestSaveRule_Upsert(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	rule := &model.RuleDef{
		ID:        "test_save_rule_up",
		Name:      "Original Rule",
		Enabled:   true,
		ChannelID: "chan_1",
		Trigger: model.RuleTrigger{
			Event: "object_detected",
		},
		When: model.RuleCondition{
			Fact:     "class",
			Operator: "==",
			Value:    "person",
		},
		Then: []model.ActionRef{
			{Action: "log"},
		},
	}
	if err := repo.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule initial: %v", err)
	}

	// 修改字段后 upsert
	rule.Name = "Updated Rule"
	rule.Enabled = false
	rule.ChannelID = "chan_2"
	rule.Trigger.Event = "line_cross"
	rule.Then = []model.ActionRef{
		{Action: "notify", Params: map[string]any{"severity": "low"}},
		{Action: "record"},
	}

	// 记录初始时间用于比较
	initial, err := repo.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule before upsert: %v", err)
	}
	// 注意：GetRule 只返回 definition JSON，不返回 created_at/updated_at
	// 此处仅验证 RowAffected 不报错，字段已更新

	if err := repo.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule upsert failed: %v", err)
	}

	got, err := repo.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule after upsert: %v", err)
	}
	if got.Name != "Updated Rule" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Enabled != false {
		t.Errorf("enabled = %v, want false", got.Enabled)
	}
	if got.ChannelID != "chan_2" {
		t.Errorf("channel_id = %q", got.ChannelID)
	}
	if got.Trigger.Event != "line_cross" {
		t.Errorf("trigger.event = %q", got.Trigger.Event)
	}
	if len(got.Then) != 2 {
		t.Errorf("then length = %d, want 2", len(got.Then))
	}
	// 验证 definition 确实被更新（initial 是 upsert 前的值）
	if initial != nil && initial.Name == got.Name {
		t.Errorf("definition was not updated by upsert: name still %q", got.Name)
	}
}

// ============================================================================
//  SaveAction 测试
// ============================================================================

func TestSaveAction_Create(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	action := &model.ActionDef{
		ID:   "test_save_action",
		Name: "Notify Admin",
		Type: "webhook",
		Params: map[string]any{
			"url":      "https://hooks.example.com/alert",
			"method":   "POST",
			"template": "critical",
		},
	}

	if err := repo.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction create failed: %v", err)
	}

	got, err := repo.GetAction(ctx, action.ID)
	if err != nil {
		t.Fatalf("GetAction after create: %v", err)
	}
	if got == nil {
		t.Fatal("GetAction returned nil after create")
	}
	if got.Name != "Notify Admin" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Type != "webhook" {
		t.Errorf("type = %q", got.Type)
	}
	if got.Params == nil {
		t.Fatal("params should not be nil")
	}
	if got.Params["url"] != "https://hooks.example.com/alert" {
		t.Errorf("params.url = %v", got.Params["url"])
	}
	if got.Params["method"] != "POST" {
		t.Errorf("params.method = %v", got.Params["method"])
	}
}

func TestSaveAction_Upsert(t *testing.T) {
	repo, cleanup := setupSaveTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	action := &model.ActionDef{
		ID:   "test_save_action_up",
		Name: "Original Action",
		Type: "email",
		Params: map[string]any{
			"to":      "admin@example.com",
			"subject": "Alert",
		},
	}
	if err := repo.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction initial: %v", err)
	}

	// 修改字段后 upsert
	action.Name = "Updated Action"
	action.Type = "webhook"
	action.Params = map[string]any{
		"url":    "https://hooks.example.com/alert",
		"method": "POST",
	}

	if err := repo.SaveAction(ctx, action); err != nil {
		t.Fatalf("SaveAction upsert failed: %v", err)
	}

	got, err := repo.GetAction(ctx, action.ID)
	if err != nil {
		t.Fatalf("GetAction after upsert: %v", err)
	}
	if got.Name != "Updated Action" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Type != "webhook" {
		t.Errorf("type = %q", got.Type)
	}
	if got.Params["url"] != "https://hooks.example.com/alert" {
		t.Errorf("params.url = %v", got.Params["url"])
	}
	if got.Params["method"] != "POST" {
		t.Errorf("params.method = %v", got.Params["method"])
	}
}
