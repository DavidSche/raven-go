package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ============================================================
//  AI Global Config
// ============================================================

func (r *Repository) GetAIGlobalConfig(ctx context.Context, key string) (string, error) {
	var value string
	err := r.DB.QueryRowContext(ctx,
		`SELECT value FROM ai_global_config WHERE key = `+r.Dialect.Placeholder(0), key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("query ai global config: %w", err)
	}
	return value, nil
}

func (r *Repository) SaveAIGlobalConfig(ctx context.Context, key, value string) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO ai_global_config (key, value, updated_at) VALUES (%s, %s, %s)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		key, value, now,
	)
	if err != nil {
		return fmt.Errorf("save ai global config: %w", err)
	}
	return nil
}
