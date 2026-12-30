package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Notification CRUD
// ============================================================

func (r *Repository) CreateNotification(ctx context.Context, n *model.Notification) error {
	metadataJSON := MustMarshal(n.Metadata)
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO notifications (id, type, severity, title, message, source, channel_id, scenario_id, metadata, acknowledged, created_at, acknowledged_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11)),
		n.ID, n.Type, n.Severity, n.Title, n.Message, n.Source, n.ChannelID, n.ScenarioID,
		metadataJSON, n.Acknowledged, n.CreatedAt, n.AcknowledgedAt,
	)
	if err != nil {
		return fmt.Errorf("create notification: %w", err)
	}
	return nil
}

func (r *Repository) GetNotification(ctx context.Context, id string) (*model.Notification, error) {
	n := &model.Notification{}
	var metadataStr string
	var notifCa, notifAa interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, type, severity, title, message, source, channel_id, scenario_id, metadata, acknowledged, created_at, acknowledged_at
		FROM notifications WHERE id = `+r.Dialect.Placeholder(0), id).Scan(
		&n.ID, &n.Type, &n.Severity, &n.Title, &n.Message, &n.Source, &n.ChannelID, &n.ScenarioID,
		&metadataStr, &n.Acknowledged, &notifCa, &notifAa)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan notification: %w", err)
	}
	if metadataStr != "" {
		if err := MustUnmarshal(metadataStr, &n.Metadata); err != nil {
			return nil, fmt.Errorf("unmarshal metadataStr: %w", err)
		}
	}
	n.CreatedAt = r.scanTime(notifCa)
	n.AcknowledgedAt = r.scanTimePtr(notifAa)
	return n, nil
}

func (r *Repository) AcknowledgeNotification(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx,
		"UPDATE notifications SET acknowledged = true, acknowledged_at = "+r.Dialect.Placeholder(0)+" WHERE id = "+r.Dialect.Placeholder(1),
		time.Now(), id)
	return err
}

func (r *Repository) AcknowledgeAllNotifications(ctx context.Context) error {
	_, err := r.DB.ExecContext(ctx,
		"UPDATE notifications SET acknowledged = true, acknowledged_at = "+r.Dialect.Placeholder(0)+" WHERE acknowledged = false",
		time.Now())
	return err
}

func (r *Repository) DeleteNotification(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, "DELETE FROM notifications WHERE id = "+r.Dialect.Placeholder(0), id)
	return err
}

func (r *Repository) CleanupOldNotifications(ctx context.Context, maxAge time.Duration) (int, error) {
	cutoff := time.Now().Add(-maxAge)
	result, err := r.DB.ExecContext(ctx, "DELETE FROM notifications WHERE created_at < "+r.Dialect.Placeholder(0), cutoff)
	if err != nil {
		return 0, fmt.Errorf("cleanup old notifications: %w", err)
	}
	affected, _ := result.RowsAffected()
	return int(affected), nil
}

func (r *Repository) GetUnreadNotificationCount(ctx context.Context) (int, error) {
	var count int
	err := r.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM notifications WHERE acknowledged = false").Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("get unread notification count: %w", err)
	}
	return count, nil
}

func (r *Repository) ListNotifications(ctx context.Context, opts model.NotificationListOpts) ([]*model.Notification, int, error) {
	where := "WHERE 1=1"
	args := []any{}

	if opts.Severity != "" {
		where += fmt.Sprintf(" AND severity = %s", r.Dialect.Placeholder(len(args)))
		args = append(args, opts.Severity)
	}
	if opts.Type != "" {
		where += fmt.Sprintf(" AND type = %s", r.Dialect.Placeholder(len(args)))
		args = append(args, opts.Type)
	}
	if opts.Source != "" {
		where += fmt.Sprintf(" AND source = %s", r.Dialect.Placeholder(len(args)))
		args = append(args, opts.Source)
	}
	if opts.ChannelID != "" {
		where += fmt.Sprintf(" AND channel_id = %s", r.Dialect.Placeholder(len(args)))
		args = append(args, opts.ChannelID)
	}
	if opts.UnreadOnly {
		where += " AND acknowledged = false"
	}

	var total int
	countArgs := make([]any, len(args))
	copy(countArgs, args)
	err := r.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM notifications "+where, countArgs...).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("count notifications: %w", err)
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	limitPlaceholder := r.Dialect.Placeholder(len(args))
	offsetPlaceholder := r.Dialect.Placeholder(len(args) + 1)
	query := fmt.Sprintf("SELECT id, type, severity, title, message, source, channel_id, scenario_id, metadata, acknowledged, created_at, acknowledged_at FROM notifications %s ORDER BY created_at DESC LIMIT %s OFFSET %s",
		where, limitPlaceholder, offsetPlaceholder)
	args = append(args, limit, offset)

	rows, err := r.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list notifications: %w", err)
	}
	defer rows.Close()

	var items []*model.Notification
	for rows.Next() {
		n := &model.Notification{}
		var metadataStr string
		var listnCa, listnAa interface{}
		if err := rows.Scan(&n.ID, &n.Type, &n.Severity, &n.Title, &n.Message, &n.Source,
			&n.ChannelID, &n.ScenarioID, &metadataStr, &n.Acknowledged, &listnCa, &listnAa); err != nil {
			return nil, 0, fmt.Errorf("scan notification: %w", err)
		}
		if metadataStr != "" {
			if err := MustUnmarshal(metadataStr, &n.Metadata); err != nil {
				return nil, 0, fmt.Errorf("unmarshal metadataStr: %w", err)
			}
		}
		n.CreatedAt = r.scanTime(listnCa)
		n.AcknowledgedAt = r.scanTimePtr(listnAa)
		items = append(items, n)
	}
	return items, total, rows.Err()
}
