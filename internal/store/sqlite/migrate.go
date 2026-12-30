package sqlite

const migrationV1 = `
CREATE TABLE IF NOT EXISTS scenarios (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT DEFAULT '',
    status      TEXT DEFAULT 'draft',
    channel_refs TEXT DEFAULT '[]',
    pipeline    TEXT DEFAULT '',
    tags        TEXT DEFAULT '[]',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS spatial_assets (
    id          TEXT PRIMARY KEY,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    points      TEXT NOT NULL,
    channel_id  TEXT DEFAULT '',
    metadata    TEXT DEFAULT '{}',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS channels (
    id          TEXT PRIMARY KEY,
    source      TEXT NOT NULL,
    profile     TEXT DEFAULT '',
    status      TEXT DEFAULT 'created',
    config      TEXT DEFAULT '{}',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS rules (
    id          TEXT PRIMARY KEY,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    enabled     INTEGER DEFAULT 1,
    definition  TEXT NOT NULL,
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS actions (
    id          TEXT PRIMARY KEY,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    params      TEXT DEFAULT '{}',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS scenario_channels (
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    channel_id  TEXT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    is_primary  INTEGER DEFAULT 0,
    profile     TEXT DEFAULT '',
    sort_order  INTEGER DEFAULT 0,
    PRIMARY KEY (scenario_id, channel_id)
);

CREATE INDEX IF NOT EXISTS idx_spatial_assets_scenario ON spatial_assets(scenario_id);
CREATE INDEX IF NOT EXISTS idx_rules_scenario ON rules(scenario_id);
CREATE INDEX IF NOT EXISTS idx_actions_scenario ON actions(scenario_id);
CREATE INDEX IF NOT EXISTS idx_scenario_channels_scenario ON scenario_channels(scenario_id);
`

const migrationV2 = `
ALTER TABLE channels ADD COLUMN width INTEGER DEFAULT 0;
ALTER TABLE channels ADD COLUMN height INTEGER DEFAULT 0;
`

const migrationV3 = `
CREATE TABLE IF NOT EXISTS rules_v2 (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    enabled     INTEGER DEFAULT 1,
    definition  TEXT NOT NULL,
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS rule_scenarios (
    rule_id     TEXT NOT NULL REFERENCES rules_v2(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, scenario_id)
);

CREATE INDEX IF NOT EXISTS idx_rule_scenarios_rule ON rule_scenarios(rule_id);
CREATE INDEX IF NOT EXISTS idx_rule_scenarios_scenario ON rule_scenarios(scenario_id);

INSERT OR IGNORE INTO rules_v2 (id, name, enabled, definition, created_at, updated_at)
    SELECT id, name, enabled, definition, created_at, updated_at FROM rules;
`

const migrationV4 = `
ALTER TABLE channels ADD COLUMN roi TEXT DEFAULT '';
`

const migrationV5 = `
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

CREATE INDEX IF NOT EXISTS idx_subscriber_configs_type ON subscriber_configs(type);
CREATE INDEX IF NOT EXISTS idx_subscriber_configs_enabled ON subscriber_configs(enabled);
`

const migrationV6 = `
CREATE TABLE IF NOT EXISTS models (
    id             TEXT PRIMARY KEY,
    type           TEXT NOT NULL,
    model_path     TEXT NOT NULL,
    onnx_lib_path  TEXT NOT NULL,
    use_cuda       INTEGER DEFAULT 1,
    num_threads    INTEGER DEFAULT 1,
    conf_threshold REAL DEFAULT 0.45,
    iou_threshold  REAL DEFAULT 0.5,
    input_size     INTEGER DEFAULT 640,
    num_classes    INTEGER DEFAULT 80,
    classes        TEXT DEFAULT '[]',
    half           INTEGER DEFAULT 1,
    segmentation   INTEGER DEFAULT 0,
    task           TEXT DEFAULT 'detect',
    description    TEXT DEFAULT '',
    created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS profiles (
    name           TEXT PRIMARY KEY,
    description    TEXT DEFAULT '',
    model_key      TEXT DEFAULT '',
    target_fps     INTEGER,
    pipeline       TEXT DEFAULT '{}',
    dsl_rules      TEXT DEFAULT '[]',
    graph          TEXT DEFAULT '',
    created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
);
`

