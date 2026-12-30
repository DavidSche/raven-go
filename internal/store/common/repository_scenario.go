package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Scenario CRUD
// ============================================================

func (r *Repository) CreateScenario(ctx context.Context, sc *model.Scenario) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO scenarios (id, name, description, status, channel_refs, channel_bindings, pipeline, default_pipeline, tags, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10)),
		sc.ID, sc.Name, sc.Description, sc.Status,
		MustMarshal(sc.ChannelRefs), MustMarshal(sc.ChannelBindings),
		MustMarshalPipeline(sc.Pipeline), MustMarshalPipeline(sc.DefaultPipeline),
		MustMarshal(sc.Tags), now, now,
	)
	if err != nil {
		return fmt.Errorf("insert scenario: %w", err)
	}
	return nil
}

func (r *Repository) GetScenario(ctx context.Context, id string) (*model.Scenario, error) {
	row := r.DB.QueryRowContext(ctx,
		`SELECT id, name, description, status, channel_refs, channel_bindings, pipeline, default_pipeline, tags, created_at, updated_at
		FROM scenarios WHERE id = `+r.Dialect.Placeholder(0), id)

	sc, err := r.scanScenario(row)
	if err != nil {
		return nil, err
	}
	return sc, nil
}

func (r *Repository) ListScenarios(ctx context.Context) ([]*model.Scenario, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, name, description, status, channel_refs, channel_bindings, pipeline, default_pipeline, tags, created_at, updated_at FROM scenarios ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query scenarios: %w", err)
	}
	defer rows.Close()

	var result []*model.Scenario
	for rows.Next() {
		sc, err := r.scanScenarioRows(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, sc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate scenarios: %w", err)
	}
	return result, nil
}

func (r *Repository) UpdateScenario(ctx context.Context, sc *model.Scenario) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE scenarios SET name=%s, description=%s, status=%s, channel_refs=%s, channel_bindings=%s, pipeline=%s, default_pipeline=%s, tags=%s, updated_at=%s
		WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9)),
		sc.Name, sc.Description, sc.Status,
		MustMarshal(sc.ChannelRefs), MustMarshal(sc.ChannelBindings),
		MustMarshalPipeline(sc.Pipeline), MustMarshalPipeline(sc.DefaultPipeline),
		MustMarshal(sc.Tags), now, sc.ID,
	)
	if err != nil {
		return fmt.Errorf("update scenario: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("scenario %s not found", sc.ID)
	}
	return nil
}

