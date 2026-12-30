package common

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── Test Helpers ───────────────────────────────────────

// setupSQLiteRepo 创建内存 SQLite 数据库、运行迁移、返回 Repository。
func setupSQLiteRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	_, _ = db.Exec("PRAGMA foreign_keys=ON")

	// 应用所有迁移
	for _, m := range allMigrations() {
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatalf("migration v%d failed: %v", m.Version, err)
		}
		// 记录迁移版本
		_, _ = db.Exec("INSERT INTO schema_migrations (version) VALUES (?)", m.Version)
	}

	repo := NewRepository(db, SQLiteDialect{}).
		WithSQLiteTime(ParseSQLiteTime, FormatSQLiteTime)
	return repo
}

// allMigrations 返回测试用的完整迁移列表（复制自 sqlite/migrate.go）。
func allMigrations() []Migration {
	list := make([]Migration, 0, len(testMigrations))
	for _, e := range testMigrations {
		list = append(list, Migration{Version: e.version, SQL: e.sql})
	}
	return list
}

type testMigrationEntry struct {
	version int
	sql     string
}

var testMigrations = []testMigrationEntry{
	{1, `CREATE TABLE IF NOT EXISTS scenarios (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT DEFAULT '',
		status TEXT DEFAULT 'draft', channel_refs TEXT DEFAULT '[]',
		channel_bindings TEXT DEFAULT '', pipeline TEXT DEFAULT '',
		default_pipeline TEXT DEFAULT '', tags TEXT DEFAULT '[]',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS spatial_assets (
		id TEXT PRIMARY KEY, scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
		name TEXT NOT NULL, type TEXT NOT NULL, points TEXT NOT NULL,
		channel_id TEXT DEFAULT '', metadata TEXT DEFAULT '{}',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS channels (
		id TEXT PRIMARY KEY, source TEXT NOT NULL, profile TEXT DEFAULT '',
		status TEXT DEFAULT 'created', config TEXT DEFAULT '{}',
		roi TEXT DEFAULT '', width INTEGER DEFAULT 0, height INTEGER DEFAULT 0,
		snapshot_at DATETIME DEFAULT '', desired_status TEXT DEFAULT 'running',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS rules (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, enabled INTEGER DEFAULT 1,
		channel_id TEXT DEFAULT '', definition TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS rule_scenarios (
		rule_id TEXT NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
		scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
		PRIMARY KEY (rule_id, scenario_id)
	);
	CREATE TABLE IF NOT EXISTS actions (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL,
		params TEXT DEFAULT '{}',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS action_scenarios (
		action_id TEXT NOT NULL REFERENCES actions(id) ON DELETE CASCADE,
		scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
		PRIMARY KEY (action_id, scenario_id)
	);
	CREATE TABLE IF NOT EXISTS subscriber_configs (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL,
		enabled INTEGER DEFAULT 1, config TEXT DEFAULT '{}',
		event_types TEXT DEFAULT '[]', channels TEXT DEFAULT '[]',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS models (
		id TEXT PRIMARY KEY, type TEXT NOT NULL, model_path TEXT NOT NULL,
		num_threads INTEGER DEFAULT 1, conf_threshold REAL DEFAULT 0.45,
		iou_threshold REAL DEFAULT 0.5, input_size INTEGER DEFAULT 640,
		num_classes INTEGER DEFAULT 80, classes TEXT DEFAULT '[]',
		half INTEGER DEFAULT 1, int8 INTEGER DEFAULT 0,
		segmentation INTEGER DEFAULT 0,
		task TEXT DEFAULT 'detect', description TEXT DEFAULT '',
		enabled INTEGER DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS profiles (
		name TEXT PRIMARY KEY, description TEXT DEFAULT '',
		model_key TEXT DEFAULT '', target_fps INTEGER,
		pipeline TEXT DEFAULT '{}', dsl_rules TEXT DEFAULT '[]',
		graph TEXT DEFAULT '', version INTEGER DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE,
		password_hash TEXT NOT NULL, display_name TEXT DEFAULT '',
		role TEXT DEFAULT 'viewer', status TEXT DEFAULT 'active',
		last_login_at DATETIME DEFAULT NULL, password_change_required INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS system_configs (
		id TEXT PRIMARY KEY, category TEXT NOT NULL, key TEXT NOT NULL,
		value TEXT NOT NULL, value_type TEXT DEFAULT 'string',
		description TEXT DEFAULT '', is_public INTEGER DEFAULT 0,
		sort_order INTEGER DEFAULT 0, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(category, key)
	);
	CREATE TABLE IF NOT EXISTS integrations (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL,
		status TEXT DEFAULT 'inactive', description TEXT DEFAULT '',
		config TEXT DEFAULT '{}', subscriptions TEXT DEFAULT '[]',
		tags TEXT DEFAULT '[]',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS scene_packages (
		id TEXT PRIMARY KEY, pkg_id TEXT NOT NULL, name TEXT NOT NULL,
		version TEXT NOT NULL, schema_version TEXT DEFAULT '1.0',
		manifest TEXT NOT NULL, status TEXT DEFAULT 'imported',
		file_path TEXT DEFAULT '', checksum TEXT DEFAULT '',
		description TEXT DEFAULT '', author TEXT DEFAULT '',
		tags TEXT DEFAULT '[]', category TEXT DEFAULT '',
		thumbnail TEXT DEFAULT '', is_builtin INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(pkg_id, version)
	);
	CREATE TABLE IF NOT EXISTS notifications (
		id TEXT PRIMARY KEY, type TEXT NOT NULL, severity TEXT DEFAULT 'info',
		title TEXT NOT NULL, message TEXT DEFAULT '', source TEXT DEFAULT '',
		channel_id TEXT DEFAULT '', scenario_id TEXT DEFAULT '',
		metadata TEXT DEFAULT '', acknowledged INTEGER DEFAULT 0,
		created_at DATETIME NOT NULL, acknowledged_at DATETIME
	);
	CREATE TABLE IF NOT EXISTS ai_global_config (
		key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY);
	CREATE INDEX IF NOT EXISTS idx_spatial_assets_scenario ON spatial_assets(scenario_id);
	CREATE INDEX IF NOT EXISTS idx_rule_scenarios_rule ON rule_scenarios(rule_id);
	CREATE INDEX IF NOT EXISTS idx_rule_scenarios_scenario ON rule_scenarios(scenario_id);
	CREATE INDEX IF NOT EXISTS idx_action_scenarios_action ON action_scenarios(action_id);
	CREATE INDEX IF NOT EXISTS idx_action_scenarios_scenario ON action_scenarios(scenario_id);
	CREATE INDEX IF NOT EXISTS idx_subscriber_configs_type ON subscriber_configs(type);
	CREATE INDEX IF NOT EXISTS idx_integrations_type ON integrations(type);
	CREATE INDEX IF NOT EXISTS idx_notifications_type ON notifications(type);
	CREATE INDEX IF NOT EXISTS idx_notifications_created_at ON notifications(created_at);`},
	// V28: profiles 表新增 pipeline_dag 列（与 sqlite/migrate.go migrationV28 对齐）
	{28, `ALTER TABLE profiles ADD COLUMN pipeline_dag TEXT;`},
	// V29: models 表新增 mask_threshold 列（与 sqlite/migrate.go migrationV29 对齐）
	{29, `ALTER TABLE models ADD COLUMN mask_threshold REAL DEFAULT 0.5;`},
}