const migrationV7 = `
ALTER TABLE scenarios ADD COLUMN channel_bindings TEXT DEFAULT '';
ALTER TABLE scenarios ADD COLUMN default_pipeline TEXT DEFAULT '';
`

const migrationV8 = `
CREATE TABLE IF NOT EXISTS actions_v2 (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    params      TEXT DEFAULT '{}',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS action_scenarios (
    action_id   TEXT NOT NULL REFERENCES actions_v2(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (action_id, scenario_id)
);

CREATE INDEX IF NOT EXISTS idx_action_scenarios_action ON action_scenarios(action_id);
CREATE INDEX IF NOT EXISTS idx_action_scenarios_scenario ON action_scenarios(scenario_id);

INSERT OR IGNORE INTO actions_v2 (id, name, type, params, created_at, updated_at)
    SELECT id, name, type, params, created_at, updated_at FROM actions;
`

const migrationV9 = `
CREATE TABLE IF NOT EXISTS ai_global_config (
    key           TEXT PRIMARY KEY,
    value         TEXT NOT NULL,
    updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
);
`

const migrationV10 = `
CREATE TABLE IF NOT EXISTS rules_new (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    enabled     INTEGER DEFAULT 1,
    channel_id  TEXT DEFAULT '',
    definition  TEXT NOT NULL,
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO rules_new (id, name, enabled, channel_id, definition, created_at, updated_at)
    SELECT r.id, r.name, r.enabled, COALESCE(json_extract(r.definition, '$.channel_id'), '') AS channel_id, r.definition, r.created_at, r.updated_at
    FROM rules_v2 r;

INSERT OR IGNORE INTO rules_new (id, name, enabled, channel_id, definition, created_at, updated_at)
    SELECT r.id, r.name, r.enabled, COALESCE(json_extract(r.definition, '$.channel_id'), '') AS channel_id, r.definition, r.created_at, r.updated_at
    FROM rules r
    WHERE r.id NOT IN (SELECT id FROM rules_new);

INSERT OR IGNORE INTO rule_scenarios (rule_id, scenario_id)
    SELECT r.id, r.scenario_id FROM rules r
    WHERE r.scenario_id IS NOT NULL AND r.scenario_id != ''
      AND r.id NOT IN (SELECT rule_id FROM rule_scenarios WHERE scenario_id = r.scenario_id);

CREATE TABLE IF NOT EXISTS rule_scenarios_saved AS SELECT * FROM rule_scenarios;

DROP TABLE IF EXISTS rule_scenarios;
DROP TABLE IF EXISTS rules;
DROP TABLE IF EXISTS rules_v2;
ALTER TABLE rules_new RENAME TO rules;

CREATE INDEX IF NOT EXISTS idx_rules_channel ON rules(channel_id);

CREATE TABLE IF NOT EXISTS rule_scenarios (
    rule_id     TEXT NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, scenario_id)
);

CREATE INDEX IF NOT EXISTS idx_rule_scenarios_rule ON rule_scenarios(rule_id);
CREATE INDEX IF NOT EXISTS idx_rule_scenarios_scenario ON rule_scenarios(scenario_id);

INSERT OR IGNORE INTO rule_scenarios (rule_id, scenario_id) SELECT rule_id, scenario_id FROM rule_scenarios_saved;

DROP TABLE IF EXISTS rule_scenarios_saved;

CREATE TABLE IF NOT EXISTS actions_new (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    params      TEXT DEFAULT '{}',
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

INSERT OR IGNORE INTO actions_new (id, name, type, params, created_at, updated_at)
    SELECT id, name, type, params, created_at, updated_at FROM actions_v2;

INSERT OR IGNORE INTO actions_new (id, name, type, params, created_at, updated_at)
    SELECT id, name, type, params, created_at, updated_at FROM actions
    WHERE id NOT IN (SELECT id FROM actions_new);

INSERT OR IGNORE INTO action_scenarios (action_id, scenario_id)
    SELECT a.id, a.scenario_id FROM actions a
    WHERE a.scenario_id IS NOT NULL AND a.scenario_id != ''
      AND a.id NOT IN (SELECT action_id FROM action_scenarios WHERE scenario_id = a.scenario_id);

CREATE TABLE IF NOT EXISTS action_scenarios_saved AS SELECT * FROM action_scenarios;

DROP TABLE IF EXISTS action_scenarios;
DROP TABLE IF EXISTS actions;
DROP TABLE IF EXISTS actions_v2;
ALTER TABLE actions_new RENAME TO actions;

CREATE TABLE IF NOT EXISTS action_scenarios (
    action_id   TEXT NOT NULL REFERENCES actions(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (action_id, scenario_id)
);

CREATE INDEX IF NOT EXISTS idx_action_scenarios_action ON action_scenarios(action_id);
CREATE INDEX IF NOT EXISTS idx_action_scenarios_scenario ON action_scenarios(scenario_id);

INSERT OR IGNORE INTO action_scenarios (action_id, scenario_id) SELECT action_id, scenario_id FROM action_scenarios_saved;

DROP TABLE IF EXISTS action_scenarios_saved;
`

