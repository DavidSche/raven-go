package common

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestProfilePipelineDAG_RoundTrip(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	raw := json.RawMessage(`{"nodes":[{"id":"a","stage":"decoder","enabled":true},{"id":"b","stage":"inferencer","enabled":true}],"edges":[{"from":"a","to":"b"}]}`)
	p := &model.ProfileRecord{
		Name:        "dag-profile",
		Description: "DAG profile",
		ModelKey:    "m1",
		Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
			{Name: "decoder", Enabled: true, ChannelRef: "cam1"},
			{Name: "inferencer", Enabled: true, ModelKey: "m1", Mode: "roi"},
		}},
		PipelineDAG: &raw,
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	got, err := repo.GetProfile(ctx, "dag-profile")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got == nil {
		t.Fatal("GetProfile returned nil")
	}
	if got.PipelineDAG == nil || string(*got.PipelineDAG) != string(raw) {
		t.Errorf("PipelineDAG round-trip mismatch: got %s, want %s", safeDAG(got.PipelineDAG), string(raw))
	}
	if got.Pipeline == nil || len(got.Pipeline.Stages) != 2 || got.Pipeline.Stages[0].ChannelRef != "cam1" {
		t.Errorf("Pipeline should round-trip, got %+v", got.Pipeline)
	}
}

func TestProfilePipelineDAG_Nil_RoundTrip(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	p := &model.ProfileRecord{
		Name: "plain-profile",
		Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
			{Name: "decoder", Enabled: true},
		}},
	}
	if err := repo.SaveProfile(ctx, p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	got, err := repo.GetProfile(ctx, "plain-profile")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got.PipelineDAG != nil {
		t.Errorf("nil PipelineDAG should round-trip as nil, got %s", safeDAG(got.PipelineDAG))
	}

	// ListProfiles 也应正确扫描新增列
	list, err := repo.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(list) != 1 || list[0].PipelineDAG != nil {
		t.Errorf("ListProfiles should scan pipeline_dag column, got %+v", list)
	}
}

func TestProfilePipelineDAG_Update(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	base := &model.ProfileRecord{Name: "upd-profile", Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "decoder", Enabled: true}}}}
	if err := repo.SaveProfile(ctx, base); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	raw := json.RawMessage(`{"nodes":[{"id":"a","stage":"decoder","enabled":true}],"edges":[]}`)
	base.PipelineDAG = &raw
	if err := repo.UpdateProfile(ctx, base); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	got, err := repo.GetProfile(ctx, "upd-profile")
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got.PipelineDAG == nil || string(*got.PipelineDAG) != string(raw) {
		t.Errorf("UpdateProfile should persist pipeline_dag, got %s", safeDAG(got.PipelineDAG))
	}
}

func TestProfilePipelineDAG_NullColumn_FromLegacyMigration(t *testing.T) {
	// 复现生产迁移语义：ALTER TABLE ADD COLUMN pipeline_dag TEXT（无 DEFAULT）→ 存量行该列为 NULL。
	// 此前用 var dag string 扫描会报 "converting NULL to string is unsupported"（E2E 实测发现），
	// 修复为 sql.NullString 后必须能正常扫描。
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	// 按迁移语义把已有行（SaveProfile 写入的空串）置为 NULL，模拟存量数据
	if _, err := repo.DB.ExecContext(ctx, `UPDATE profiles SET pipeline_dag = NULL`); err != nil {
		t.Fatalf("set NULL: %v", err)
	}

	// 直接 SQL 插入一条 NULL pipeline_dag 的旧式行（绕过 Repository 的显式空串逻辑）
	if _, err := repo.DB.ExecContext(ctx,
		`INSERT INTO profiles (name, description, model_key, target_fps, version, pipeline, dsl_rules, graph, pipeline_dag)
		 VALUES ('legacy-null', '', 'm1', 25, 1, '{}', '[]', '', NULL)`); err != nil {
		t.Fatalf("insert legacy NULL row: %v", err)
	}

	got, err := repo.GetProfile(ctx, "legacy-null")
	if err != nil {
		t.Fatalf("GetProfile on NULL pipeline_dag: %v", err)
	}
	if got == nil {
		t.Fatal("GetProfile returned nil")
	}
	if got.PipelineDAG != nil {
		t.Errorf("NULL pipeline_dag should scan as nil, got %s", safeDAG(got.PipelineDAG))
	}

	list, err := repo.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles on NULL pipeline_dag: %v", err)
	}
	var found bool
	for _, p := range list {
		if p.Name == "legacy-null" {
			found = true
			if p.PipelineDAG != nil {
				t.Errorf("NULL pipeline_dag should scan as nil in list, got %s", safeDAG(p.PipelineDAG))
			}
		}
	}
	if !found {
		t.Error("legacy-null row missing from ListProfiles")
	}
}

func safeDAG(dag *json.RawMessage) string {
	if dag == nil {
		return "<nil>"
	}
	return string(*dag)
}