// ─── Migrator ─────────────────────────────────────────

func TestMigrator_Run(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer db.Close()

	migrations := []Migration{
		{Version: 1, SQL: "CREATE TABLE foo (id INTEGER PRIMARY KEY, val TEXT)"},
		{Version: 2, SQL: "ALTER TABLE foo ADD COLUMN extra TEXT DEFAULT ''"},
	}

	migrator := NewMigrator(db, migrations, "?")
	if err := migrator.Run(); err != nil {
		t.Fatalf("Migrator.Run failed: %v", err)
	}

	// 验证 schema_migrations 表已创建且有 2 条记录
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 migration records, got %d", count)
	}
}

func TestMigrator_Run_Idempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer db.Close()

	migrations := []Migration{
		{Version: 1, SQL: "CREATE TABLE foo (id INTEGER PRIMARY KEY, val TEXT)"},
	}

	migrator := NewMigrator(db, migrations, "?")
	if err := migrator.Run(); err != nil {
		t.Fatalf("first Run failed: %v", err)
	}
	// 第二次运行不应出错（已有 v1 记录应跳过）
	if err := migrator.Run(); err != nil {
		t.Fatalf("second Run should be idempotent: %v", err)
	}

	var count int
	_ = db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if count != 1 {
		t.Errorf("expected 1 migration record after idempotent run, got %d", count)
	}
}

