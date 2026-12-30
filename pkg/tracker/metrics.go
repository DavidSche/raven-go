package tracker

import "time"

// TrackerMetrics 跟踪器运行时指标
type TrackerMetrics struct {
	// 轨迹统计
	ActiveTracks  int // 当前活跃轨迹数
	LostTracks    int // 丢失轨迹数
	RemovedTracks int // 已移除轨迹数

	// 生命周期累计
	TrackCreated     int64 // 累计创建轨迹数
	TrackRemoved     int64 // 累计移除轨迹数
	TrackReactivated int64 // 累计重激活轨迹数

	// 匹配质量
	IDSwitches         int     // ID 切换次数
	MatchCount         int     // 累计匹配次数
	MissCount          int     // 累计未匹配次数
	MatchRate          float64 // 匹配率 = match / (match + miss)
	AssociationRejects int64   // 关联拒绝次数（IoU不足/方向不一致/ReID不足）

	// Kalman 健康
	KalmanFailures int64 // Cholesky 分解失败次数

	// 轨迹寿命
	AvgTrackLife float64 // 平均轨迹寿命（帧数）

	// 性能
	AvgAssociationLatency time.Duration // 平均关联耗时
	LastUpdateTime        time.Time     // 最后更新时间
}

// Delta 计算与上次指标的差值，用于 Prometheus 增量上报
func (m TrackerMetrics) Delta(prev TrackerMetrics) TrackerMetricsDelta {
	return TrackerMetricsDelta{
		ActiveTracks:       m.ActiveTracks,
		LostTracks:         m.LostTracks,
		TrackCreated:       m.TrackCreated - prev.TrackCreated,
		TrackRemoved:       m.TrackRemoved - prev.TrackRemoved,
		TrackReactivated:   m.TrackReactivated - prev.TrackReactivated,
		IDSwitches:         m.IDSwitches - prev.IDSwitches,
		MatchRate:          m.MatchRate,
		KalmanFailures:     m.KalmanFailures - prev.KalmanFailures,
		AssociationRejects: m.AssociationRejects - prev.AssociationRejects,
		AvgTrackLife:       m.AvgTrackLife,
	}
}

// TrackerMetricsDelta 增量指标
type TrackerMetricsDelta struct {
	ActiveTracks       int
	LostTracks         int
	TrackCreated       int64
	TrackRemoved       int64
	TrackReactivated   int64
	IDSwitches         int
	MatchRate          float64
	KalmanFailures     int64
	AssociationRejects int64
	AvgTrackLife       float64
}

// DebuggableTracker 调试接口 — 仅用于 Debug/API/测试
// 不属于 Tracker 主接口，避免生产代码依赖
type DebuggableTracker interface {
	Snapshot() TrackerSnapshot
}

// TrackerSnapshot 跟踪器状态快照
type TrackerSnapshot struct {
	Active []TrackInfo
	Lost   []TrackInfo
}

// MetricsAccumulator 指标累加器 — 跟踪器内部使用
type MetricsAccumulator struct {
	trackCreated     int64
	trackRemoved     int64
	trackReactivated int64
	matchCount       int
	missCount        int
	kalmanFailures   int64
	assocRejects     int64
	idSwitches       int
	totalTrackLife   int64
	trackLifeCount   int64
}

// IncTrackCreated 递增轨迹创建计数
func (m *MetricsAccumulator) IncTrackCreated() { m.trackCreated++ }

// IncTrackRemoved 递增轨迹移除计数
func (m *MetricsAccumulator) IncTrackRemoved() { m.trackRemoved++ }

// IncTrackReactivated 递增轨迹重激活计数
func (m *MetricsAccumulator) IncTrackReactivated() { m.trackReactivated++ }

// IncMatch 递增匹配计数
func (m *MetricsAccumulator) IncMatch() { m.matchCount++ }

// IncMiss 递增未匹配计数
func (m *MetricsAccumulator) IncMiss() { m.missCount++ }

// IncKalmanFailure 递增 Kalman 失败计数
func (m *MetricsAccumulator) IncKalmanFailure() { m.kalmanFailures++ }

// IncAssociationReject 递增关联拒绝计数
func (m *MetricsAccumulator) IncAssociationReject() { m.assocRejects++ }

// IncIDSwitch 递增 ID 切换计数
func (m *MetricsAccumulator) IncIDSwitch() { m.idSwitches++ }

// AddTrackLife 记录轨迹寿命
func (m *MetricsAccumulator) AddTrackLife(frames int) {
	m.totalTrackLife += int64(frames)
	m.trackLifeCount++
}

// Snapshot 生成当前指标快照
func (m *MetricsAccumulator) Snapshot(activeTracks, lostTracks, removedTracks int) TrackerMetrics {
	metrics := TrackerMetrics{
		ActiveTracks:       activeTracks,
		LostTracks:         lostTracks,
		RemovedTracks:      removedTracks,
		TrackCreated:       m.trackCreated,
		TrackRemoved:       m.trackRemoved,
		TrackReactivated:   m.trackReactivated,
		MatchCount:         m.matchCount,
		MissCount:          m.missCount,
		KalmanFailures:     m.kalmanFailures,
		AssociationRejects: m.assocRejects,
		IDSwitches:         m.idSwitches,
		LastUpdateTime:     time.Now(),
	}

	total := m.matchCount + m.missCount
	if total > 0 {
		metrics.MatchRate = float64(m.matchCount) / float64(total)
	}

	if m.trackLifeCount > 0 {
		metrics.AvgTrackLife = float64(m.totalTrackLife) / float64(m.trackLifeCount)
	}

	return metrics
}
