package common

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
//  Subscriber CRUD
// ============================================================

func (r *Repository) CreateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO subscriber_configs (id, name, type, enabled, config, event_types, channels, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8)),
		sc.ID, sc.Name, sc.Type, sc.Enabled, MustMarshal(sc.Config), MustMarshal(sc.EventTypes), MustMarshal(sc.Channels),
		sc.CreatedAt, sc.UpdatedAt)
	if err != nil {
		return fmt.Errorf("insert subscriber: %w", err)
	}
	return nil
}

func (r *Repository) GetSubscriber(ctx context.Context, id string) (*model.SubscriberConfig, error) {
	var sc model.SubscriberConfig
	var configJSON, eventTypesJSON, channelsJSON string
	var subCa, subUa interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, name, type, enabled, config, event_types, channels, created_at, updated_at
		FROM subscriber_configs WHERE id=`+r.Dialect.Placeholder(0), id,
	).Scan(&sc.ID, &sc.Name, &sc.Type, &sc.Enabled, &configJSON, &eventTypesJSON, &channelsJSON, &subCa, &subUa)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get subscriber: %w", err)
	}
	if err := MustUnmarshal(configJSON, &sc.Config); err != nil {
		return nil, fmt.Errorf("unmarshal configJSON: %w", err)
	}
	if err := MustUnmarshal(eventTypesJSON, &sc.EventTypes); err != nil {
		return nil, fmt.Errorf("unmarshal eventTypesJSON: %w", err)
	}
	if err := MustUnmarshal(channelsJSON, &sc.Channels); err != nil {
		return nil, fmt.Errorf("unmarshal channelsJSON: %w", err)
	}
	sc.CreatedAt = r.scanTime(subCa)
	sc.UpdatedAt = r.scanTime(subUa)
	return &sc, nil
}

func (r *Repository) ListSubscribers(ctx context.Context) ([]*model.SubscriberConfig, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, name, type, enabled, config, event_types, channels, created_at, updated_at
		FROM subscriber_configs ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("list subscribers: %w", err)
	}
	defer rows.Close()

	var result []*model.SubscriberConfig
	for rows.Next() {
		var sc model.SubscriberConfig
		var configJSON, eventTypesJSON, channelsJSON string
		var listSubCa, listSubUa interface{}
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Type, &sc.Enabled, &configJSON, &eventTypesJSON, &channelsJSON, &listSubCa, &listSubUa); err != nil {
			return nil, fmt.Errorf("scan subscriber: %w", err)
		}
		if err := MustUnmarshal(configJSON, &sc.Config); err != nil {
			return nil, fmt.Errorf("unmarshal configJSON: %w", err)
		}
		if err := MustUnmarshal(eventTypesJSON, &sc.EventTypes); err != nil {
			return nil, fmt.Errorf("unmarshal eventTypesJSON: %w", err)
		}
		if err := MustUnmarshal(channelsJSON, &sc.Channels); err != nil {
			return nil, fmt.Errorf("unmarshal channelsJSON: %w", err)
		}
		sc.CreatedAt = r.scanTime(listSubCa)
		sc.UpdatedAt = r.scanTime(listSubUa)
		result = append(result, &sc)
	}
	return result, nil
}

func (r *Repository) UpdateSubscriber(ctx context.Context, sc *model.SubscriberConfig) error {
	sc.UpdatedAt = time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE subscriber_configs SET name=%s, type=%s, enabled=%s, config=%s, event_types=%s, channels=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7)),
		sc.Name, sc.Type, sc.Enabled, MustMarshal(sc.Config), MustMarshal(sc.EventTypes), MustMarshal(sc.Channels), sc.UpdatedAt, sc.ID)
	if err != nil {
		return fmt.Errorf("update subscriber: %w", err)
	}
	return nil
}

func (r *Repository) DeleteSubscriber(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM subscriber_configs WHERE id=`+r.Dialect.Placeholder(0), id)
	return err
}
