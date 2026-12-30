package common

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Profile CRUD
// ============================================================

func (r *Repository) SaveProfile(ctx context.Context, p *model.ProfileRecord) error {
	pipeline := MustMarshalPipeline(p.Pipeline)
	dslRules := MustMarshal(p.DSLRules)
	dag := ""
	// P4: 显式 nil→空串（json.Marshal(nil *json.RawMessage) 会产出 "null" 字面量，污染 TEXT 列）
	if p.PipelineDAG != nil {
		dag = string(*p.PipelineDAG)
	}
	now := time.Now()
	version := p.Version
	if version == 0 {
		version = 1
	}
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO profiles (name, description, model_key, target_fps, version, pipeline, dsl_rules, graph, pipeline_dag, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(name) DO UPDATE SET
			description=EXCLUDED.description, model_key=EXCLUDED.model_key, target_fps=EXCLUDED.target_fps,
			version=EXCLUDED.version, pipeline=EXCLUDED.pipeline, dsl_rules=EXCLUDED.dsl_rules, graph=EXCLUDED.graph, pipeline_dag=EXCLUDED.pipeline_dag, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10)),
		p.Name, p.Description, p.ModelKey, p.TargetFPS, version, pipeline, dslRules, p.Graph, dag, now, now,
	)
	if err != nil {
		return fmt.Errorf("save profile: %w", err)
	}
	return nil
}

func (r *Repository) GetProfile(ctx context.Context, name string) (*model.ProfileRecord, error) {
	var p model.ProfileRecord
	var pipeline, dslRules string
	// 生产迁移 ALTER TABLE ADD COLUMN pipeline_dag 无 DEFAULT，存量行为 NULL；
	// 用 sql.NullString 扫描避免 "converting NULL to string" 报错（E2E 实测发现）
	var dag sql.NullString
	var profCreatedAt, profUpdatedAt interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT name, description, model_key, target_fps, version, pipeline, dsl_rules, graph, pipeline_dag, created_at, updated_at
		FROM profiles WHERE name = `+r.Dialect.Placeholder(0), name,
	).Scan(&p.Name, &p.Description, &p.ModelKey, &p.TargetFPS, &p.Version, &pipeline, &dslRules, &p.Graph, &dag, &profCreatedAt, &profUpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query profile: %w", err)
	}
	if pipeline != "" {
		var pd model.PipelineDef
		if err := MustUnmarshal(pipeline, &pd); err != nil {
			return nil, fmt.Errorf("unmarshal pipeline: %w", err)
		}
		p.Pipeline = &pd
	}
	if dag.Valid && dag.String != "" {
		raw := json.RawMessage(dag.String)
		p.PipelineDAG = &raw
	}
	if err := MustUnmarshal(dslRules, &p.DSLRules); err != nil {
		return nil, fmt.Errorf("unmarshal dslRules: %w", err)
	}
	p.CreatedAt = r.scanTime(profCreatedAt)
	p.UpdatedAt = r.scanTime(profUpdatedAt)
	return &p, nil
}

func (r *Repository) ListProfiles(ctx context.Context) ([]*model.ProfileRecord, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT name, description, model_key, target_fps, version, pipeline, dsl_rules, graph, pipeline_dag, created_at, updated_at
		FROM profiles ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("query profiles: %w", err)
	}
	defer rows.Close()

	var result []*model.ProfileRecord
	for rows.Next() {
		var p model.ProfileRecord
		var pipeline, dslRules string
		var dag sql.NullString
		var listPcreatedAt, listPupdatedAt interface{}
		if err := rows.Scan(&p.Name, &p.Description, &p.ModelKey, &p.TargetFPS, &p.Version, &pipeline, &dslRules, &p.Graph, &dag, &listPcreatedAt, &listPupdatedAt); err != nil {
			return nil, fmt.Errorf("scan profile: %w", err)
		}
		if pipeline != "" {
			var pd model.PipelineDef
			if err := MustUnmarshal(pipeline, &pd); err != nil {
				return nil, fmt.Errorf("unmarshal pipeline: %w", err)
			}
			p.Pipeline = &pd
		}
		if dag.Valid && dag.String != "" {
			raw := json.RawMessage(dag.String)
			p.PipelineDAG = &raw
		}
		if err := MustUnmarshal(dslRules, &p.DSLRules); err != nil {
			return nil, fmt.Errorf("unmarshal dslRules: %w", err)
		}
		p.CreatedAt = r.scanTime(listPcreatedAt)
		p.UpdatedAt = r.scanTime(listPupdatedAt)
		result = append(result, &p)
	}
	return result, nil
}

// UpdateProfile 全量更新配置记录（非 upsert），不存在时返回 error
func (r *Repository) UpdateProfile(ctx context.Context, p *model.ProfileRecord) error {
	pipeline := MustMarshalPipeline(p.Pipeline)
	dslRules := MustMarshal(p.DSLRules)
	dag := ""
	if p.PipelineDAG != nil {
		dag = string(*p.PipelineDAG)
	}
	now := time.Now()
	version := p.Version
	if version == 0 {
		version = 1
	}
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE profiles SET description=%s, model_key=%s, target_fps=%s, version=%s, pipeline=%s, dsl_rules=%s, graph=%s, pipeline_dag=%s, updated_at=%s WHERE name=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9)),
		p.Description, p.ModelKey, p.TargetFPS, version, pipeline, dslRules, p.Graph, dag, now, p.Name,
	)
	if err != nil {
		return fmt.Errorf("update profile: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("profile %s not found", p.Name)
	}
	return nil
}

func (r *Repository) DeleteProfile(ctx context.Context, name string) error {
	// 引用检查：channel.profile 引用该 profile 时拒绝删除，避免运行时找不到 profile
	var refCount int
	if err := r.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM channels WHERE profile = `+r.Dialect.Placeholder(0), name,
	).Scan(&refCount); err != nil {
		return fmt.Errorf("check profile references: %w", err)
	}
	if refCount > 0 {
		return fmt.Errorf("profile %s is referenced by %d channel(s), remove references before deleting", name, refCount)
	}
	_, err := r.DB.ExecContext(ctx, `DELETE FROM profiles WHERE name = `+r.Dialect.Placeholder(0), name)
	return err
}