func TestMigrator_Run_InvalidSQL(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer db.Close()

	migrations := []Migration{
		{Version: 1, SQL: "INVALID SQL STATEMENT"},
	}
	migrator := NewMigrator(db, migrations, "?")
	if err := migrator.Run(); err == nil {
		t.Error("expected error for invalid migration SQL")
	}
}

// ─── Scenario (List) ─────────────────────────────────

func TestScenario_List(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	sc1 := &model.Scenario{ID: "sc_list_1", Name: "First", Status: "draft"}
	sc2 := &model.Scenario{ID: "sc_list_2", Name: "Second", Status: "active"}
	if err := repo.CreateScenario(ctx, sc1); err != nil {
		t.Fatalf("CreateScenario 1 failed: %v", err)
	}
	if err := repo.CreateScenario(ctx, sc2); err != nil {
		t.Fatalf("CreateScenario 2 failed: %v", err)
	}

	// ListAllScenarioIDs (if available) or direct query
	// Verify via sqlite_test scenario, but here we test repo's ListScenario directly
	// Note: there's no direct ListScenario on Repository level.
	// Instead, we test the scanning and parsing through GetScenario.
	for _, id := range []string{"sc_list_1", "sc_list_2"} {
		got, err := repo.GetScenario(ctx, id)
		if err != nil {
			t.Fatalf("GetScenario(%s) failed: %v", id, err)
		}
		if got.ID != id {
			t.Errorf("expected ID=%s, got %s", id, got.ID)
		}
	}
}

// ─── Channel (List + Patch) ──────────────────────────

func TestChannel_ListAndPatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	ch1 := &model.ChannelRecord{ID: "ch_lp_1", Source: "rtsp://1", Status: "created"}
	ch2 := &model.ChannelRecord{ID: "ch_lp_2", Source: "rtsp://2", Status: "running"}
	if err := repo.SaveChannel(ctx, ch1); err != nil {
		t.Fatalf("SaveChannel 1 failed: %v", err)
	}
	if err := repo.SaveChannel(ctx, ch2); err != nil {
		t.Fatalf("SaveChannel 2 failed: %v", err)
	}

	// ListChannels
	list, err := repo.ListChannels(ctx)
	if err != nil {
		t.Fatalf("ListChannels failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListChannels count = %d, want 2", len(list))
	}

	// PatchChannelStatus
	if err := repo.PatchChannelStatus(ctx, "ch_lp_1", "stopped"); err != nil {
		t.Fatalf("PatchChannelStatus failed: %v", err)
	}
	got, _ := repo.GetChannel(ctx, "ch_lp_1")
	if got.Status != "stopped" {
		t.Errorf("status after patch = %q, want %q", got.Status, "stopped")
	}

	// PatchChannelDesiredStatus
	if err := repo.PatchChannelDesiredStatus(ctx, "ch_lp_1", "running"); err != nil {
		t.Fatalf("PatchChannelDesiredStatus failed: %v", err)
	}
	got2, _ := repo.GetChannel(ctx, "ch_lp_1")
	if got2.DesiredStatus != "running" {
		t.Errorf("desired_status after patch = %q, want %q", got2.DesiredStatus, "running")
	}

	// PatchChannelResolution
	if err := repo.PatchChannelResolution(ctx, "ch_lp_1", 1920, 1080); err != nil {
		t.Fatalf("PatchChannelResolution failed: %v", err)
	}
	got3, _ := repo.GetChannel(ctx, "ch_lp_1")
	if got3.Width != 1920 || got3.Height != 1080 {
		t.Errorf("resolution = %dx%d, want 1920x1080", got3.Width, got3.Height)
	}

	// Patch nonexistent channel should error
	if err := repo.PatchChannelStatus(ctx, "nonexistent", "stopped"); err == nil {
		t.Error("PatchChannelStatus on nonexistent channel should error")
	}
}

