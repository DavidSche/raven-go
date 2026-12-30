package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/store/common"
	"github.com/DavidSche/raven-go/internal/store/model"

	_ "modernc.org/sqlite"
)

type SQLiteStore struct {
	db   *sql.DB
	repo *common.Repository
}

func New(dsn string, walMode bool) (*SQLiteStore, error) {
	// 确保目录存在
	dir := filepath.Dir(dsn)
	if dir != "." && dir != "/" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	db.SetMaxOpenConns(1)

	if walMode {
		if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
			db.Close()
			return nil, fmt.Errorf("set wal mode: %w", err)
		}
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	s := &SQLiteStore{
		db: db,
		repo: common.NewRepository(db, common.SQLiteDialect{}).
			WithSQLiteTime(common.ParseSQLiteTime, func(t time.Time) string {
				return t.Format("2006-01-02 15:04:05.999999999")
			}),
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return s, nil
}

func (s *SQLiteStore) migrate() error {
	migrations := make([]common.Migration, len(migrationList))
	for i, m := range migrationList {
		migrations[i] = common.Migration{Version: m.version, SQL: m.sql}
	}
	migrator := common.NewMigrator(s.db, migrations, "?")
	return migrator.Run()
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) CreateScenario(ctx context.Context, sc *model.Scenario) error {
	if err := s.repo.CreateScenario(ctx, sc); err != nil {
		return err
	}
	for _, a := range sc.SpatialAssets {
		if err := s.CreateSpatialAsset(ctx, sc.ID, a); err != nil {
			return fmt.Errorf("insert spatial asset: %w", err)
		}
	}
	for _, r := range sc.Rules {
		if err := s.SaveRule(ctx, r); err != nil {
			return fmt.Errorf("insert rule: %w", err)
		}
		_ = s.AssociateRuleWithScenario(ctx, r.ID, sc.ID)
	}
	for _, a := range sc.Actions {
		if err := s.SaveAction(ctx, a); err != nil {
			return fmt.Errorf("insert action: %w", err)
		}
		_ = s.AssociateActionWithScenario(ctx, a.ID, sc.ID)
	}
	return nil
}

func (s *SQLiteStore) GetScenario(ctx context.Context, id string) (*model.Scenario, error) {
	sc, err := s.repo.GetScenario(ctx, id)
	if err != nil {
		return nil, err
	}
	assets, _ := s.ListSpatialAssets(ctx, id)
	sc.SpatialAssets = assets
	rules, _ := s.ListRulesByScenario(ctx, id)
	sc.Rules = rules
	actions, _ := s.ListActionsByScenario(ctx, id)
	sc.Actions = actions
	return sc, nil
}

func (s *SQLiteStore) ListScenarios(ctx context.Context) ([]*model.Scenario, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, status, channel_refs, channel_bindings, pipeline, default_pipeline, tags, created_at, updated_at FROM scenarios ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query scenarios: %w", err)
	}
	defer rows.Close()

	var result []*model.Scenario
	for rows.Next() {
		var sc model.Scenario
		var channelRefs, channelBindings, pipeline, defaultPipeline, tags string
		var createdAt, updatedAt string
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Description, &sc.Status, &channelRefs, &channelBindings, &pipeline, &defaultPipeline, &tags, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan scenario: %w", err)
		}
		if err := common.MustUnmarshal(channelRefs, &sc.ChannelRefs); err != nil {
			return nil, fmt.Errorf("unmarshal channelRefs: %w", err)
		}
		if err := common.MustUnmarshal(channelBindings, &sc.ChannelBindings); err != nil {
			return nil, fmt.Errorf("unmarshal channelBindings: %w", err)
		}
		if pipeline != "" {
			var p model.PipelineDef
			if err := common.MustUnmarshal(pipeline, &p); err != nil {
				return nil, fmt.Errorf("unmarshal pipeline: %w", err)
			}
			sc.Pipeline = &p
		}
		if defaultPipeline != "" {
			var p model.PipelineDef
			if err := common.MustUnmarshal(defaultPipeline, &p); err != nil {
				return nil, fmt.Errorf("unmarshal defaultPipeline: %w", err)
			}
			sc.DefaultPipeline = &p
		}
		if err := common.MustUnmarshal(tags, &sc.Tags); err != nil {
			return nil, fmt.Errorf("unmarshal tags: %w", err)
		}
		sc.CreatedAt = common.ParseSQLiteTime(createdAt)
		sc.UpdatedAt = common.ParseSQLiteTime(updatedAt)
		result = append(result, &sc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate scenarios: %w", err)
	}

	// P2-1: 批量预加载关联数据，消除 N+1 查询
	// 优化前：1（列表）+ 3N 次查询
	// 优化后：1（列表）+ 3（批量关联）= 4 次查询
	if len(result) > 0 {
		ids := make([]string, len(result))
		for i, sc := range result {
			ids[i] = sc.ID
		}

		// 批量加载 spatial assets
		assetsByScenario, _ := s.batchListSpatialAssets(ctx, ids)
		// 批量加载 rules
		rulesByScenario, _ := s.batchListRulesByScenario(ctx, ids)
		// 批量加载 actions
		actionsByScenario, _ := s.batchListActionsByScenario(ctx, ids)

		for _, sc := range result {
			if assets, ok := assetsByScenario[sc.ID]; ok {
				sc.SpatialAssets = assets
			}
			if rules, ok := rulesByScenario[sc.ID]; ok {
				sc.Rules = rules
			}
			if actions, ok := actionsByScenario[sc.ID]; ok {
				sc.Actions = actions
			}
		}
	}

	return result, nil
}

