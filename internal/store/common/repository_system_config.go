package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  SystemConfig CRUD
// ============================================================

func (r *Repository) SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO system_configs (id, category, key, value, value_type, description, is_public, sort_order, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(category, key) DO UPDATE SET
			value=EXCLUDED.value, value_type=EXCLUDED.value_type, description=EXCLUDED.description,
			is_public=EXCLUDED.is_public, sort_order=EXCLUDED.sort_order, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
		c.ID, c.Category, c.Key, c.Value, c.ValueType, c.Description, c.IsPublic, c.SortOrder, now,
	)
	if err != nil {
		return fmt.Errorf("save system config: %w", err)
	}
	return nil
}

func (r *Repository) GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error) {
	var c model.SystemConfig
	var sysUpdatedAt interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, category, key, value, value_type, description, is_public, sort_order, updated_at
		FROM system_configs WHERE category=`+r.Dialect.Placeholder(0)+` AND key=`+r.Dialect.Placeholder(1), category, key,
	).Scan(&c.ID, &c.Category, &c.Key, &c.Value, &c.ValueType, &c.Description, &c.IsPublic, &c.SortOrder, &sysUpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query system config: %w", err)
	}
	c.UpdatedAt = r.scanTime(sysUpdatedAt)
	return &c, nil
}

func (r *Repository) ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error) {
	var rows *sql.Rows
	var err error
	if category != "" {
		rows, err = r.DB.QueryContext(ctx,
			`SELECT id, category, key, value, value_type, description, is_public, sort_order, updated_at FROM system_configs WHERE category=`+r.Dialect.Placeholder(0)+` ORDER BY sort_order, key`, category)
	} else {
		rows, err = r.DB.QueryContext(ctx,
			`SELECT id, category, key, value, value_type, description, is_public, sort_order, updated_at FROM system_configs ORDER BY category, sort_order, key`)
	}
	if err != nil {
		return nil, fmt.Errorf("query system configs: %w", err)
	}
	defer rows.Close()

	var result []*model.SystemConfig
	for rows.Next() {
		var c model.SystemConfig
		var listScreatedAt interface{}
		if err := rows.Scan(&c.ID, &c.Category, &c.Key, &c.Value, &c.ValueType, &c.Description, &c.IsPublic, &c.SortOrder, &listScreatedAt); err != nil {
			return nil, fmt.Errorf("scan system config: %w", err)
		}
		c.UpdatedAt = r.scanTime(listScreatedAt)
		result = append(result, &c)
	}
	return result, nil
}

func (r *Repository) ListSystemConfigCategories(ctx context.Context) ([]string, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT DISTINCT category FROM system_configs ORDER BY category`)
	if err != nil {
		return nil, fmt.Errorf("query system config categories: %w", err)
	}
	defer rows.Close()

	var result []string
	for rows.Next() {
		var cat string
		if err := rows.Scan(&cat); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		result = append(result, cat)
	}
	return result, nil
}

func (r *Repository) DeleteSystemConfig(ctx context.Context, category, key string) error {
	_, err := r.DB.ExecContext(ctx,
		`DELETE FROM system_configs WHERE category=`+r.Dialect.Placeholder(0)+` AND key=`+r.Dialect.Placeholder(1), category, key)
	return err
}

func (r *Repository) BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, c := range configs {
		now := time.Now()
		_, err := tx.ExecContext(ctx,
			fmt.Sprintf(`INSERT INTO system_configs (id, category, key, value, value_type, description, is_public, sort_order, updated_at)
			VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)
			ON CONFLICT(category, key) DO UPDATE SET
			 value=EXCLUDED.value, value_type=EXCLUDED.value_type, description=EXCLUDED.description,
			 is_public=EXCLUDED.is_public, sort_order=EXCLUDED.sort_order, updated_at=EXCLUDED.updated_at`,
				r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
				r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
				r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
			c.ID, c.Category, c.Key, c.Value, c.ValueType, c.Description, c.IsPublic, c.SortOrder, now,
		)
		if err != nil {
			return fmt.Errorf("batch save system config %s/%s: %w", c.Category, c.Key, err)
		}
	}
	return tx.Commit()
}
