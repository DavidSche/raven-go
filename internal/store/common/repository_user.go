package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  User CRUD
// ============================================================

func (r *Repository) SaveUser(ctx context.Context, u *model.UserRecord) error {
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO users (id, username, password_hash, display_name, role, status, last_login_at, password_change_required, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(id) DO UPDATE SET
			username=EXCLUDED.username, password_hash=EXCLUDED.password_hash, display_name=EXCLUDED.display_name,
			role=EXCLUDED.role, status=EXCLUDED.status, last_login_at=EXCLUDED.last_login_at,
			password_change_required=EXCLUDED.password_change_required, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9)),
		u.ID, u.Username, u.PasswordHash, u.DisplayName, u.Role, u.Status, u.LastLoginAt, u.PasswordChangeRequired, now, now,
	)
	if err != nil {
		return fmt.Errorf("save user: %w", err)
	}
	return nil
}

func (r *Repository) GetUser(ctx context.Context, id string) (*model.UserRecord, error) {
	var u model.UserRecord
	var lastLogin interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, display_name, role, status, last_login_at, password_change_required, created_at, updated_at FROM users WHERE id=`+r.Dialect.Placeholder(0), id,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Status, &lastLogin, &u.PasswordChangeRequired, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("user %s not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("query user: %w", err)
	}
	u.LastLoginAt = r.scanTimePtr(lastLogin)
	return &u, nil
}

func (r *Repository) GetUserByUsername(ctx context.Context, username string) (*model.UserRecord, error) {
	var u model.UserRecord
	var lastLogin interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, username, password_hash, display_name, role, status, last_login_at, password_change_required, created_at, updated_at FROM users WHERE username=`+r.Dialect.Placeholder(0), username,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Status, &lastLogin, &u.PasswordChangeRequired, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query user by username: %w", err)
	}
	u.LastLoginAt = r.scanTimePtr(lastLogin)
	return &u, nil
}

func (r *Repository) ListUsers(ctx context.Context) ([]*model.UserRecord, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, username, password_hash, display_name, role, status, last_login_at, password_change_required, created_at, updated_at FROM users ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("query users: %w", err)
	}
	defer rows.Close()

	var result []*model.UserRecord
	for rows.Next() {
		var u model.UserRecord
		var lastLogin interface{}
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.DisplayName, &u.Role, &u.Status,
			&lastLogin, &u.PasswordChangeRequired, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		u.LastLoginAt = r.scanTimePtr(lastLogin)
		result = append(result, &u)
	}
	return result, nil
}

// UpdateUser 全量更新用户记录（非 upsert），不存在时返回 error
func (r *Repository) UpdateUser(ctx context.Context, u *model.UserRecord) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE users SET username=%s, password_hash=%s, display_name=%s, role=%s, status=%s,
			last_login_at=%s, password_change_required=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
		u.Username, u.PasswordHash, u.DisplayName, u.Role, u.Status,
		u.LastLoginAt, u.PasswordChangeRequired, now, u.ID,
	)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("user %s not found", u.ID)
	}
	return nil
}

func (r *Repository) DeleteUser(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM users WHERE id=`+r.Dialect.Placeholder(0), id)
	return err
}

// PatchUserLastLogin 仅更新 last_login_at + updated_at
func (r *Repository) PatchUserLastLogin(ctx context.Context, id string) error {
	now := time.Now()
	var currentLogin interface{}
	if err := r.DB.QueryRowContext(ctx,
		`SELECT last_login_at FROM users WHERE id=`+r.Dialect.Placeholder(0), id,
	).Scan(&currentLogin); err != nil {
		return fmt.Errorf("query current last login: %w", err)
	}
	if current := r.scanTimePtr(currentLogin); current != nil && !now.After(*current) {
		now = current.Add(time.Nanosecond)
	}
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE users SET last_login_at=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		now, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch user last login: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("user %s not found", id)
	}
	return nil
}