// batchListSpatialAssets 批量查询 spatial assets（一次性查询所有 scenarioID）
func (s *SQLiteStore) batchListSpatialAssets(ctx context.Context, scenarioIDs []string) (map[string][]*model.SpatialAsset, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	// SQLite 不支持数组参数，需要逐个绑定
	placeholders := make([]string, len(scenarioIDs))
	args := make([]any, len(scenarioIDs))
	for i, id := range scenarioIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := `SELECT id, scenario_id, name, type, points, channel_id, metadata, created_at, updated_at
		FROM spatial_assets WHERE scenario_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY created_at`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("batch query spatial assets: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]*model.SpatialAsset)
	for rows.Next() {
		var a model.SpatialAsset
		var points, metadata, scenarioID string
		var createdAt, updatedAt string
		if err := rows.Scan(&a.ID, &scenarioID, &a.Name, &a.Type, &points, &a.ChannelID, &metadata, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan spatial asset: %w", err)
		}
		if err := common.MustUnmarshal(points, &a.Points); err != nil {
			return nil, fmt.Errorf("unmarshal points: %w", err)
		}
		if err := common.MustUnmarshal(metadata, &a.Metadata); err != nil {
			return nil, fmt.Errorf("unmarshal metadata: %w", err)
		}
		a.CreatedAt = common.ParseSQLiteTime(createdAt)
		a.UpdatedAt = common.ParseSQLiteTime(updatedAt)
		result[scenarioID] = append(result[scenarioID], &a)
	}
	return result, rows.Err()
}

// batchListRulesByScenario 批量查询 rules（一次性查询所有 scenarioID）
func (s *SQLiteStore) batchListRulesByScenario(ctx context.Context, scenarioIDs []string) (map[string][]*model.RuleDef, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	placeholders := make([]string, len(scenarioIDs))
	args := make([]any, len(scenarioIDs))
	for i, id := range scenarioIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := `SELECT r.definition, rs.scenario_id FROM rules r
		JOIN rule_scenarios rs ON r.id = rs.rule_id
		WHERE rs.scenario_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY r.created_at`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("batch query rules: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]*model.RuleDef)
	for rows.Next() {
		var def, scenarioID string
		if err := rows.Scan(&def, &scenarioID); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		var r model.RuleDef
		if err := json.Unmarshal([]byte(def), &r); err != nil {
			continue
		}
		r.ScenarioIDs = append(r.ScenarioIDs, scenarioID)
		result[scenarioID] = append(result[scenarioID], &r)
	}
	return result, rows.Err()
}

// batchListActionsByScenario 批量查询 actions（一次性查询所有 scenarioID）
func (s *SQLiteStore) batchListActionsByScenario(ctx context.Context, scenarioIDs []string) (map[string][]*model.ActionDef, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	placeholders := make([]string, len(scenarioIDs))
	args := make([]any, len(scenarioIDs))
	for i, id := range scenarioIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := `SELECT a.id, a.name, a.type, a.params, acs.scenario_id FROM actions a
		JOIN action_scenarios acs ON a.id = acs.action_id
		WHERE acs.scenario_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY a.created_at`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("batch query actions: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]*model.ActionDef)
	for rows.Next() {
		var a model.ActionDef
		var params, scenarioID string
		if err := rows.Scan(&a.ID, &a.Name, &a.Type, &params, &scenarioID); err != nil {
			return nil, fmt.Errorf("scan action: %w", err)
		}
		if err := common.MustUnmarshal(params, &a.Params); err != nil {
			return nil, fmt.Errorf("unmarshal params: %w", err)
		}
		a.ScenarioIDs = append(a.ScenarioIDs, scenarioID)
		result[scenarioID] = append(result[scenarioID], &a)
	}
	return result, rows.Err()
}

func (s *SQLiteStore) CreateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	return s.repo.CreateSubscriber(ctx, sc)
}

func (s *SQLiteStore) GetSubscriber(ctx context.Context, id string) (*model.SubscriberConfig, error) {
	return s.repo.GetSubscriber(ctx, id)
}

func (s *SQLiteStore) ListSubscribers(ctx context.Context) ([]*model.SubscriberConfig, error) {
	return s.repo.ListSubscribers(ctx)
}

func (s *SQLiteStore) UpdateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	return s.repo.UpdateSubscriber(ctx, sc)
}

func (s *SQLiteStore) DeleteSubscriber(ctx context.Context, id string) error {
	return s.repo.DeleteSubscriber(ctx, id)
}

func (s *SQLiteStore) UpdateScenario(ctx context.Context, sc *model.Scenario) error {
	return s.repo.UpdateScenario(ctx, sc)
}

func (s *SQLiteStore) DeleteScenario(ctx context.Context, id string) error {
	return s.repo.DeleteScenario(ctx, id)
}

func (s *SQLiteStore) CreateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	return s.repo.CreateSpatialAsset(ctx, scenarioID, a)
}

