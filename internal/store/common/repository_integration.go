package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Integration CRUD
// ============================================================

func (r *Repository) CreateIntegration(ctx context.Context, i *model.Integration) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO integrations (id, name, type, status, description, config, subscriptions, tags, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9)),
		i.ID, i.Name, i.Type, i.Status, i.Description,
		MustMarshal(i.Config), MustMarshal(i.Subscriptions), MustMarshal(i.Tags), now, now,
	)
	if err != nil {
		return fmt.Errorf("insert integration: %w", err)
	}
	return nil
}

func (r *Repository) GetIntegration(ctx context.Context, id string) (*model.Integration, error) {
	var integ model.Integration
	var config, subs, tags string
	var createdAt, updatedAt interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, name, type, status, description, config, subscriptions, tags, created_at, updated_at
		FROM integrations WHERE id=`+r.Dialect.Placeholder(0), id,
	).Scan(&integ.ID, &integ.Name, &integ.Type, &integ.Status, &integ.Description,
		&config, &subs, &tags, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("integration %s not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("query integration: %w", err)
	}
	if err := MustUnmarshal(config, &integ.Config); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	if err := MustUnmarshal(subs, &integ.Subscriptions); err != nil {
		return nil, fmt.Errorf("unmarshal subs: %w", err)
	}
	if err := MustUnmarshal(tags, &integ.Tags); err != nil {
		return nil, fmt.Errorf("unmarshal tags: %w", err)
	}
	integ.CreatedAt = r.scanTime(createdAt)
	integ.UpdatedAt = r.scanTime(updatedAt)
	return &integ, nil
}

func (r *Repository) ListIntegrations(ctx context.Context) ([]*model.Integration, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, name, type, status, description, config, subscriptions, tags, created_at, updated_at
		FROM integrations ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query integrations: %w", err)
	}
	defer rows.Close()

	var result []*model.Integration
	for rows.Next() {
		var integ model.Integration
		var config, subs, tags string
		var createdAt, updatedAt interface{}
		if err := rows.Scan(&integ.ID, &integ.Name, &integ.Type, &integ.Status, &integ.Description,
			&config, &subs, &tags, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan integration: %w", err)
		}
		if err := MustUnmarshal(config, &integ.Config); err != nil {
			return nil, fmt.Errorf("unmarshal config: %w", err)
		}
		if err := MustUnmarshal(subs, &integ.Subscriptions); err != nil {
			return nil, fmt.Errorf("unmarshal subs: %w", err)
		}
		if err := MustUnmarshal(tags, &integ.Tags); err != nil {
			return nil, fmt.Errorf("unmarshal tags: %w", err)
		}
		integ.CreatedAt = r.scanTime(createdAt)
		integ.UpdatedAt = r.scanTime(updatedAt)
		result = append(result, &integ)
	}
	return result, nil
}

// ListIntegrationsByType 按类型查询集成
func (r *Repository) ListIntegrationsByType(ctx context.Context, intType string) ([]*model.Integration, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, name, type, status, description, config, subscriptions, tags, created_at, updated_at
		FROM integrations WHERE type=`+r.Dialect.Placeholder(0)+` ORDER BY created_at DESC`, intType)
	if err != nil {
		return nil, fmt.Errorf("query integrations by type: %w", err)
	}
	defer rows.Close()

	var result []*model.Integration
	for rows.Next() {
		var integ model.Integration
		var config, subs, tags string
		var createdAt, updatedAt interface{}
		if err := rows.Scan(&integ.ID, &integ.Name, &integ.Type, &integ.Status, &integ.Description,
			&config, &subs, &tags, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan integration: %w", err)
		}
		if err := MustUnmarshal(config, &integ.Config); err != nil {
			return nil, fmt.Errorf("unmarshal config: %w", err)
		}
		if err := MustUnmarshal(subs, &integ.Subscriptions); err != nil {
			return nil, fmt.Errorf("unmarshal subs: %w", err)
		}
		if err := MustUnmarshal(tags, &integ.Tags); err != nil {
			return nil, fmt.Errorf("unmarshal tags: %w", err)
		}
		integ.CreatedAt = r.scanTime(createdAt)
		integ.UpdatedAt = r.scanTime(updatedAt)
		result = append(result, &integ)
	}
	return result, nil
}

func (r *Repository) UpdateIntegration(ctx context.Context, i *model.Integration) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE integrations SET name=%s, type=%s, status=%s, description=%s, config=%s, subscriptions=%s, tags=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
		i.Name, i.Type, i.Status, i.Description,
		MustMarshal(i.Config), MustMarshal(i.Subscriptions), MustMarshal(i.Tags), now, i.ID,
	)
	if err != nil {
		return fmt.Errorf("update integration: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("integration %s not found", i.ID)
	}
	return nil
}

func (r *Repository) DeleteIntegration(ctx context.Context, id string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM integrations WHERE id=`+r.Dialect.Placeholder(0), id)
	if err != nil {
		return fmt.Errorf("delete integration: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("integration %s not found", id)
	}
	return nil
}

// PatchIntegrationStatus 仅更新 status + updated_at，避免全字段覆盖
func (r *Repository) PatchIntegrationStatus(ctx context.Context, id, status string) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE integrations SET status=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		status, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch integration status: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("integration %s not found", id)
	}
	return nil
}
