package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/common"
	"github.com/DavidSche/raven-go/internal/store/model"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type PostgresStore struct {
	db   *sql.DB
	repo *common.Repository
}

func New(dsn string, maxOpen, maxIdle int, connMaxLifetime, connMaxIdleTime time.Duration) (*PostgresStore, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	if maxOpen > 0 {
		db.SetMaxOpenConns(maxOpen)
	}
	if maxIdle > 0 {
		db.SetMaxIdleConns(maxIdle)
	}
	if connMaxLifetime > 0 {
		db.SetConnMaxLifetime(connMaxLifetime)
	} else {
		db.SetConnMaxLifetime(30 * time.Minute)
	}
	if connMaxIdleTime > 0 {
		db.SetConnMaxIdleTime(connMaxIdleTime)
	} else {
		db.SetConnMaxIdleTime(5 * time.Minute)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	s := &PostgresStore{
		db:   db,
		repo: common.NewRepository(db, common.PostgresDialect{}),
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return s, nil
}

func (s *PostgresStore) migrate() error {
	migrations := make([]common.Migration, len(migrationList))
	for i, m := range migrationList {
		migrations[i] = common.Migration{Version: m.version, SQL: m.sql}
	}
	migrator := common.NewMigrator(s.db, migrations, "$1")
	return migrator.Run()
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

func (s *PostgresStore) CreateScenario(ctx context.Context, sc *model.Scenario) error {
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

func (s *PostgresStore) GetScenario(ctx context.Context, id string) (*model.Scenario, error) {
	sc, err := s.repo.GetScenario(ctx, id)
	if err != nil {
		return nil, err
	}
	// GetScenario 只查单个 scenario，使用单独查询（非 N+1 场景）
	assets, _ := s.ListSpatialAssets(ctx, id)
	sc.SpatialAssets = assets
	rules, _ := s.ListRulesByScenario(ctx, id)
	sc.Rules = rules
	actions, _ := s.ListActionsByScenario(ctx, id)
	sc.Actions = actions
	return sc, nil
}

func (s *PostgresStore) ListScenarios(ctx context.Context) ([]*model.Scenario, error) {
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
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Description, &sc.Status, &channelRefs, &channelBindings, &pipeline, &defaultPipeline, &tags, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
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
func (s *PostgresStore) batchListSpatialAssets(ctx context.Context, scenarioIDs []string) (map[string][]*model.SpatialAsset, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	// 构建 IN 子句
	query := `SELECT id, scenario_id, name, type, points, channel_id, metadata, created_at, updated_at
		FROM spatial_assets WHERE scenario_id = ANY($1) ORDER BY created_at`

	rows, err := s.db.QueryContext(ctx, query, scenarioIDs)
	if err != nil {
		return nil, fmt.Errorf("batch query spatial assets: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]*model.SpatialAsset)
	for rows.Next() {
		var a model.SpatialAsset
		var points, metadata, scenarioID string
		if err := rows.Scan(&a.ID, &scenarioID, &a.Name, &a.Type, &points, &a.ChannelID, &metadata, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan spatial asset: %w", err)
		}
		if err := common.MustUnmarshal(points, &a.Points); err != nil {
			return nil, fmt.Errorf("unmarshal points: %w", err)
		}
		if err := common.MustUnmarshal(metadata, &a.Metadata); err != nil {
			return nil, fmt.Errorf("unmarshal metadata: %w", err)
		}
		result[scenarioID] = append(result[scenarioID], &a)
	}
	return result, rows.Err()
}

// batchListRulesByScenario 批量查询 rules（一次性查询所有 scenarioID）
func (s *PostgresStore) batchListRulesByScenario(ctx context.Context, scenarioIDs []string) (map[string][]*model.RuleDef, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	query := `SELECT r.definition, rs.scenario_id FROM rules r
		JOIN rule_scenarios rs ON r.id = rs.rule_id
		WHERE rs.scenario_id = ANY($1) ORDER BY r.created_at`

	rows, err := s.db.QueryContext(ctx, query, scenarioIDs)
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
func (s *PostgresStore) batchListActionsByScenario(ctx context.Context, scenarioIDs []string) (map[string][]*model.ActionDef, error) {
	if len(scenarioIDs) == 0 {
		return nil, nil
	}

	query := `SELECT a.id, a.name, a.type, a.params, acs.scenario_id FROM actions a
		JOIN action_scenarios acs ON a.id = acs.action_id
		WHERE acs.scenario_id = ANY($1) ORDER BY a.created_at`

	rows, err := s.db.QueryContext(ctx, query, scenarioIDs)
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

func (s *PostgresStore) UpdateScenario(ctx context.Context, sc *model.Scenario) error {
	return s.repo.UpdateScenario(ctx, sc)
}

func (s *PostgresStore) DeleteScenario(ctx context.Context, id string) error {
	return s.repo.DeleteScenario(ctx, id)
}

func (s *PostgresStore) CreateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	return s.repo.CreateSpatialAsset(ctx, scenarioID, a)
}

func (s *PostgresStore) ListSpatialAssets(ctx context.Context, scenarioID string) ([]*model.SpatialAsset, error) {
	return s.repo.ListSpatialAssets(ctx, scenarioID)
}

func (s *PostgresStore) GetSpatialAsset(ctx context.Context, scenarioID string, assetID string) (*model.SpatialAsset, error) {
	return s.repo.GetSpatialAsset(ctx, scenarioID, assetID)
}

func (s *PostgresStore) UpdateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	return s.repo.UpdateSpatialAsset(ctx, scenarioID, a)
}

func (s *PostgresStore) DeleteSpatialAsset(ctx context.Context, scenarioID string, assetID string) error {
	return s.repo.DeleteSpatialAsset(ctx, scenarioID, assetID)
}

func (s *PostgresStore) SaveChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.SaveChannel(ctx, ch)
}

func (s *PostgresStore) GetChannel(ctx context.Context, id string) (*model.ChannelRecord, error) {
	return s.repo.GetChannel(ctx, id)
}

func (s *PostgresStore) ListChannels(ctx context.Context) ([]*model.ChannelRecord, error) {
	return s.repo.ListChannels(ctx)
}

func (s *PostgresStore) DeleteChannel(ctx context.Context, id string) error {
	return s.repo.DeleteChannel(ctx, id)
}

func (s *PostgresStore) InsertChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.InsertChannel(ctx, ch)
}

func (s *PostgresStore) UpdateChannel(ctx context.Context, ch *model.ChannelRecord) error {
	return s.repo.UpdateChannel(ctx, ch)
}

func (s *PostgresStore) PatchChannelStatus(ctx context.Context, id, status string) error {
	return s.repo.PatchChannelStatus(ctx, id, status)
}

func (s *PostgresStore) PatchChannelDesiredStatus(ctx context.Context, id, desired string) error {
	return s.repo.PatchChannelDesiredStatus(ctx, id, desired)
}

func (s *PostgresStore) PatchChannelResolution(ctx context.Context, id string, width, height int) error {
	return s.repo.PatchChannelResolution(ctx, id, width, height)
}

func (s *PostgresStore) DeleteChannelCascade(ctx context.Context, id string) error {
	return s.repo.DeleteChannelCascade(ctx, id)
}

func (s *PostgresStore) SaveRule(ctx context.Context, r *model.RuleDef) error {
	return s.repo.SaveRule(ctx, r)
}

func (s *PostgresStore) GetRule(ctx context.Context, ruleID string) (*model.RuleDef, error) {
	return s.repo.GetRule(ctx, ruleID)
}

func (s *PostgresStore) ListRules(ctx context.Context) ([]*model.RuleDef, error) {
	return s.repo.ListRules(ctx)
}

func (s *PostgresStore) ListRulesByScenario(ctx context.Context, scenarioID string) ([]*model.RuleDef, error) {
	return s.repo.ListRulesByScenario(ctx, scenarioID)
}

func (s *PostgresStore) DeleteRule(ctx context.Context, ruleID string) error {
	return s.repo.DeleteRule(ctx, ruleID)
}

func (s *PostgresStore) AssociateRuleWithScenario(ctx context.Context, ruleID string, scenarioID string) error {
	return s.repo.AssociateRuleWithScenario(ctx, ruleID, scenarioID)
}

func (s *PostgresStore) DissociateRuleFromScenario(ctx context.Context, ruleID string, scenarioID string) error {
	return s.repo.DissociateRuleFromScenario(ctx, ruleID, scenarioID)
}

func (s *PostgresStore) ListRuleScenarios(ctx context.Context, ruleID string) ([]string, error) {
	return s.repo.ListRuleScenarios(ctx, ruleID)
}

func (s *PostgresStore) ListScenarioRuleIDs(ctx context.Context, scenarioID string) ([]string, error) {
	return s.repo.ListScenarioRuleIDs(ctx, scenarioID)
}

func (s *PostgresStore) SaveAction(ctx context.Context, a *model.ActionDef) error {
	return s.repo.SaveAction(ctx, a)
}

func (s *PostgresStore) GetAction(ctx context.Context, actionID string) (*model.ActionDef, error) {
	return s.repo.GetAction(ctx, actionID)
}

func (s *PostgresStore) ListActions(ctx context.Context) ([]*model.ActionDef, error) {
	return s.repo.ListActions(ctx)
}

func (s *PostgresStore) ListActionsByScenario(ctx context.Context, scenarioID string) ([]*model.ActionDef, error) {
	return s.repo.ListActionsByScenario(ctx, scenarioID)
}

func (s *PostgresStore) DeleteAction(ctx context.Context, actionID string) error {
	return s.repo.DeleteAction(ctx, actionID)
}

func (s *PostgresStore) AssociateActionWithScenario(ctx context.Context, actionID string, scenarioID string) error {
	return s.repo.AssociateActionWithScenario(ctx, actionID, scenarioID)
}

func (s *PostgresStore) DissociateActionFromScenario(ctx context.Context, actionID string, scenarioID string) error {
	return s.repo.DissociateActionFromScenario(ctx, actionID, scenarioID)
}

func (s *PostgresStore) ListActionScenarios(ctx context.Context, actionID string) ([]string, error) {
	return s.repo.ListActionScenarios(ctx, actionID)
}

func (s *PostgresStore) ListScenarioActionIDs(ctx context.Context, scenarioID string) ([]string, error) {
	return s.repo.ListScenarioActionIDs(ctx, scenarioID)
}

func (s *PostgresStore) CreateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	return s.repo.CreateSubscriber(ctx, sc)
}

func (s *PostgresStore) GetSubscriber(ctx context.Context, id string) (*model.SubscriberConfig, error) {
	return s.repo.GetSubscriber(ctx, id)
}

func (s *PostgresStore) ListSubscribers(ctx context.Context) ([]*model.SubscriberConfig, error) {
	return s.repo.ListSubscribers(ctx)
}

func (s *PostgresStore) UpdateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	return s.repo.UpdateSubscriber(ctx, sc)
}

func (s *PostgresStore) DeleteSubscriber(ctx context.Context, id string) error {
	return s.repo.DeleteSubscriber(ctx, id)
}

func (s *PostgresStore) SaveModel(ctx context.Context, m *model.ModelRecord) error {
	return s.repo.SaveModel(ctx, m)
}

func (s *PostgresStore) GetModel(ctx context.Context, id string) (*model.ModelRecord, error) {
	return s.repo.GetModel(ctx, id)
}

func (s *PostgresStore) ListModels(ctx context.Context) ([]*model.ModelRecord, error) {
	return s.repo.ListModels(ctx)
}

func (s *PostgresStore) DeleteModel(ctx context.Context, id string) error {
	return s.repo.DeleteModel(ctx, id)
}

func (s *PostgresStore) UpdateModel(ctx context.Context, m *model.ModelRecord) error {
	return s.repo.UpdateModel(ctx, m)
}

func (s *PostgresStore) PatchModelEnabled(ctx context.Context, id string, enabled bool) error {
	return s.repo.PatchModelEnabled(ctx, id, enabled)
}

func (s *PostgresStore) GetAIGlobalConfig(ctx context.Context, key string) (string, error) {
	return s.repo.GetAIGlobalConfig(ctx, key)
}

func (s *PostgresStore) SaveAIGlobalConfig(ctx context.Context, key, value string) error {
	return s.repo.SaveAIGlobalConfig(ctx, key, value)
}

func (s *PostgresStore) SaveProfile(ctx context.Context, p *model.ProfileRecord) error {
	return s.repo.SaveProfile(ctx, p)
}

func (s *PostgresStore) GetProfile(ctx context.Context, name string) (*model.ProfileRecord, error) {
	return s.repo.GetProfile(ctx, name)
}

func (s *PostgresStore) ListProfiles(ctx context.Context) ([]*model.ProfileRecord, error) {
	return s.repo.ListProfiles(ctx)
}

func (s *PostgresStore) DeleteProfile(ctx context.Context, name string) error {
	return s.repo.DeleteProfile(ctx, name)
}

func (s *PostgresStore) UpdateProfile(ctx context.Context, p *model.ProfileRecord) error {
	return s.repo.UpdateProfile(ctx, p)
}

func (s *PostgresStore) SaveUser(ctx context.Context, u *model.UserRecord) error {
	return s.repo.SaveUser(ctx, u)
}

func (s *PostgresStore) GetUser(ctx context.Context, id string) (*model.UserRecord, error) {
	return s.repo.GetUser(ctx, id)
}

func (s *PostgresStore) GetUserByUsername(ctx context.Context, username string) (*model.UserRecord, error) {
	return s.repo.GetUserByUsername(ctx, username)
}

func (s *PostgresStore) ListUsers(ctx context.Context) ([]*model.UserRecord, error) {
	return s.repo.ListUsers(ctx)
}

func (s *PostgresStore) DeleteUser(ctx context.Context, id string) error {
	return s.repo.DeleteUser(ctx, id)
}

func (s *PostgresStore) UpdateUser(ctx context.Context, u *model.UserRecord) error {
	return s.repo.UpdateUser(ctx, u)
}

func (s *PostgresStore) PatchUserLastLogin(ctx context.Context, id string) error {
	return s.repo.PatchUserLastLogin(ctx, id)
}

func (s *PostgresStore) SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error {
	return s.repo.SaveSystemConfig(ctx, c)
}

func (s *PostgresStore) GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error) {
	return s.repo.GetSystemConfig(ctx, category, key)
}

func (s *PostgresStore) ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error) {
	return s.repo.ListSystemConfigs(ctx, category)
}

func (s *PostgresStore) ListSystemConfigCategories(ctx context.Context) ([]string, error) {
	return s.repo.ListSystemConfigCategories(ctx)
}

func (s *PostgresStore) DeleteSystemConfig(ctx context.Context, category, key string) error {
	return s.repo.DeleteSystemConfig(ctx, category, key)
}

func (s *PostgresStore) BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error {
	return s.repo.BatchSaveSystemConfigs(ctx, configs)
}

func (s *PostgresStore) CreateIntegration(ctx context.Context, i *model.Integration) error {
	return s.repo.CreateIntegration(ctx, i)
}

func (s *PostgresStore) GetIntegration(ctx context.Context, id string) (*model.Integration, error) {
	return s.repo.GetIntegration(ctx, id)
}

func (s *PostgresStore) ListIntegrations(ctx context.Context) ([]*model.Integration, error) {
	return s.repo.ListIntegrations(ctx)
}

func (s *PostgresStore) ListIntegrationsByType(ctx context.Context, intType string) ([]*model.Integration, error) {
	return s.repo.ListIntegrationsByType(ctx, intType)
}

func (s *PostgresStore) UpdateIntegration(ctx context.Context, i *model.Integration) error {
	return s.repo.UpdateIntegration(ctx, i)
}

func (s *PostgresStore) PatchIntegrationStatus(ctx context.Context, id, status string) error {
	return s.repo.PatchIntegrationStatus(ctx, id, status)
}

func (s *PostgresStore) DeleteIntegration(ctx context.Context, id string) error {
	return s.repo.DeleteIntegration(ctx, id)
}

// --- ScenePackage ---

func (s *PostgresStore) SaveScenePackage(ctx context.Context, pkg *model.ScenePackageRecord) error {
	return s.repo.SaveScenePackage(ctx, pkg)
}

func (s *PostgresStore) GetScenePackage(ctx context.Context, id string) (*model.ScenePackageRecord, error) {
	return s.repo.GetScenePackage(ctx, id)
}

func (s *PostgresStore) GetScenePackageByPkgID(ctx context.Context, pkgID, version string) (*model.ScenePackageRecord, error) {
	return s.repo.GetScenePackageByPkgID(ctx, pkgID, version)
}

func (s *PostgresStore) DeleteScenePackage(ctx context.Context, id string) error {
	return s.repo.DeleteScenePackage(ctx, id)
}

func (s *PostgresStore) PatchScenePackageStatus(ctx context.Context, id string, status string) error {
	return s.repo.PatchScenePackageStatus(ctx, id, status)
}

func (s *PostgresStore) ListScenePackages(ctx context.Context) ([]*model.ScenePackageRecord, error) {
	return s.repo.ListScenePackages(ctx)
}

func (s *PostgresStore) ListScenePackageVersions(ctx context.Context, pkgID string) ([]*model.ScenePackageRecord, error) {
	return s.repo.ListScenePackageVersions(ctx, pkgID)
}

// ==================== Notification ====================

func (s *PostgresStore) CreateNotification(ctx context.Context, n *model.Notification) error {
	return s.repo.CreateNotification(ctx, n)
}

func (s *PostgresStore) GetNotification(ctx context.Context, id string) (*model.Notification, error) {
	return s.repo.GetNotification(ctx, id)
}

func (s *PostgresStore) ListNotifications(ctx context.Context, opts model.NotificationListOpts) ([]*model.Notification, int, error) {
	return s.repo.ListNotifications(ctx, opts)
}

func (s *PostgresStore) AcknowledgeNotification(ctx context.Context, id string) error {
	return s.repo.AcknowledgeNotification(ctx, id)
}

func (s *PostgresStore) AcknowledgeAllNotifications(ctx context.Context) error {
	return s.repo.AcknowledgeAllNotifications(ctx)
}

func (s *PostgresStore) DeleteNotification(ctx context.Context, id string) error {
	return s.repo.DeleteNotification(ctx, id)
}

func (s *PostgresStore) CleanupOldNotifications(ctx context.Context, maxAge time.Duration) (int, error) {
	return s.repo.CleanupOldNotifications(ctx, maxAge)
}

func (s *PostgresStore) GetUnreadNotificationCount(ctx context.Context) (int, error) {
	return s.repo.GetUnreadNotificationCount(ctx)
}