func (s *SQLiteStore) ListSpatialAssets(ctx context.Context, scenarioID string) ([]*model.SpatialAsset, error) {
	return s.repo.ListSpatialAssets(ctx, scenarioID)
}

func (s *SQLiteStore) GetSpatialAsset(ctx context.Context, scenarioID string, assetID string) (*model.SpatialAsset, error) {
	return s.repo.GetSpatialAsset(ctx, scenarioID, assetID)
}

func (s *SQLiteStore) UpdateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	return s.repo.UpdateSpatialAsset(ctx, scenarioID, a)
}

func (s *SQLiteStore) DeleteSpatialAsset(ctx context.Context, scenarioID string, assetID string) error {
	return s.repo.DeleteSpatialAsset(ctx, scenarioID, assetID)
}

func (s *SQLiteStore) SaveChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.SaveChannel(ctx, ch)
}

func (s *SQLiteStore) GetChannel(ctx context.Context, id string) (*model.ChannelRecord, error) {
	return s.repo.GetChannel(ctx, id)
}

func (s *SQLiteStore) ListChannels(ctx context.Context) ([]*model.ChannelRecord, error) {
	return s.repo.ListChannels(ctx)
}

func (s *SQLiteStore) DeleteChannel(ctx context.Context, id string) error {
	return s.repo.DeleteChannel(ctx, id)
}

func (s *SQLiteStore) InsertChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.InsertChannel(ctx, ch)
}

