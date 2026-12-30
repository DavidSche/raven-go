package postgres

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// getTestDSN 从环境变量 PG_DSN 读取连接串。
// 规范（doc/develop/TDD质量改进方案.md P1-1）：不提供硬编码内网 DSN 兜底——
// PG_DSN 未设置时必须 skip 并显式说明该路径未被本轮执行，
// 不得误连外部实例，也不得以失败冒充环境错误。
func getTestDSN() string {
	return os.Getenv("PG_DSN")
}

// setupStore 连接 PostgreSQL 并运行所有迁移。
// 每个测试获得一个独立的 store 实例，需要注意用例之间通过清理避免冲突。
func setupStore(t *testing.T) *PostgresStore {
	t.Helper()
	dsn := getTestDSN()
	if dsn == "" {
		t.Skip("PG_DSN not set; PostgreSQL contract path NOT exercised this run " +
			"(set PG_DSN or run make test-integration in CI where the service container provides it)")
	}
	s, err := New(dsn, 2, 2, 30*time.Second, 30*time.Second)
	if err != nil {
		t.Fatalf("New postgres failed: %v", err)
	}
	return s
}

// cleanupIDs 统一清理测试创建的数据，避免影响后续测试。
func cleanupIDs(t *testing.T, s *PostgresStore, ids map[string][]string) {
	t.Helper()
	ctx := context.Background()

	if scIDs, ok := ids["scenario"]; ok {
		for _, id := range scIDs {
			_ = s.DeleteScenario(ctx, id)
		}
	}
	if chIDs, ok := ids["channel"]; ok {
		for _, id := range chIDs {
			_ = s.DeleteChannelCascade(ctx, id)
		}
	}
	if ruleIDs, ok := ids["rule"]; ok {
		for _, id := range ruleIDs {
			_ = s.DeleteRule(ctx, id)
		}
	}
	if actionIDs, ok := ids["action"]; ok {
		for _, id := range actionIDs {
			_ = s.DeleteAction(ctx, id)
		}
	}
	if subIDs, ok := ids["subscriber"]; ok {
		for _, id := range subIDs {
			_ = s.DeleteSubscriber(ctx, id)
		}
	}
	if modelIDs, ok := ids["model"]; ok {
		for _, id := range modelIDs {
			_ = s.DeleteModel(ctx, id)
		}
	}
	if profileNames, ok := ids["profile"]; ok {
		for _, name := range profileNames {
			_ = s.DeleteProfile(ctx, name)
		}
	}
	if userIDs, ok := ids["user"]; ok {
		for _, id := range userIDs {
			_ = s.DeleteUser(ctx, id)
		}
	}
	if cfgKeys, ok := ids["system_config"]; ok {
		for _, pair := range cfgKeys {
			_ = s.DeleteSystemConfig(ctx, "pg_test", pair)
		}
	}
	if integIDs, ok := ids["integration"]; ok {
		for _, id := range integIDs {
			_ = s.DeleteIntegration(ctx, id)
		}
	}
	if pkgIDs, ok := ids["scene_package"]; ok {
		for _, id := range pkgIDs {
			_ = s.DeleteScenePackage(ctx, id)
		}
	}
	if notifIDs, ok := ids["notification"]; ok {
		for _, id := range notifIDs {
			_ = s.DeleteNotification(ctx, id)
		}
	}
}

// ============================================================================
//  构造函数测试
// ============================================================================

func TestNew_WithExistingDB(t *testing.T) {
	dsn := getTestDSN()
	if dsn == "" {
		t.Skip("PG_DSN not set; PostgreSQL contract path NOT exercised this run")
	}
	s, err := New(dsn, 2, 2, 30*time.Second, 30*time.Second)
	if err != nil {
		t.Fatalf("New postgres failed: %v", err)
	}
	defer s.Close()

	if s == nil {
		t.Fatal("New returned nil store")
	}
	if s.db == nil {
		t.Error("db is nil")
	}
	if s.repo == nil {
		t.Error("repo is nil")
	}
}

func TestNew_RunsAllMigrations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()

	// 确认 schema_migrations 表存在并有全部迁移记录
	var count int
	err := s.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if err != nil {
		t.Fatalf("query schema_migrations count: %v", err)
	}
	if count != len(migrationList) {
		t.Errorf("schema_migrations count = %d, want %d", count, len(migrationList))
	}
}

func TestClose_Idempotent(t *testing.T) {
	s := setupStore(t)
	// 第一次关闭应成功
	if err := s.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	// 第二次关闭不应 panic
	_ = s.Close()
}

// ============================================================================
//  Scenario CRUD 测试
// ============================================================================

func TestScenario_CreateGetDelete(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{
		ID:          "pg_sc_crud_1",
		Name:        "PG CRUD Test Scenario",
		Description: "testing PostgreSQL create/get/delete",
		Status:      "draft",
		Tags:        []string{"pg_test", "crud"},
	}
	defer cleanupIDs(t, s, map[string][]string{"scenario": {sc.ID}})

	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	got, err := s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}
	if got.Name != sc.Name {
		t.Errorf("name = %q, want %q", got.Name, sc.Name)
	}
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}

	// UpdateScenario
	sc.Status = "active"
	sc.Description = "updated via PostgreSQL"
	if err := s.UpdateScenario(ctx, sc); err != nil {
		t.Fatalf("UpdateScenario failed: %v", err)
	}

	got2, err := s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario after update failed: %v", err)
	}
	if got2.Status != "active" {
		t.Errorf("status after update = %q, want %q", got2.Status, "active")
	}

	// DeleteScenario
	if err := s.DeleteScenario(ctx, sc.ID); err != nil {
		t.Fatalf("DeleteScenario failed: %v", err)
	}

	gotDeleted, _ := s.GetScenario(ctx, sc.ID)
	if gotDeleted != nil {
		t.Errorf("GetScenario after delete returned %v, want nil", gotDeleted)
	}
}

