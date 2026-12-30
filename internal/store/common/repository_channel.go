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
//  Channel CRUD
// ============================================================

func (r *Repository) SaveChannel(ctx context.Context, ch *model.ChannelRecord) error {
	configStr := MustMarshal(ch.Config)
	roiData := string(ch.ROI)
	if roiData == "" {
		roiData = "[]"
	}
	desired := ch.DesiredStatus
	if desired == "" {
		desired = "running"
	}
	now := time.Now()

	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO channels (id, source, profile, status, desired_status, width, height, config, roi, snapshot_at, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
		ON CONFLICT(id) DO UPDATE SET
			source=EXCLUDED.source, profile=EXCLUDED.profile, status=EXCLUDED.status, desired_status=EXCLUDED.desired_status,
			width=EXCLUDED.width, height=EXCLUDED.height, config=EXCLUDED.config,
			roi=EXCLUDED.roi, snapshot_at=EXCLUDED.snapshot_at, updated_at=EXCLUDED.updated_at`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11)),
		ch.ID, ch.Source, ch.Profile, ch.Status, desired, ch.Width, ch.Height,
		configStr, roiData, r.formatTimeOrNil(ch.SnapshotAt), now, now,
	)
	if err != nil {
		return fmt.Errorf("save channel: %w", err)
	}
	return nil
}

func (r *Repository) GetChannel(ctx context.Context, id string) (*model.ChannelRecord, error) {
	var ch model.ChannelRecord
	var config, roi string
	var createdAt, updatedAt, snapshotAt interface{}
	err := r.DB.QueryRowContext(ctx,
		`SELECT id, source, profile, status, desired_status, width, height, config, roi, snapshot_at, created_at, updated_at FROM channels WHERE id=`+r.Dialect.Placeholder(0), id,
	).Scan(&ch.ID, &ch.Source, &ch.Profile, &ch.Status, &ch.DesiredStatus, &ch.Width, &ch.Height, &config, &roi, &snapshotAt, &createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("channel %s not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("query channel: %w", err)
	}
	if err := MustUnmarshal(config, &ch.Config); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	if roi != "" && roi != "[]" {
		ch.ROI = json.RawMessage(roi)
	}
	if ptr := r.scanTimePtr(snapshotAt); ptr != nil {
		ch.SnapshotAt = *ptr
	}
	ch.CreatedAt = r.scanTime(createdAt)
	ch.UpdatedAt = r.scanTime(updatedAt)
	return &ch, nil
}

func (r *Repository) ListChannels(ctx context.Context) ([]*model.ChannelRecord, error) {
	rows, err := r.DB.QueryContext(ctx,
		`SELECT id, source, profile, status, desired_status, width, height, config, roi, snapshot_at, created_at, updated_at FROM channels ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("query channels: %w", err)
	}
	defer rows.Close()

	var result []*model.ChannelRecord
	for rows.Next() {
		var ch model.ChannelRecord
		var config, roi string
		var createdAt, updatedAt, snapshotAt interface{}
		if err := rows.Scan(&ch.ID, &ch.Source, &ch.Profile, &ch.Status, &ch.DesiredStatus, &ch.Width, &ch.Height,
			&config, &roi, &snapshotAt, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan channel: %w", err)
		}
		if err := MustUnmarshal(config, &ch.Config); err != nil {
			return nil, fmt.Errorf("unmarshal config: %w", err)
		}
		if roi != "" && roi != "[]" {
			ch.ROI = json.RawMessage(roi)
		}
		if s := r.scanTimePtr(snapshotAt); s != nil && !s.IsZero() {
			ch.SnapshotAt = *s
		}
		ch.CreatedAt = r.scanTime(createdAt)
		ch.UpdatedAt = r.scanTime(updatedAt)
		result = append(result, &ch)
	}
	return result, nil
}