func (s *SQLiteStore) UpdateChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.UpdateChannel(ctx, ch)
}

func (s *SQLiteStore) PatchChannelStatus(ctx context.Context, id, status string) error {
	return s.repo.PatchChannelStatus(ctx, id, status)
}

func (s *SQLiteStore) PatchChannelDesiredStatus(ctx context.Context, id, desired string) error {
	return s.repo.PatchChannelDesiredStatus(ctx, id, desired)
}

func (s *SQLiteStore) PatchChannelResolution(ctx context.Context, id string, width, height int) error {
	return s.repo.PatchChannelResolution(ctx, id, width, height)
}

func (s *SQLiteStore) DeleteChannelCascade(ctx context.Context, id string) error {
	return s.repo.DeleteChannelCascade(ctx, id)
}

func (s *SQLiteStore) SaveRule(ctx context.Context, r *model.RuleDef) error {
	return s.repo.SaveRule(ctx, r)
}

func (s *SQLiteStore) GetRule(ctx context.Context, ruleID string) (*model.RuleDef, error) {
	return s.repo.GetRule(ctx, ruleID)
}

func (s *SQLiteStore) ListRules(ctx context.Context) ([]*model.RuleDef, error) {
	return s.repo.ListRules(ctx)
}

func (s *SQLiteStore) ListRulesByScenario(ctx context.Context, scenarioID string) ([]*model.RuleDef, error) {
	return s.repo.ListRulesByScenario(ctx, scenarioID)
}

func (s *SQLiteStore) DeleteRule(ctx context.Context, ruleID string) error {
	return s.repo.DeleteRule(ctx, ruleID)
}

func (s *SQLiteStore) SaveAction(ctx context.Context, a *model.ActionDef) error {
	return s.repo.SaveAction(ctx, a)
}

func (s *SQLiteStore) GetAction(ctx context.Context, actionID string) (*model.ActionDef, error) {
	return s.repo.GetAction(ctx, actionID)
}

func (s *SQLiteStore) ListActions(ctx context.Context) ([]*model.ActionDef, error) {
	return s.repo.ListActions(ctx)
}

func (s *SQLiteStore) ListActionsByScenario(ctx context.Context, scenarioID string) ([]*model.ActionDef, error) {
	return s.repo.ListActionsByScenario(ctx, scenarioID)
}

func (s *SQLiteStore) DeleteAction(ctx context.Context, actionID string) error {
	return s.repo.DeleteAction(ctx, actionID)
}

func (s *SQLiteStore) AssociateRuleWithScenario(ctx context.Context, ruleID string, scenarioID string) error {
	return s.repo.AssociateRuleWithScenario(ctx, ruleID, scenarioID)
}

func (s *SQLiteStore) DissociateRuleFromScenario(ctx context.Context, ruleID string, scenarioID string) error {
	return s.repo.DissociateRuleFromScenario(ctx, ruleID, scenarioID)
}

func (s *SQLiteStore) ListRuleScenarios(ctx context.Context, ruleID string) ([]string, error) {
	return s.repo.ListRuleScenarios(ctx, ruleID)
}

func (s *SQLiteStore) ListScenarioRuleIDs(ctx context.Context, scenarioID string) ([]string, error) {
	return s.repo.ListScenarioRuleIDs(ctx, scenarioID)
}

func (s *SQLiteStore) AssociateActionWithScenario(ctx context.Context, actionID string, scenarioID string) error {
	return s.repo.AssociateActionWithScenario(ctx, actionID, scenarioID)
}

func (s *SQLiteStore) DissociateActionFromScenario(ctx context.Context, actionID string, scenarioID string) error {
	return s.repo.DissociateActionFromScenario(ctx, actionID, scenarioID)
}

func (s *SQLiteStore) ListActionScenarios(ctx context.Context, actionID string) ([]string, error) {
	return s.repo.ListActionScenarios(ctx, actionID)
}

func (s *SQLiteStore) ListScenarioActionIDs(ctx context.Context, scenarioID string) ([]string, error) {
	return s.repo.ListScenarioActionIDs(ctx, scenarioID)
}

