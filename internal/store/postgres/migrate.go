package postgres

const migrationV1 = `
CREATE TABLE IF NOT EXISTS scenarios (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT DEFAULT '',
    status      TEXT DEFAULT 'draft',
    channel_refs TEXT DEFAULT '[]',
    channel_bindings TEXT DEFAULT '',
    pipeline    TEXT DEFAULT '',
    default_pipeline TEXT DEFAULT '',
    tags        TEXT DEFAULT '[]',
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS spatial_assets (
    id          TEXT PRIMARY KEY,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    points      TEXT NOT NULL,
    channel_id  TEXT DEFAULT '',
    metadata    TEXT DEFAULT '{}',
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS channels (
    id          TEXT PRIMARY KEY,
    source      TEXT NOT NULL,
    profile     TEXT DEFAULT '',
    status      TEXT DEFAULT 'created',
    width       INTEGER DEFAULT 0,
    height      INTEGER DEFAULT 0,
    config      TEXT DEFAULT '{}',
    roi         TEXT DEFAULT '',
    snapshot_at TIMESTAMPTZ DEFAULT NULL,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS rules (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    enabled     BOOLEAN DEFAULT TRUE,
    channel_id  TEXT DEFAULT '',
    definition  TEXT NOT NULL,
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS rule_scenarios (
    rule_id     TEXT NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, scenario_id)
);

CREATE TABLE IF NOT EXISTS actions (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    params      TEXT DEFAULT '{}',
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS action_scenarios (
    action_id   TEXT NOT NULL REFERENCES actions(id) ON DELETE CASCADE,
    scenario_id TEXT NOT NULL REFERENCES scenarios(id) ON DELETE CASCADE,
    PRIMARY KEY (action_id, scenario_id)
);

CREATE TABLE IF NOT EXISTS subscriber_configs (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT NOT NULL,
    enabled     BOOLEAN DEFAULT TRUE,
    config      TEXT DEFAULT '{}',
    event_types TEXT DEFAULT '[]',
    channels    TEXT DEFAULT '[]',
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    updated_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS models (
    id             TEXT PRIMARY KEY,
    type           TEXT NOT NULL,
    model_path     TEXT NOT NULL,
    num_threads    INTEGER DEFAULT 1,
    conf_threshold REAL DEFAULT 0.45,
    iou_threshold  REAL DEFAULT 0.5,
    input_size     INTEGER DEFAULT 640,
    num_classes    INTEGER DEFAULT 80,
    classes        TEXT DEFAULT '[]',
    half           BOOLEAN DEFAULT FALSE,
    segmentation   BOOLEAN DEFAULT FALSE,
    task           TEXT DEFAULT 'detect',
    description    TEXT DEFAULT '',
    created_at     TIMESTAMPTZ DEFAULT NOW(),
    updated_at     TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS profiles (
    name           TEXT PRIMARY KEY,
    description    TEXT DEFAULT '',
    model_key      TEXT DEFAULT '',
    target_fps     INTEGER,
    pipeline       TEXT DEFAULT '{}',
    dsl_rules      TEXT DEFAULT '[]',
    graph          TEXT DEFAULT '',
    created_at     TIMESTAMPTZ DEFAULT NOW(),
    updated_at     TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ai_global_config (
    key           TEXT PRIMARY KEY,
    value         TEXT NOT NULL,
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY
);

CREATE INDEX IF NOT EXISTS idx_spatial_assets_scenario ON spatial_assets(scenario_id);
CREATE INDEX IF NOT EXISTS idx_rules_channel ON rules(channel_id);
CREATE INDEX IF NOT EXISTS idx_rule_scenarios_rule ON rule_scenarios(rule_id);
CREATE INDEX IF NOT EXISTS idx_rule_scenarios_scenario ON rule_scenarios(scenario_id);
CREATE INDEX IF NOT EXISTS idx_action_scenarios_action ON action_scenarios(action_id);
CREATE INDEX IF NOT EXISTS idx_action_scenarios_scenario ON action_scenarios(scenario_id);
CREATE INDEX IF NOT EXISTS idx_subscriber_configs_type ON subscriber_configs(type);
CREATE INDEX IF NOT EXISTS idx_subscriber_configs_enabled ON subscriber_configs(enabled);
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
}

const migrationV2 = `
CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    display_name  TEXT DEFAULT '',
    role          TEXT DEFAULT 'viewer',
    status        TEXT DEFAULT 'active',
    last_login_at TIMESTAMPTZ DEFAULT NULL,
    created_at    TIMESTAMPTZ DEFAULT NOW(),
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users(username);
CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);