const migrationV11 = `
ALTER TABLE channels ADD COLUMN snapshot_at DATETIME DEFAULT '';
`

const migrationV12 = `
UPDATE models SET use_cuda = 0, onnx_lib_path = '' WHERE 1=1;
`

const migrationV13 = `
CREATE TABLE IF NOT EXISTS models_new (
    id             TEXT PRIMARY KEY,
    type           TEXT NOT NULL,
    model_path     TEXT NOT NULL,
    num_threads    INTEGER DEFAULT 1,
    conf_threshold REAL DEFAULT 0.45,
    iou_threshold  REAL DEFAULT 0.5,
    input_size     INTEGER DEFAULT 640,
    num_classes    INTEGER DEFAULT 80,
    classes        TEXT DEFAULT '[]',
    half           INTEGER DEFAULT 1,
    segmentation   INTEGER DEFAULT 0,
    task           TEXT DEFAULT 'detect',
    description    TEXT DEFAULT '',
    created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO models_new (id, type, model_path, num_threads, conf_threshold, iou_threshold, input_size, num_classes, classes, half, segmentation, task, description, created_at, updated_at)
SELECT id, type, model_path, num_threads, conf_threshold, iou_threshold, input_size, num_classes, classes, half, segmentation, task, description, created_at, updated_at
FROM models;

DROP TABLE models;
ALTER TABLE models_new RENAME TO models;
`

type migrationEntry struct {
	version int
	sql     string
}

var migrationList = []migrationEntry{
	{1, migrationV1},
	{2, migrationV2},
	{3, migrationV3},
	{4, migrationV4},
	{5, migrationV5},
	{6, migrationV6},
	{7, migrationV7},
	{8, migrationV8},
	{9, migrationV9},
	{10, migrationV10},
	{11, migrationV11},
	{12, migrationV12},
	{13, migrationV13},
	{14, migrationV14},
	{15, migrationV15},
	{16, migrationV16},
	{17, migrationV17},
	{18, migrationV18},
	{19, migrationV19},
	{20, migrationV20},
	{21, migrationV21},
	{22, migrationV22},
	{23, migrationV23},
	{24, migrationV24},
	{25, migrationV25},
	{26, migrationV26},
	{27, migrationV27},
	{28, migrationV28},
	{29, migrationV29},
}

const migrationV14 = `
CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    display_name  TEXT DEFAULT '',
    role          TEXT DEFAULT 'viewer',
    status        TEXT DEFAULT 'active',
    last_login_at DATETIME DEFAULT NULL,
    created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users(username);
CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);
`

const migrationV15 = `
CREATE TABLE IF NOT EXISTS system_configs (
    id          TEXT PRIMARY KEY,
    category    TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    value_type  TEXT DEFAULT 'string',
    description TEXT DEFAULT '',
    is_public   INTEGER DEFAULT 0,
    sort_order  INTEGER DEFAULT 0,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(category, key)
);

CREATE INDEX IF NOT EXISTS idx_system_configs_category ON system_configs(category);
`

const migrationV16 = `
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

CREATE INDEX IF NOT EXISTS idx_integrations_type ON integrations(type);
CREATE INDEX IF NOT EXISTS idx_integrations_status ON integrations(status);
`

const migrationV17 = `
ALTER TABLE models ADD COLUMN enabled INTEGER DEFAULT 1;

-- Set well-known built-in models as enabled, others as disabled
UPDATE models SET enabled = 1 WHERE id IN ('default', 'pose', 'seg', 'vehicle');
UPDATE models SET enabled = 0 WHERE id NOT IN ('default', 'pose', 'seg', 'vehicle');
`