func (s *SQLiteStore) SaveModel(ctx context.Context, m *model.ModelRecord) error {
	return s.repo.SaveModel(ctx, m)
}

func (s *SQLiteStore) GetModel(ctx context.Context, id string) (*model.ModelRecord, error) {
	return s.repo.GetModel(ctx, id)
}

func (s *SQLiteStore) ListModels(ctx context.Context) ([]*model.ModelRecord, error) {
	return s.repo.ListModels(ctx)
}

func (s *SQLiteStore) DeleteModel(ctx context.Context, id string) error {
	return s.repo.DeleteModel(ctx, id)
}

func (s *SQLiteStore) UpdateModel(ctx context.Context, m *model.ModelRecord) error {
	return s.repo.UpdateModel(ctx, m)
}

func (s *SQLiteStore) PatchModelEnabled(ctx context.Context, id string, enabled bool) error {
	return s.repo.PatchModelEnabled(ctx, id, enabled)
}

func (s *SQLiteStore) GetAIGlobalConfig(ctx context.Context, key string) (string, error) {
	return s.repo.GetAIGlobalConfig(ctx, key)
}

func (s *SQLiteStore) SaveAIGlobalConfig(ctx context.Context, key, value string) error {
	return s.repo.SaveAIGlobalConfig(ctx, key, value)
}

func (s *SQLiteStore) SaveProfile(ctx context.Context, p *model.ProfileRecord) error {
	return s.repo.SaveProfile(ctx, p)
}

func (s *SQLiteStore) GetProfile(ctx context.Context, name string) (*model.ProfileRecord, error) {
	return s.repo.GetProfile(ctx, name)
}

func (s *SQLiteStore) ListProfiles(ctx context.Context) ([]*model.ProfileRecord, error) {
	return s.repo.ListProfiles(ctx)
}

func (s *SQLiteStore) DeleteProfile(ctx context.Context, name string) error {
	return s.repo.DeleteProfile(ctx, name)
}

func (s *SQLiteStore) UpdateProfile(ctx context.Context, p *model.ProfileRecord) error {
	return s.repo.UpdateProfile(ctx, p)
}

func (s *SQLiteStore) SaveUser(ctx context.Context, u *model.UserRecord) error {
	return s.repo.SaveUser(ctx, u)
}

func (s *SQLiteStore) GetUser(ctx context.Context, id string) (*model.UserRecord, error) {
	return s.repo.GetUser(ctx, id)
}

func (s *SQLiteStore) GetUserByUsername(ctx context.Context, username string) (*model.UserRecord, error) {
	return s.repo.GetUserByUsername(ctx, username)
}

func (s *SQLiteStore) ListUsers(ctx context.Context) ([]*model.UserRecord, error) {
	return s.repo.ListUsers(ctx)
}

func (s *SQLiteStore) DeleteUser(ctx context.Context, id string) error {
	return s.repo.DeleteUser(ctx, id)
}

func (s *SQLiteStore) UpdateUser(ctx context.Context, u *model.UserRecord) error {
	return s.repo.UpdateUser(ctx, u)
}

func (s *SQLiteStore) PatchUserLastLogin(ctx context.Context, id string) error {
	return s.repo.PatchUserLastLogin(ctx, id)
}

func (s *SQLiteStore) SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error {
	return s.repo.SaveSystemConfig(ctx, c)
}

func (s *SQLiteStore) GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error) {
	return s.repo.GetSystemConfig(ctx, category, key)
}

func (s *SQLiteStore) ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error) {
	return s.repo.ListSystemConfigs(ctx, category)
}

func (s *SQLiteStore) ListSystemConfigCategories(ctx context.Context) ([]string, error) {
	return s.repo.ListSystemConfigCategories(ctx)
}

func (s *SQLiteStore) DeleteSystemConfig(ctx context.Context, category, key string) error {
	return s.repo.DeleteSystemConfig(ctx, category, key)
}