func (r *Repository) DeleteChannel(ctx context.Context, id string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM channels WHERE id=`+r.Dialect.Placeholder(0), id)
	if err != nil {
		return fmt.Errorf("delete channel: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("channel %s not found", id)
	}
	return nil
}

// InsertChannel 全量插入，冲突返回 error
func (r *Repository) InsertChannel(ctx context.Context, ch *model.ChannelRecord) error {
	configStr := MustMarshal(ch.Config)
	roiData := string(ch.ROI)
	if roiData == "" {
		roiData = "[]"
	}
	desired := ch.DesiredStatus
	if desired == "" {
		desired = "running"
	}
	now := time.Now()
	_, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO channels (id, source, profile, status, desired_status, width, height, config, roi, snapshot_at, created_at, updated_at)
		VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8),
			r.Dialect.Placeholder(9), r.Dialect.Placeholder(10), r.Dialect.Placeholder(11)),
		ch.ID, ch.Source, ch.Profile, ch.Status, desired, ch.Width, ch.Height,
		configStr, roiData, r.formatTimeOrNil(ch.SnapshotAt), now, now,
	)
	if err != nil {
		return fmt.Errorf("insert channel: %w", err)
	}
	return nil
}

// UpdateChannel 全量更新，调用方须保证字段完整
func (r *Repository) UpdateChannel(ctx context.Context, ch *model.ChannelRecord) error {
	configStr := MustMarshal(ch.Config)
	roiData := string(ch.ROI)
	if roiData == "" {
		roiData = "[]"
	}
	desired := ch.DesiredStatus
	if desired == "" {
		desired = "running"
	}
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE channels SET source=%s, profile=%s, status=%s, desired_status=%s,
			width=%s, height=%s, config=%s, roi=%s, snapshot_at=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4), r.Dialect.Placeholder(5),
			r.Dialect.Placeholder(6), r.Dialect.Placeholder(7), r.Dialect.Placeholder(8), r.Dialect.Placeholder(9), r.Dialect.Placeholder(10)),
		ch.Source, ch.Profile, ch.Status, desired, ch.Width, ch.Height,
		configStr, roiData, r.formatTimeOrNil(ch.SnapshotAt), now, ch.ID,
	)
	if err != nil {
		return fmt.Errorf("update channel: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("channel %s not found", ch.ID)
	}
	return nil
}

// PatchChannelStatus 仅更新 status + updated_at，零字段覆盖风险
func (r *Repository) PatchChannelStatus(ctx context.Context, id, status string) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE channels SET status=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		status, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch channel status: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("channel %s not found", id)
	}
	return nil
}

// PatchChannelDesiredStatus 仅更新 desired_status + updated_at
func (r *Repository) PatchChannelDesiredStatus(ctx context.Context, id, desired string) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE channels SET desired_status=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
		desired, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch channel desired status: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("channel %s not found", id)
	}
	return nil
}

// PatchChannelResolution 仅更新 width/height/snapshot_at
func (r *Repository) PatchChannelResolution(ctx context.Context, id string, width, height int) error {
	now := time.Now()
	res, err := r.DB.ExecContext(ctx,
		fmt.Sprintf(`UPDATE channels SET width=%s, height=%s, snapshot_at=%s, updated_at=%s WHERE id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2),
			r.Dialect.Placeholder(3), r.Dialect.Placeholder(4)),
		width, height, now, now, id,
	)
	if err != nil {
		return fmt.Errorf("patch channel resolution: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("channel %s not found", id)
	}
	return nil
}

// DeleteChannelCascade 事务化级联删除通道及其关联引用：
// 1. 从所有 Scenario.ChannelBindings 中移除该 channel
// 2. 置空 SpatialAsset.channel_id 引用（保留资产本身）
// 3. 置空 Notification.channel_id（保留历史通知）
// 4. 删除 channel 记录
func (r *Repository) DeleteChannelCascade(ctx context.Context, id string) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 1. 从所有 Scenario.ChannelBindings 中移除该 channel（JSON 数组读改写）
	// 注意：不用 LIKE '%"id"%' 模糊匹配（特殊字符 ID 会误匹配/注入），改为全量读取后在 Go 中精确匹配
	rows, err := tx.QueryContext(ctx,
		`SELECT id, channel_bindings FROM scenarios WHERE channel_bindings != '' AND channel_bindings IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("query scenarios for cascade: %w", err)
	}
	type scBind struct {
		ID       string
		Bindings []model.ChannelBinding
	}
	var toUpdate []scBind
	for rows.Next() {
		var sid, bindJSON string
		if err := rows.Scan(&sid, &bindJSON); err != nil {
			rows.Close()
			return fmt.Errorf("scan scenario bindings: %w", err)
		}
		var bindings []model.ChannelBinding
		if json.Unmarshal([]byte(bindJSON), &bindings) == nil {
			filtered := bindings[:0]
			changed := false
			for _, b := range bindings {
				if b.ChannelID == id {
					changed = true
					continue
				}
				filtered = append(filtered, b)
			}
			if changed {
				toUpdate = append(toUpdate, scBind{ID: sid, Bindings: filtered})
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate scenarios for cascade: %w", err)
	}
	now := time.Now()
	for _, s := range toUpdate {
		bindJSON, _ := json.Marshal(s.Bindings)
		if _, err := tx.ExecContext(ctx,
			fmt.Sprintf(`UPDATE scenarios SET channel_bindings=%s, updated_at=%s WHERE id=%s`,
				r.Dialect.Placeholder(0), r.Dialect.Placeholder(1), r.Dialect.Placeholder(2)),
			string(bindJSON), now, s.ID); err != nil {
			return fmt.Errorf("update scenario bindings on cascade: %w", err)
		}
	}

	// 2. 置空 SpatialAsset.channel_id 引用（保留资产本身，仅解绑）
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`UPDATE spatial_assets SET channel_id='', updated_at=%s WHERE channel_id=%s`,
			r.Dialect.Placeholder(0), r.Dialect.Placeholder(1)),
		now, id); err != nil {
		return fmt.Errorf("clear spatial asset channel_id on cascade: %w", err)
	}

	// 3. 通知 channel_id 置空（保留历史通知）
	if _, err := tx.ExecContext(ctx,
		`UPDATE notifications SET channel_id='' WHERE channel_id=`+r.Dialect.Placeholder(0),
		id); err != nil {
		return fmt.Errorf("clear notification channel_id on cascade: %w", err)
	}

	// 4. 删除 channel 记录
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM channels WHERE id=`+r.Dialect.Placeholder(0), id); err != nil {
		return fmt.Errorf("delete channel on cascade: %w", err)
	}

	return tx.Commit()
}