func (r *Repository) DeleteScenario(ctx context.Context, id string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM scenarios WHERE id=`+r.Dialect.Placeholder(0), id)
	if err != nil {
		return fmt.Errorf("delete scenario: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("scenario %s not found", id)
	}
	return nil
}

// scanScenario 扫描单行 Scenario（QueryRow 版本）
func (r *Repository) scanScenario(row *sql.Row) (*model.Scenario, error) {
	var sc model.Scenario
	var channelRefs, channelBindings, pipeline, defaultPipeline, tags string
	var createdAt, updatedAt interface{}
	err := row.Scan(&sc.ID, &sc.Name, &sc.Description, &sc.Status,
		&channelRefs, &channelBindings, &pipeline, &defaultPipeline, &tags,
		&createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("scenario not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan scenario: %w", err)
	}
	if err := MustUnmarshal(channelRefs, &sc.ChannelRefs); err != nil {
		return nil, fmt.Errorf("unmarshal channelRefs: %w", err)
	}
	if err := MustUnmarshal(channelBindings, &sc.ChannelBindings); err != nil {
		return nil, fmt.Errorf("unmarshal channelBindings: %w", err)
	}
	if pipeline != "" {
		var p model.PipelineDef
		if err := MustUnmarshal(pipeline, &p); err != nil {
			return nil, fmt.Errorf("unmarshal pipeline: %w", err)
		}
		sc.Pipeline = &p
	}
	if defaultPipeline != "" {
		var p model.PipelineDef
		if err := MustUnmarshal(defaultPipeline, &p); err != nil {
			return nil, fmt.Errorf("unmarshal defaultPipeline: %w", err)
		}
		sc.DefaultPipeline = &p
	}
	if err := MustUnmarshal(tags, &sc.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tags: %w", err)
	}
	sc.CreatedAt = r.scanTime(createdAt)
	sc.UpdatedAt = r.scanTime(updatedAt)
	return &sc, nil
}

// scanScenarioRows 扫描行（Rows 版本）
func (r *Repository) scanScenarioRows(rows *sql.Rows) (*model.Scenario, error) {
	var sc model.Scenario
	var channelRefs, channelBindings, pipeline, defaultPipeline, tags string
	var createdAt, updatedAt interface{}
	err := rows.Scan(&sc.ID, &sc.Name, &sc.Description, &sc.Status,
		&channelRefs, &channelBindings, &pipeline, &defaultPipeline, &tags,
		&createdAt, &updatedAt)
	if err != nil {
		return nil, fmt.Errorf("scan scenario: %w", err)
	}
	if err := MustUnmarshal(channelRefs, &sc.ChannelRefs); err != nil {
		return nil, fmt.Errorf("unmarshal channelRefs: %w", err)
	}
	if err := MustUnmarshal(channelBindings, &sc.ChannelBindings); err != nil {
		return nil, fmt.Errorf("unmarshal channelBindings: %w", err)
	}
	if pipeline != "" {
		var p model.PipelineDef
		if err := MustUnmarshal(pipeline, &p); err != nil {
			return nil, fmt.Errorf("unmarshal pipeline: %w", err)
		}
		sc.Pipeline = &p
	}
	if defaultPipeline != "" {
		var p model.PipelineDef
		if err := MustUnmarshal(defaultPipeline, &p); err != nil {
			return nil, fmt.Errorf("unmarshal defaultPipeline: %w", err)
		}
		sc.DefaultPipeline = &p
	}
	if err := MustUnmarshal(tags, &sc.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tags: %w", err)
	}
	sc.CreatedAt = r.scanTime(createdAt)
	sc.UpdatedAt = r.scanTime(updatedAt)
	return &sc, nil
}

// ============================================================
//  SpatialAsset CRUD
// ============================================================

func (r *Repository) CreateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO spatial_assets (id, scenario_id, name, type, points, channel_id, metadata, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
		a.ID, scenarioID, a.Name, a.Type, MustMarshal(a.Points), a.ChannelID, MustMarshal(a.Metadata), now, now,
	)
	if err != nil {
		return fmt.Errorf("insert spatial asset: %w", err)
	}
	return nil
}

func (r *Repository) ListSpatialAssets(ctx context.Context, scenarioID string) ([]*model.SpatialAsset, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, scenario_id, name, type, points, channel_id, metadata, created_at, updated_at
		FROM spatial_assets WHERE scenario_id=`+r.Dialect.Placeholder(0)+` ORDER BY created_at`, scenarioID)
	if err != nil {
		return nil, fmt.Errorf("query spatial assets: %w", err)
	}
	defer rows.Close()

	var result []*model.SpatialAsset
	for rows.Next() {
		var a model.SpatialAsset
		var points, metadata string
		var createdAt, updatedAt interface{}
		var sid string
		if err := rows.Scan(&a.ID, &sid, &a.Name, &a.Type, &points, &a.ChannelID, &metadata, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan spatial asset: %w", err)
		}
		if err := MustUnmarshal(points, &a.Points); err != nil {
			return nil, fmt.Errorf("unmarshal points: %w", err)
		}
		if err := MustUnmarshal(metadata, &a.Metadata); err != nil {
			return nil, fmt.Errorf("unmarshal metadata: %w", err)
		}
		a.CreatedAt = r.scanTime(createdAt)
		a.UpdatedAt = r.scanTime(updatedAt)
		result = append(result, &a)
	}
	return result, nil
}

// ============================================================
//  SpatialAsset CRUD (continued)
// ============================================================

func (r *Repository) GetSpatialAsset(ctx context.Context, scenarioID string, assetID string) (*model.SpatialAsset, error) {
	var a model.SpatialAsset
	var points, metadata string
	var createdAt, updatedAt interface{}
	var sid string
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, scenario_id, name, type, points, channel_id, metadata, created_at, updated_at
		FROM spatial_assets WHERE id=`+r.Dialect.Placeholder(0)+` AND scenario_id=`+r.Dialect.Placeholder(1), assetID, scenarioID,
	).Scan(&a.ID, &sid, &a.Name, &a.Type, &points, &a.ChannelID, &metadata, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("spatial asset %s not found in scenario %s", assetID, scenarioID)
	}
	if err != nil {
		return nil, fmt.Errorf("query spatial asset: %w", err)
	}
	if err := MustUnmarshal(points, &a.Points); err != nil {
		return nil, fmt.Errorf("unmarshal points: %w", err)
	}
	if err := MustUnmarshal(metadata, &a.Metadata); err != nil {
		return nil, fmt.Errorf("unmarshal metadata: %w", err)
	}
	a.CreatedAt = r.scanTime(createdAt)
	a.UpdatedAt = r.scanTime(updatedAt)
	return &a, nil
}

func (r *Repository) UpdateSpatialAsset(ctx context.Context, scenarioID string, a *model.SpatialAsset) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE spatial_assets SET name=%s, type=%s, points=%s, channel_id=%s, metadata=%s, updated_at=%s
		WHERE id=%s AND scenario_id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7)),
		a.Name, a.Type, MustMarshal(a.Points), a.ChannelID, MustMarshal(a.Metadata), now, a.ID, scenarioID,
	)
	if err != nil {
		return fmt.Errorf("update spatial asset: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("spatial asset %s not found in scenario %s", a.ID, scenarioID)
	}
	return nil
}

func (r *Repository) DeleteSpatialAsset(ctx context.Context, scenarioID string, assetID string) error {
	res, err := r.DB.ExecContext(ctx,
		`DELETE FROM spatial_assets WHERE id=`+r.Dialect.Placeholder(0)+` AND scenario_id=`+r.Dialect.Placeholder(1), assetID, scenarioID)
	if err != nil {
		return fmt.Errorf("delete spatial asset: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("spatial asset %s not found in scenario %s", assetID, scenarioID)
	}
	return nil
}
