package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Model CRUD
// ============================================================

func (r *Repository) SaveModel(ctx context.Context, m *model.ModelRecord) error {
	classes := MustMarshal(m.Classes)
	now := time.Now()
	// Both PG and SQLite support INSERT ... ON CONFLICT DO UPDATE
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO models (id, type, model_path, num_threads, conf_threshold, iou_threshold, mask_threshold, input_size, num_classes, classes, half, int8, segmentation, task, description, enabled, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(id) DO UPDATE SET
			type=EXCLUDED.type, model_path=EXCLUDED.model_path,
			num_threads=EXCLUDED.num_threads, conf_threshold=EXCLUDED.conf_threshold, iou_threshold=EXCLUDED.iou_threshold,
			mask_threshold=EXCLUDED.mask_threshold,
			input_size=EXCLUDED.input_size, num_classes=EXCLUDED.num_classes, classes=EXCLUDED.classes, half=EXCLUDED.half,
			int8=EXCLUDED.int8, segmentation=EXCLUDED.segmentation, task=EXCLUDED.task, description=EXCLUDED.description, enabled=EXCLUDED.enabled, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11),
			r.Dialect.Placeholder(12), r.Dialect.Placeholder(13), r.Dialect.Placeholder(14),
			r.Dialect.Placeholder(15), r.Dialect.Placeholder(16), r.Dialect.Placeholder(17)),
		m.ID, m.Type, m.ModelPath, m.NumThreads, m.ConfThreshold, m.IOUThreshold, m.MaskThreshold,
		m.InputSize, m.NumClasses, classes, m.Half, m.Int8, m.Segmentation, m.Task, m.Description,
		m.Enabled, now, now,
	)
	if err != nil {
		return fmt.Errorf("save model: %w", err)
	}
	return nil
}

func (r *Repository) GetModel(ctx context.Context, id string) (*model.ModelRecord, error) {
	var m model.ModelRecord
	var classes string
	var createdAt, updatedAt interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, type, model_path, num_threads, conf_threshold, iou_threshold, mask_threshold, input_size, num_classes, classes, half, int8, segmentation, task, description, enabled, created_at, updated_at
		FROM models WHERE id = `+r.Dialect.Placeholder(0), id).Scan(
		&m.ID, &m.Type, &m.ModelPath, &m.NumThreads, &m.ConfThreshold, &m.IOUThreshold, &m.MaskThreshold,
		&m.InputSize, &m.NumClasses, &classes, &m.Half, &m.Int8, &m.Segmentation, &m.Task, &m.Description,
		&m.Enabled, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query model: %w", err)
	}
	if err := MustUnmarshal(classes, &m.Classes); err != nil {
		return nil, fmt.Errorf("unmarshal classes: %w", err)
	}
	m.CreatedAt = r.scanTime(createdAt)
	m.UpdatedAt = r.scanTime(updatedAt)
	return &m, nil
}

func (r *Repository) ListModels(ctx context.Context) ([]*model.ModelRecord, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, type, model_path, num_threads, conf_threshold, iou_threshold, mask_threshold, input_size, num_classes, classes, half, int8, segmentation, task, description, enabled, created_at, updated_at
		FROM models ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query models: %w", err)
	}
	defer rows.Close()

	var result []*model.ModelRecord
	for rows.Next() {
		var m model.ModelRecord
		var classes string
		var listCreatedAt, listUpdatedAt interface{}
		if err := rows.Scan(&m.ID, &m.Type, &m.ModelPath, &m.NumThreads, &m.ConfThreshold, &m.IOUThreshold, &m.MaskThreshold,
			&m.InputSize, &m.NumClasses, &classes, &m.Half, &m.Int8, &m.Segmentation, &m.Task, &m.Description,
			&m.Enabled, &listCreatedAt, &listUpdatedAt); err != nil {
			return nil, fmt.Errorf("scan model: %w", err)
		}
		if err := MustUnmarshal(classes, &m.Classes); err != nil {
			return nil, fmt.Errorf("unmarshal classes: %w", err)
		}
		m.CreatedAt = r.scanTime(listCreatedAt)
		m.UpdatedAt = r.scanTime(listUpdatedAt)
		result = append(result, &m)
	}
	return result, nil
}

// UpdateModel 全量更新模型记录（非 upsert），不存在时返回 error
func (r *Repository) UpdateModel(ctx context.Context, m *model.ModelRecord) error {
	classes := MustMarshal(m.Classes)
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE models SET type=%s, model_path=%s, num_threads=%s, conf_threshold=%s, iou_threshold=%s, mask_threshold=%s,
			input_size=%s, num_classes=%s, classes=%s, half=%s, int8=%s, segmentation=%s, task=%s, description=%s, enabled=%s, updated_at=%s
			WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11),
			r.Dialect.Placeholder(12), r.Dialect.Placeholder(13), r.Dialect.Placeholder(14),
			r.Dialect.Placeholder(15), r.Dialect.Placeholder(16)),
		m.Type, m.ModelPath, m.NumThreads, m.ConfThreshold, m.IOUThreshold, m.MaskThreshold,
		m.InputSize, m.NumClasses, classes, m.Half, m.Int8, m.Segmentation, m.Task, m.Description,
		m.Enabled, now, m.ID,
	)
	if err != nil {
		return fmt.Errorf("update model: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("model %s not found", m.ID)
	}
	return nil
}

// PatchModelEnabled 仅更新模型的 enabled 标志 + updated_at，避免全字段覆盖
func (r *Repository) PatchModelEnabled(ctx context.Context, id string, enabled bool) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE models SET enabled=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		enabled, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch model enabled: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("model %s not found", id)
	}
	return nil
}

func (r *Repository) DeleteModel(ctx context.Context, id string) error {
	// 引用检查：profile.model_key 引用该 model 时拒绝删除，避免部署时 validateScenarioForDeploy 报错
	var refCount int
	if err := r.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM profiles WHERE model_key = `+r.Dialect.Placeholder(0), id,
	).Scan(&refCount); err != nil {
		return fmt.Errorf("check model references: %w", err)
	}
	if refCount > 0 {
		return fmt.Errorf("model %s is referenced by %d profile(s), remove references before deleting", id, refCount)
	}
	_, err := r.DB.ExecContext(ctx, `DELETE FROM models WHERE id = `+r.Dialect.Placeholder(0), id)
	return err
}