func TestChannel_InsertAndUpdate(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	ch := &model.ChannelRecord{ID: "ch_iu_1", Source: "rtsp://insert", Status: "created"}
	if err := repo.InsertChannel(ctx, ch); err != nil {
		t.Fatalf("InsertChannel failed: %v", err)
	}
	// Duplicate InsertChannel should error
	if err := repo.InsertChannel(ctx, ch); err == nil {
		t.Error("InsertChannel duplicate should error")
	}
	// UpdateChannel
	ch.Source = "rtsp://updated"
	if err := repo.UpdateChannel(ctx, ch); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}
	got, _ := repo.GetChannel(ctx, ch.ID)
	if got.Source != "rtsp://updated" {
		t.Errorf("source after update = %q", got.Source)
	}
}

func TestChannel_DeleteCascade(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	// Create scenario + channel + binding
	sc := &model.Scenario{ID: "sc_dc_1", Name: "Delete Cascade", Status: "draft"}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}
	ch := &model.ChannelRecord{ID: "ch_dc_1", Source: "rtsp://dc", Status: "created"}
	if err := repo.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}

	// DeleteChannelCascade
	if err := repo.DeleteChannelCascade(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannelCascade failed: %v", err)
	}
	got, _ := repo.GetChannel(ctx, ch.ID)
	if got != nil {
		t.Error("channel should be deleted")
	}
}

// ─── Rule (List + Associate) ─────────────────────────

func TestRule_ListAndAssociations(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_rule_2", Name: "Rule Test", Status: "draft"}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	r1 := &model.RuleDef{ID: "rule_list_1", Name: "Rule 1", Enabled: true,
		Trigger: model.RuleTrigger{Event: "motion"}}
	r2 := &model.RuleDef{ID: "rule_list_2", Name: "Rule 2", Enabled: false,
		Trigger: model.RuleTrigger{Event: "intrusion"}}
	if err := repo.SaveRule(ctx, r1); err != nil {
		t.Fatalf("SaveRule 1 failed: %v", err)
	}
	if err := repo.SaveRule(ctx, r2); err != nil {
		t.Fatalf("SaveRule 2 failed: %v", err)
	}

	// ListRules
	all, err := repo.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules failed: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("ListRules count = %d, want 2", len(all))
	}

	// AssociateRuleWithScenario
	if err := repo.AssociateRuleWithScenario(ctx, r1.ID, sc.ID); err != nil {
		t.Fatalf("AssociateRuleWithScenario failed: %v", err)
	}

	// ListRulesByScenario
	rules, err := repo.ListRulesByScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListRulesByScenario failed: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != r1.ID {
		t.Errorf("ListRulesByScenario = %v, want [rule_list_1]", ruleIDs(rules))
	}

	// ListScenarioRuleIDs
	ids, err := repo.ListScenarioRuleIDs(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListScenarioRuleIDs failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != r1.ID {
		t.Errorf("ListScenarioRuleIDs = %v, want [rule_list_1]", ids)
	}

	// ListRuleScenarios
	scIDs, err := repo.ListRuleScenarios(ctx, r1.ID)
	if err != nil {
		t.Fatalf("ListRuleScenarios failed: %v", err)
	}
	if len(scIDs) != 1 || scIDs[0] != sc.ID {
		t.Errorf("ListRuleScenarios = %v, want [%s]", scIDs, sc.ID)
	}

	// DissociateRuleFromScenario
	if err := repo.DissociateRuleFromScenario(ctx, r1.ID, sc.ID); err != nil {
		t.Fatalf("DissociateRuleFromScenario failed: %v", err)
	}
	rules2, _ := repo.ListRulesByScenario(ctx, sc.ID)
	if len(rules2) != 0 {
		t.Errorf("after dissociation, rules = %d, want 0", len(rules2))
	}
}