func TestScenario_WithAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{
		ID:     "pg_sc_assoc_1",
		Name:   "PG Scenario With Associations",
		Status: "draft",
		SpatialAssets: []*model.SpatialAsset{
			{ID: "pg_asset_1", Name: "PG Zone A", Type: "polygon",
				Points: []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}}},
		},
		Rules: []*model.RuleDef{
			{ID: "pg_rule_assoc_1", Name: "PG Intrusion Rule", Enabled: true,
				Trigger: model.RuleTrigger{Event: "intrusion"}},
		},
		Actions: []*model.ActionDef{
			{ID: "pg_action_assoc_1", Name: "PG Alert Action", Type: "webhook",
				Params: map[string]any{"url": "https://hook.example.com"}},
		},
	}
	defer cleanupIDs(t, s, map[string][]string{
		"scenario": {sc.ID},
		"rule":     {"pg_rule_assoc_1"},
		"action":   {"pg_action_assoc_1"},
	})

	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario with associations failed: %v", err)
	}

	got, err := s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}
	if len(got.SpatialAssets) != 1 || got.SpatialAssets[0].Name != "PG Zone A" {
		t.Errorf("spatial assets = %v, want 1 with name PG Zone A", len(got.SpatialAssets))
	}
	if len(got.Rules) != 1 || got.Rules[0].Name != "PG Intrusion Rule" {
		t.Errorf("rules = %v, want 1 with name PG Intrusion Rule", len(got.Rules))
	}
	if len(got.Actions) != 1 || got.Actions[0].Name != "PG Alert Action" {
		t.Errorf("actions = %v, want 1 with name PG Alert Action", len(got.Actions))
	}
}

func TestScenario_ListWithBatchLoading(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 先清理潜在残留数据
	residualIDs := []string{"pg_sc_batch_0", "pg_sc_batch_1", "pg_sc_batch_2"}
	for _, id := range residualIDs {
		_ = s.DeleteScenario(ctx, id)
	}

	scIDs := make([]string, 3)
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("pg_sc_batch_%d", i)
		scIDs[i] = id
		sc := &model.Scenario{
			ID:     id,
			Name:   fmt.Sprintf("PG Batch Scenario %d", i),
			Status: "draft",
			SpatialAssets: []*model.SpatialAsset{
				{ID: fmt.Sprintf("pg_asset_b_%d", i), Name: fmt.Sprintf("PG Asset %d", i),
					Type: "polygon", Points: []model.Point{{X: float64(i), Y: float64(i)}}},
			},
			Rules: []*model.RuleDef{
				{ID: fmt.Sprintf("pg_rule_b_%d", i), Name: fmt.Sprintf("PG Rule %d", i),
					Enabled: true, Trigger: model.RuleTrigger{Event: "motion"}},
			},
			Actions: []*model.ActionDef{
				{ID: fmt.Sprintf("pg_action_b_%d", i), Name: fmt.Sprintf("PG Action %d", i),
					Type: "webhook", Params: map[string]any{"url": "https://example.com"}},
			},
		}
		if err := s.CreateScenario(ctx, sc); err != nil {
			t.Fatalf("CreateScenario %s failed: %v", id, err)
		}
	}
	defer cleanupIDs(t, s, map[string][]string{
		"scenario": scIDs,
		"rule":     {"pg_rule_b_0", "pg_rule_b_1", "pg_rule_b_2"},
		"action":   {"pg_action_b_0", "pg_action_b_1", "pg_action_b_2"},
	})

	scenarios, err := s.ListScenarios(ctx)
	if err != nil {
		t.Fatalf("ListScenarios failed: %v", err)
	}
	if len(scenarios) < 3 {
		t.Fatalf("ListScenarios returned %d scenarios, want >= 3", len(scenarios))
	}

	// 调试输出：列出所有场景 ID
	allIDs := make([]string, 0, len(scenarios))
	for _, sc := range scenarios {
		allIDs = append(allIDs, sc.ID)
	}
	t.Logf("all scenario IDs in DB: %v", allIDs)

	// 验证每个场景都预加载了关联数据
	pgCount := 0
	for _, sc := range scenarios {
		t.Logf("  scenario ID=%q len=%d first10=%q match=%v", sc.ID, len(sc.ID), sc.ID[:min(len(sc.ID), 12)], sc.ID > "pg_sc_batch" && sc.ID < "pg_sc_batch_999")
		if sc.ID >= "pg_sc_batch_0" && sc.ID <= "pg_sc_batch_999" {
			pgCount++
			if len(sc.SpatialAssets) != 1 {
				t.Errorf("scenario %s has %d spatial assets, want 1", sc.ID, len(sc.SpatialAssets))
			}
			if len(sc.Rules) != 1 {
				t.Errorf("scenario %s has %d rules, want 1", sc.ID, len(sc.Rules))
			}
			if len(sc.Actions) != 1 {
				t.Errorf("scenario %s has %d actions, want 1", sc.ID, len(sc.Actions))
			}
		}
	}
	if pgCount != 3 {
		t.Errorf("found %d pg_sc_batch scenarios, want 3 (total scenarios in DB: %d)", pgCount, len(scenarios))
	}
}

// ============================================================================
//  Channel CRUD 测试
// ============================================================================