const migrationV18 = `
CREATE TABLE IF NOT EXISTS scene_packages (
    id             TEXT PRIMARY KEY,
    pkg_id         TEXT NOT NULL,
    name           TEXT NOT NULL,
    version        TEXT NOT NULL,
    schema_version TEXT NOT NULL DEFAULT '1.0',
    manifest       TEXT NOT NULL,
    status         TEXT DEFAULT 'imported',
    file_path      TEXT DEFAULT '',
    checksum       TEXT DEFAULT '',
    created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(pkg_id, version)
);

CREATE INDEX IF NOT EXISTS idx_scene_packages_pkg_id ON scene_packages(pkg_id);
`

const migrationV19 = `
ALTER TABLE scene_packages ADD COLUMN description TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN author TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN tags TEXT DEFAULT '[]';
`

const migrationV20 = `
ALTER TABLE scene_packages ADD COLUMN category TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN thumbnail TEXT DEFAULT '';
`

const migrationV21 = `
CREATE TABLE IF NOT EXISTS notifications (
    id              TEXT PRIMARY KEY,
    type            TEXT NOT NULL,
    severity        TEXT NOT NULL DEFAULT 'info',
    title           TEXT NOT NULL,
    message         TEXT NOT NULL DEFAULT '',
    source          TEXT NOT NULL DEFAULT '',
    channel_id      TEXT NOT NULL DEFAULT '',
    scenario_id     TEXT NOT NULL DEFAULT '',
    metadata        TEXT NOT NULL DEFAULT '',
    acknowledged    INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL,
    acknowledged_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_notifications_type ON notifications(type);
CREATE INDEX IF NOT EXISTS idx_notifications_severity ON notifications(severity);
CREATE INDEX IF NOT EXISTS idx_notifications_source ON notifications(source);
CREATE INDEX IF NOT EXISTS idx_notifications_channel_id ON notifications(channel_id);
CREATE INDEX IF NOT EXISTS idx_notifications_created_at ON notifications(created_at);
CREATE INDEX IF NOT EXISTS idx_notifications_acknowledged ON notifications(acknowledged);
`

const migrationV22 = `
ALTER TABLE users ADD COLUMN password_change_required INTEGER DEFAULT 0;
`

const migrationV23 = `
ALTER TABLE channels ADD COLUMN desired_status TEXT NOT NULL DEFAULT 'running';

-- 回填：desired_status 与 status 一致；历史 online/offline 统一为 stopped
UPDATE channels SET desired_status = 'stopped' WHERE status IN ('online', 'offline', 'stopped');
UPDATE channels SET desired_status = 'running' WHERE status IN ('running', 'created');
UPDATE channels SET desired_status = 'stopped' WHERE status = 'failed';

-- 修复历史遗留值与瞬态残留
UPDATE channels SET status = 'stopped' WHERE status IN ('online', 'offline', 'starting', 'stopping');

CREATE INDEX IF NOT EXISTS idx_channels_desired_status ON channels(desired_status);
`

const migrationV24 = `
-- 删除 V1 遗留的死表 scenario_channels（全仓库无任何代码引用，FK 可能干扰级联删除）
DROP TABLE IF EXISTS scenario_channels;
`

const migrationV25 = `
ALTER TABLE profiles ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
`

const migrationV26 = `
ALTER TABLE scene_packages ADD COLUMN is_builtin INTEGER DEFAULT 0;
`

// P2: 为 models 表新增 int8 量化标记列，与 half 对称，标记 INT8 量化模型。
// ONNX Runtime 原生支持 QDQ 量化模型加载，无需额外推理路径。
const migrationV27 = `
ALTER TABLE models ADD COLUMN int8 INTEGER DEFAULT 0;
`

// V28: profiles 表新增 pipeline_dag 列（Manifest v2.0 canonical DAG 原始 JSON）。
const migrationV28 = `
ALTER TABLE profiles ADD COLUMN pipeline_dag TEXT;
`

// V29: instances segmentation mask threshold moved into ModelConfig so the
// stored model record is the single source of truth (default 0.5 = engine
// DefaultSegConfig).
const migrationV29 = `
ALTER TABLE models ADD COLUMN mask_threshold REAL DEFAULT 0.5;
`