func (s *SQLiteStore) BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error {
	return s.repo.BatchSaveSystemConfigs(ctx, configs)
}

func (s *SQLiteStore) CreateIntegration(ctx context.Context, i *model.Integration) error {
	return s.repo.CreateIntegration(ctx, i)
}

func (s *SQLiteStore) GetIntegration(ctx context.Context, id string) (*model.Integration, error) {
	return s.repo.GetIntegration(ctx, id)
}

func (s *SQLiteStore) ListIntegrations(ctx context.Context) ([]*model.Integration, error) {
	return s.repo.ListIntegrations(ctx)
}

func (s *SQLiteStore) ListIntegrationsByType(ctx context.Context, intType string) ([]*model.Integration, error) {
	return s.repo.ListIntegrationsByType(ctx, intType)
}

func (s *SQLiteStore) UpdateIntegration(ctx context.Context, i *model.Integration) error {
	return s.repo.UpdateIntegration(ctx, i)
}

func (s *SQLiteStore) PatchIntegrationStatus(ctx context.Context, id, status string) error {
	return s.repo.PatchIntegrationStatus(ctx, id, status)
}

func (s *SQLiteStore) DeleteIntegration(ctx context.Context, id string) error {
	return s.repo.DeleteIntegration(ctx, id)
}

// --- ScenePackage ---

func (s *SQLiteStore) SaveScenePackage(ctx context.Context, pkg *model.ScenePackageRecord) error {
	return s.repo.SaveScenePackage(ctx, pkg)
}

func (s *SQLiteStore) GetScenePackage(ctx context.Context, id string) (*model.ScenePackageRecord, error) {
	return s.repo.GetScenePackage(ctx, id)
}

func (s *SQLiteStore) GetScenePackageByPkgID(ctx context.Context, pkgID, version string) (*model.ScenePackageRecord, error) {
	return s.repo.GetScenePackageByPkgID(ctx, pkgID, version)
}

func (s *SQLiteStore) DeleteScenePackage(ctx context.Context, id string) error {
	return s.repo.DeleteScenePackage(ctx, id)
}

func (s *SQLiteStore) PatchScenePackageStatus(ctx context.Context, id string, status string) error {
	return s.repo.PatchScenePackageStatus(ctx, id, status)
}

func (s *SQLiteStore) ListScenePackages(ctx context.Context) ([]*model.ScenePackageRecord, error) {
	return s.repo.ListScenePackages(ctx)
}

func (s *SQLiteStore) ListScenePackageVersions(ctx context.Context, pkgID string) ([]*model.ScenePackageRecord, error) {
	return s.repo.ListScenePackageVersions(ctx, pkgID)
}

// ==================== Notification ====================

func (s *SQLiteStore) CreateNotification(ctx context.Context, n *model.Notification) error {
	return s.repo.CreateNotification(ctx, n)
}

func (s *SQLiteStore) GetNotification(ctx context.Context, id string) (*model.Notification, error) {
	return s.repo.GetNotification(ctx, id)
}

func (s *SQLiteStore) ListNotifications(ctx context.Context, opts model.NotificationListOpts) ([]*model.Notification, int, error) {
	return s.repo.ListNotifications(ctx, opts)
}

func (s *SQLiteStore) AcknowledgeNotification(ctx context.Context, id string) error {
	return s.repo.AcknowledgeNotification(ctx, id)
}

func (s *SQLiteStore) AcknowledgeAllNotifications(ctx context.Context) error {
	return s.repo.AcknowledgeAllNotifications(ctx)
}

func (s *SQLiteStore) DeleteNotification(ctx context.Context, id string) error {
	return s.repo.DeleteNotification(ctx, id)
}

func (s *SQLiteStore) CleanupOldNotifications(ctx context.Context, maxAge time.Duration) (int, error) {
	return s.repo.CleanupOldNotifications(ctx, maxAge)
}

func (s *SQLiteStore) GetUnreadNotificationCount(ctx context.Context) (int, error) {
	return s.repo.GetUnreadNotificationCount(ctx)
}