func ruleIDs(rules []*model.RuleDef) []string {
	ids := make([]string, len(rules))
	for i, r := range rules {
		ids[i] = r.ID
	}
	return ids
}

// ─── Action (List + Associate) ───────────────────────

func TestAction_ListAndAssociations(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_act_1", Name: "Action Test", Status: "draft"}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	a1 := &model.ActionDef{ID: "act_1", Name: "Action 1", Type: "webhook"}
	a2 := &model.ActionDef{ID: "act_2", Name: "Action 2", Type: "mqtt"}
	if err := repo.SaveAction(ctx, a1); err != nil {
		t.Fatalf("SaveAction 1 failed: %v", err)
	}
	if err := repo.SaveAction(ctx, a2); err != nil {
		t.Fatalf("SaveAction 2 failed: %v", err)
	}

	// ListActions
	all, err := repo.ListActions(ctx)
	if err != nil {
		t.Fatalf("ListActions failed: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("ListActions count = %d, want 2", len(all))
	}

	// AssociateActionWithScenario
	if err := repo.AssociateActionWithScenario(ctx, a1.ID, sc.ID); err != nil {
		t.Fatalf("AssociateActionWithScenario failed: %v", err)
	}

	// ListActionsByScenario
	actions, err := repo.ListActionsByScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListActionsByScenario failed: %v", err)
	}
	if len(actions) != 1 || actions[0].ID != a1.ID {
		t.Errorf("ListActionsByScenario = %v, want [act_1]", actionIDs(actions))
	}

	// ListScenarioActionIDs
	ids, err := repo.ListScenarioActionIDs(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListScenarioActionIDs failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != a1.ID {
		t.Errorf("ListScenarioActionIDs = %v, want [act_1]", ids)
	}

	// ListActionScenarios
	scIDs, err := repo.ListActionScenarios(ctx, a1.ID)
	if err != nil {
		t.Fatalf("ListActionScenarios failed: %v", err)
	}
	if len(scIDs) != 1 || scIDs[0] != sc.ID {
		t.Errorf("ListActionScenarios = %v, want [%s]", scIDs, sc.ID)
	}

	// DissociateActionFromScenario
	if err := repo.DissociateActionFromScenario(ctx, a1.ID, sc.ID); err != nil {
		t.Fatalf("DissociateActionFromScenario failed: %v", err)
	}
	actions2, _ := repo.ListActionsByScenario(ctx, sc.ID)
	if len(actions2) != 0 {
		t.Errorf("after dissociation, actions = %d, want 0", len(actions2))
	}
}

func actionIDs(actions []*model.ActionDef) []string {
	ids := make([]string, len(actions))
	for i, a := range actions {
		ids[i] = a.ID
	}
	return ids
}

// ─── SpatialAsset (List) ─────────────────────────────

func TestSpatialAsset_List(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_sa_1", Name: "Spatial Test", Status: "draft"}
	if err := repo.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	a1 := &model.SpatialAsset{ID: "sa_list_1", Name: "Zone 1", Type: "polygon",
		Points: []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}}}
	a2 := &model.SpatialAsset{ID: "sa_list_2", Name: "Zone 2", Type: "rectangle",
		Points: []model.Point{{X: 10, Y: 10}, {X: 50, Y: 50}}}
	if err := repo.CreateSpatialAsset(ctx, sc.ID, a1); err != nil {
		t.Fatalf("CreateSpatialAsset 1 failed: %v", err)
	}
	if err := repo.CreateSpatialAsset(ctx, sc.ID, a2); err != nil {
		t.Fatalf("CreateSpatialAsset 2 failed: %v", err)
	}

	list, err := repo.ListSpatialAssets(ctx, sc.ID)
	if err != nil {
		t.Fatalf("ListSpatialAssets failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListSpatialAssets count = %d, want 2", len(list))
	}
}

// ─── Model (List + Patch) ────────────────────────────