CREATE TABLE IF NOT EXISTS system_configs (
    id          TEXT PRIMARY KEY,
    category    TEXT NOT NULL,
    key         TEXT NOT NULL,
    value       TEXT NOT NULL,
    value_type  TEXT DEFAULT 'string',
    description TEXT DEFAULT '',
    is_public   BOOLEAN DEFAULT FALSE,
    sort_order  INTEGER DEFAULT 0,
    updated_at  TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(category, key)
);

CREATE INDEX IF NOT EXISTS idx_system_configs_category ON system_configs(category);
`

const migrationV3 = `
CREATE TABLE IF NOT EXISTS integrations (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    type          TEXT NOT NULL,
    status        TEXT DEFAULT 'inactive',
    description   TEXT DEFAULT '',
    config        TEXT DEFAULT '{}',
    subscriptions TEXT DEFAULT '[]',
    tags          TEXT DEFAULT '[]',
    created_at    TIMESTAMPTZ DEFAULT NOW(),
    updated_at    TIMESTAMPTZ DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_integrations_type ON integrations(type);
CREATE INDEX IF NOT EXISTS idx_integrations_status ON integrations(status);
`

const migrationV4 = `
ALTER TABLE models ADD COLUMN IF NOT EXISTS enabled BOOLEAN DEFAULT TRUE;

-- Set well-known built-in models as enabled, others as disabled
UPDATE models SET enabled = TRUE WHERE id IN ('default', 'pose', 'seg', 'vehicle');
UPDATE models SET enabled = FALSE WHERE id NOT IN ('default', 'pose', 'seg', 'vehicle');
`

const migrationV5 = `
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
    created_at     TIMESTAMPTZ DEFAULT NOW(),
    updated_at     TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(pkg_id, version)
);

CREATE INDEX IF NOT EXISTS idx_scene_packages_pkg_id ON scene_packages(pkg_id);
`

const migrationV6 = `
ALTER TABLE scene_packages ADD COLUMN description TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN author TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN tags TEXT DEFAULT '[]';
`

const migrationV7 = `
ALTER TABLE scene_packages ADD COLUMN category TEXT DEFAULT '';
ALTER TABLE scene_packages ADD COLUMN thumbnail TEXT DEFAULT '';
`

const migrationV8 = `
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
    acknowledged    BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMP NOT NULL,
    acknowledged_at TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notifications_type ON notifications(type);
CREATE INDEX IF NOT EXISTS idx_notifications_severity ON notifications(severity);
CREATE INDEX IF NOT EXISTS idx_notifications_source ON notifications(source);
CREATE INDEX IF NOT EXISTS idx_notifications_channel_id ON notifications(channel_id);
CREATE INDEX IF NOT EXISTS idx_notifications_created_at ON notifications(created_at);
CREATE INDEX IF NOT EXISTS idx_notifications_acknowledged ON notifications(acknowledged);
`

const migrationV9 = `
ALTER TABLE users ADD COLUMN password_change_required BOOLEAN DEFAULT FALSE;
`

const migrationV10 = `
ALTER TABLE channels ADD COLUMN IF NOT EXISTS desired_status TEXT NOT NULL DEFAULT 'running';

-- 回填：desired_status 与 status 一致；历史 online/offline 统一为 stopped
UPDATE channels SET desired_status = 'stopped' WHERE status IN ('online', 'offline', 'stopped');
UPDATE channels SET desired_status = 'running' WHERE status IN ('running', 'created');
UPDATE channels SET desired_status = 'stopped' WHERE status = 'failed';

-- 修复历史遗留值与瞬态残留
UPDATE channels SET status = 'stopped' WHERE status IN ('online', 'offline', 'starting', 'stopping');

CREATE INDEX IF NOT EXISTS idx_channels_desired_status ON channels(desired_status);
`

const migrationV11 = `
-- 删除遗留的死表 scenario_channels（全仓库无任何代码引用，FK 可能干扰级联删除）
DROP TABLE IF EXISTS scenario_channels;
`

const migrationV12 = `
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1;
`

const migrationV13 = `
ALTER TABLE scene_packages ADD COLUMN IF NOT EXISTS is_builtin BOOLEAN DEFAULT FALSE;
`

const migrationV14 = `
ALTER TABLE models ADD COLUMN IF NOT EXISTS int8 BOOLEAN DEFAULT FALSE;
`

// V15: profiles 表新增 pipeline_dag 列（Manifest v2.0 canonical DAG 原始 JSON）。
const migrationV15 = `
ALTER TABLE profiles ADD COLUMN IF NOT EXISTS pipeline_dag TEXT;
`

// V16: instances segmentation mask threshold moved into ModelConfig
// (default 0.5 = engine DefaultSegConfig).
const migrationV16 = `
ALTER TABLE models ADD COLUMN IF NOT EXISTS mask_threshold REAL DEFAULT 0.5;
`
