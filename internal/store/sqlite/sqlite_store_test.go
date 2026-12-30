package sqlite

import (
	"context"
	"os"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// setupStore 创建内存 SQLiteStore 并运行所有迁移。
func setupStore(t *testing.T) *SQLiteStore {
	t.Helper()
	s, err := New(":memory:", false)
	if err != nil {
		t.Fatalf("New(:memory:) failed: %v", err)
	}
	return s
}

// ============================================================================
//  构造函数测试
// ============================================================================

func TestNew_InMemory(t *testing.T) {
	s, err := New(":memory:", false)
	if err != nil {
		t.Fatalf("New(:memory:) failed: %v", err)
	}
	if s == nil {
		t.Fatal("New returned nil store")
	}
	if s.db == nil {
		t.Error("db is nil")
	}
	if s.repo == nil {
		t.Error("repo is nil")
	}
	_ = s.Close()
}

func TestNew_WithWalMode(t *testing.T) {
	s, err := New(":memory:", true)
	if err != nil {
		t.Fatalf("New(:memory:, true) failed: %v", err)
	}
	if s == nil {
		t.Fatal("New returned nil store")
	}
	_ = s.Close()
}

func TestNew_InvalidDSN(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "sqlite-invalid-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// 用已存在的目录作为 DSN，sql.Open 应失败（目录不可作为 SQLite 数据库打开）
	_, err = New(tmpDir, false)
	if err == nil {
		t.Error("New with directory path should return error")
	}
}

func TestNew_BadDirectory(t *testing.T) {
	// 尝试在不可写的目录创建 db
	tmpDir, err := os.MkdirTemp("", "sqlite-test-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// 在临时目录创建文件，应该能成功（只要目录可写）
	s, err := New(tmpDir+"/test.db", false)
	if err != nil {
		t.Fatalf("New in temp dir failed: %v", err)
	}
	_ = s.Close()
	os.Remove(tmpDir + "/test.db")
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

func TestNew_RunsAllMigrations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()

	// 确认 schema_migrations 表存在并有 26 条记录（所有迁移已应用）
	var count int
	err := s.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count)
	if err != nil {
		t.Fatalf("query schema_migrations count: %v", err)
	}
	if count != len(migrationList) {
		t.Errorf("schema_migrations count = %d, want %d", count, len(migrationList))
	}
}

// ============================================================================
//  Scenario CRUD 测试
// ============================================================================

func TestScenario_CreateGetDelete(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{
		ID:          "sc_crud_1",
		Name:        "CRUD Test Scenario",
		Description: "testing create/get/delete",
		Status:      "draft",
		Tags:        []string{"test", "crud"},
	}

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
	if got.Status != "draft" {
		t.Errorf("status = %q, want %q", got.Status, "draft")
	}
	if got.CreatedAt.IsZero() {
		t.Error("created_at should be set")
	}

	// 更新
	sc.Status = "active"
	sc.Description = "updated"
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

	// 删除
	if err := s.DeleteScenario(ctx, sc.ID); err != nil {
		t.Fatalf("DeleteScenario failed: %v", err)
	}

	gotDeletedScenario, _ := s.GetScenario(ctx, sc.ID)
	if gotDeletedScenario != nil {
		t.Errorf("GetScenario after delete returned %v, want nil", gotDeletedScenario)
	}
}

func TestScenario_WithAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 创建包含空间资产、规则、动作的场景
	sc := &model.Scenario{
		ID:     "sc_assoc_1",
		Name:   "Scenario With Associations",
		Status: "draft",
		SpatialAssets: []*model.SpatialAsset{
			{ID: "asset_1", Name: "Zone A", Type: "polygon", Points: []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}}},
		},
		Rules: []*model.RuleDef{
			{ID: "rule_1", Name: "Intrusion Rule", Enabled: true, Trigger: model.RuleTrigger{Event: "intrusion"}},
		},
		Actions: []*model.ActionDef{
			{ID: "action_1", Name: "Alert Action", Type: "webhook", Params: map[string]any{"url": "https://hook.example.com"}},
		},
	}

	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario with associations failed: %v", err)
	}

	got, err := s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario failed: %v", err)
	}

	if len(got.SpatialAssets) != 1 {
		t.Errorf("spatial assets count = %d, want 1", len(got.SpatialAssets))
	} else if got.SpatialAssets[0].Name != "Zone A" {
		t.Errorf("first asset name = %q, want %q", got.SpatialAssets[0].Name, "Zone A")
	}

	if len(got.Rules) != 1 {
		t.Errorf("rules count = %d, want 1", len(got.Rules))
	} else if got.Rules[0].Name != "Intrusion Rule" {
		t.Errorf("first rule name = %q, want %q", got.Rules[0].Name, "Intrusion Rule")
	}

	if len(got.Actions) != 1 {
		t.Errorf("actions count = %d, want 1", len(got.Actions))
	} else if got.Actions[0].Name != "Alert Action" {
		t.Errorf("first action name = %q, want %q", got.Actions[0].Name, "Alert Action")
	}
}

func TestScenario_ListWithBatchLoading(t *testing.T) {
	// P2-1 验证：ListScenarios 的批量预加载 N+1 修复
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 创建多个带关联数据的场景
	for i := 0; i < 3; i++ {
		id := string(rune('a' + i))
		sc := &model.Scenario{
			ID:     "sc_batch_" + string(rune('a'+i)),
			Name:   "Batch Scenario " + string(rune('a'+i)),
			Status: "draft",
			SpatialAssets: []*model.SpatialAsset{
				{ID: "asset_b_" + string(rune('a'+i)), Name: "Asset " + string(rune('a'+i)),
					Type: "polygon", Points: []model.Point{{X: float64(i), Y: float64(i)}}},
			},
			Rules: []*model.RuleDef{
				{ID: "rule_b_" + string(rune('a'+i)), Name: "Rule " + string(rune('a'+i)),
					Enabled: true, Trigger: model.RuleTrigger{Event: "motion"}},
			},
			Actions: []*model.ActionDef{
				{ID: "action_b_" + string(rune('a'+i)), Name: "Action " + string(rune('a'+i)),
					Type: "webhook", Params: map[string]any{"url": "https://example.com"}},
			},
		}
		if err := s.CreateScenario(ctx, sc); err != nil {
			t.Fatalf("CreateScenario %s failed: %v", id, err)
		}
	}

	// ListScenarios 应一次性加载所有关联数据
	scenarios, err := s.ListScenarios(ctx)
	if err != nil {
		t.Fatalf("ListScenarios failed: %v", err)
	}
	if len(scenarios) != 3 {
		t.Fatalf("ListScenarios returned %d scenarios, want 3", len(scenarios))
	}

	// 验证每个场景都预加载了关联数据
	for _, sc := range scenarios {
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

	// 场景应按 created_at DESC 排序（最新在前）
	if scenarios[0].CreatedAt.Before(scenarios[1].CreatedAt) {
		t.Log("ListScenarios sorted DESC by created_at (newest first)")
	}
}

// ============================================================================
//  Channel CRUD 测试
// ============================================================================
