package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"

	"github.com/DavidSche/raven-go/pkg/tracker"
)

func TestRecordTrackerMetrics(t *testing.T) {
	channelID := "ch-tracker-full"
	delta := tracker.TrackerMetricsDelta{
		ActiveTracks:       5,
		LostTracks:         2,
		TrackCreated:       3,
		TrackRemoved:       1,
		TrackReactivated:   2,
		IDSwitches:         4,
		MatchRate:          0.85,
		KalmanFailures:     1,
		AssociationRejects: 6,
		AvgTrackLife:       120.5,
	}

	// 记录计数器前值
	createdBefore := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	)
	removedBefore := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	)
	reactivatedBefore := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	)
	idSwBefore := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	)
	kalmanBefore := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	)
	assocBefore := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	)

	RecordTrackerMetrics(channelID, delta)

	// 验证 Gauge 被正确设置
	if v := testutil.ToFloat64(
		TrackerActiveTracks.WithLabelValues(channelID),
	); !floatEquals(v, 5) {
		t.Errorf("TrackerActiveTracks = %v, 期望 5", v)
	}
	if v := testutil.ToFloat64(
		TrackerLostTracks.WithLabelValues(channelID),
	); !floatEquals(v, 2) {
		t.Errorf("TrackerLostTracks = %v, 期望 2", v)
	}
	if v := testutil.ToFloat64(
		TrackerMatchRate.WithLabelValues(channelID),
	); !floatEquals(v, 0.85) {
		t.Errorf("TrackerMatchRate = %v, 期望 0.85", v)
	}
	if v := testutil.ToFloat64(
		TrackerAvgTrackLife.WithLabelValues(channelID),
	); !floatEquals(v, 120.5) {
		t.Errorf("TrackerAvgTrackLife = %v, 期望 120.5", v)
	}

	// 验证 Counter 正确递增
	if v := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	) - createdBefore; !floatEquals(v, 3) {
		t.Errorf("TrackerTrackCreatedTotal 增量 = %v, 期望 3", v)
	}
	if v := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	) - removedBefore; !floatEquals(v, 1) {
		t.Errorf("TrackerTrackRemovedTotal 增量 = %v, 期望 1", v)
	}
	if v := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	) - reactivatedBefore; !floatEquals(v, 2) {
		t.Errorf("TrackerTrackReactivatedTotal 增量 = %v, 期望 2", v)
	}
	if v := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	) - idSwBefore; !floatEquals(v, 4) {
		t.Errorf("TrackerIDSwitchesTotal 增量 = %v, 期望 4", v)
	}
	if v := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	) - kalmanBefore; !floatEquals(v, 1) {
		t.Errorf("TrackerKalmanFailuresTotal 增量 = %v, 期望 1", v)
	}
	if v := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	) - assocBefore; !floatEquals(v, 6) {
		t.Errorf("TrackerAssociationRejectsTotal 增量 = %v, 期望 6", v)
	}
}

// TestRecordTrackerMetrics_ZeroDelta 验证全零 Delta 不会递增任何计数器，
// 但会设置 Gauge 为 0（Set 行为不受 > 0 守卫保护）。
func TestRecordTrackerMetrics_ZeroDelta(t *testing.T) {
	channelID := "ch-tracker-zero"
	delta := tracker.TrackerMetricsDelta{} // 全部为零

	createdBefore := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	)
	removedBefore := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	)
	reactivatedBefore := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	)
	idSwBefore := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	)
	kalmanBefore := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	)
	assocBefore := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	)

	RecordTrackerMetrics(channelID, delta)

	// 全零 Delta 不应递增任何计数器（守卫条件 > 0）
	if v := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	) - createdBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerTrackCreatedTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	) - removedBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerTrackRemovedTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	) - reactivatedBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerTrackReactivatedTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	) - idSwBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerIDSwitchesTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	) - kalmanBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerKalmanFailuresTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	) - assocBefore; v != 0 {
		t.Errorf("零 Delta 时 TrackerAssociationRejectsTotal 不应变化, 增量 = %v", v)
	}

	// Gauge 会被 Set 为 0（Set 不受 > 0 守卫保护）
	if v := testutil.ToFloat64(
		TrackerActiveTracks.WithLabelValues(channelID),
	); v != 0 {
		t.Errorf("零 Delta 时 TrackerActiveTracks 应为 0, 实际 %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerLostTracks.WithLabelValues(channelID),
	); v != 0 {
		t.Errorf("零 Delta 时 TrackerLostTracks 应为 0, 实际 %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerMatchRate.WithLabelValues(channelID),
	); v != 0 {
		t.Errorf("零 Delta 时 TrackerMatchRate 应为 0, 实际 %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerAvgTrackLife.WithLabelValues(channelID),
	); v != 0 {
		t.Errorf("零 Delta 时 TrackerAvgTrackLife 应为 0, 实际 %v", v)
	}
}

// TestRecordTrackerMetrics_PartialDelta 验证部分字段为零时只有非零字段递增计数器。
func TestRecordTrackerMetrics_PartialDelta(t *testing.T) {
	channelID := "ch-tracker-partial"
	delta := tracker.TrackerMetricsDelta{
		ActiveTracks:       3,
		LostTracks:         1,
		TrackCreated:       2,
		TrackRemoved:       0, // 为零，不应递增
		TrackReactivated:   0, // 为零，不应递增
		IDSwitches:         5,
		MatchRate:          0.5,
		KalmanFailures:     0, // 为零，不应递增
		AssociationRejects: 3,
		AvgTrackLife:       60.0,
	}

	createdBefore := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	)
	removedBefore := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	)
	reactivatedBefore := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	)
	idSwBefore := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	)
	kalmanBefore := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	)
	assocBefore := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	)

	RecordTrackerMetrics(channelID, delta)

	// 非零字段应递增
	if v := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	) - createdBefore; !floatEquals(v, 2) {
		t.Errorf("TrackerTrackCreatedTotal 增量 = %v, 期望 2", v)
	}
	if v := testutil.ToFloat64(
		TrackerIDSwitchesTotal.WithLabelValues(channelID),
	) - idSwBefore; !floatEquals(v, 5) {
		t.Errorf("TrackerIDSwitchesTotal 增量 = %v, 期望 5", v)
	}
	if v := testutil.ToFloat64(
		TrackerAssociationRejectsTotal.WithLabelValues(channelID),
	) - assocBefore; !floatEquals(v, 3) {
		t.Errorf("TrackerAssociationRejectsTotal 增量 = %v, 期望 3", v)
	}

	// 零字段不应递增
	if v := testutil.ToFloat64(
		TrackerTrackRemovedTotal.WithLabelValues(channelID),
	) - removedBefore; v != 0 {
		t.Errorf("TrackerTrackRemovedTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerTrackReactivatedTotal.WithLabelValues(channelID),
	) - reactivatedBefore; v != 0 {
		t.Errorf("TrackerTrackReactivatedTotal 不应变化, 增量 = %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerKalmanFailuresTotal.WithLabelValues(channelID),
	) - kalmanBefore; v != 0 {
		t.Errorf("TrackerKalmanFailuresTotal 不应变化, 增量 = %v", v)
	}

	// Gauge 验证
	if v := testutil.ToFloat64(
		TrackerActiveTracks.WithLabelValues(channelID),
	); !floatEquals(v, 3) {
		t.Errorf("TrackerActiveTracks = %v, 期望 3", v)
	}
	if v := testutil.ToFloat64(
		TrackerMatchRate.WithLabelValues(channelID),
	); !floatEquals(v, 0.5) {
		t.Errorf("TrackerMatchRate = %v, 期望 0.5", v)
	}
}

// TestRecordTrackerMetrics_RepeatedCalls 验证重复调用时计数器正确累积，
// 且 Gauge 始终保存最新值。
func TestRecordTrackerMetrics_RepeatedCalls(t *testing.T) {
	channelID := "ch-tracker-repeated"

	createdBefore := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	)

	// 第一次调用
	RecordTrackerMetrics(channelID, tracker.TrackerMetricsDelta{
		ActiveTracks: 3,
		TrackCreated: 2,
		MatchRate:    0.5,
		AvgTrackLife: 10.0,
	})
	// 第二次调用
	RecordTrackerMetrics(channelID, tracker.TrackerMetricsDelta{
		ActiveTracks: 7,
		TrackCreated: 4,
		MatchRate:    0.9,
		AvgTrackLife: 50.0,
	})

	// 计数器应累积：2 + 4 = 6
	createdAfter := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(channelID),
	)
	if got := createdAfter - createdBefore; !floatEquals(got, 6) {
		t.Errorf("TrackerTrackCreatedTotal 累积增量 = %v, 期望 6", got)
	}

	// Gauge 应为最新值
	if v := testutil.ToFloat64(
		TrackerActiveTracks.WithLabelValues(channelID),
	); !floatEquals(v, 7) {
		t.Errorf("TrackerActiveTracks 应为最后一次设置的值 7, 实际 %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerMatchRate.WithLabelValues(channelID),
	); !floatEquals(v, 0.9) {
		t.Errorf("TrackerMatchRate 应为最后一次设置的值 0.9, 实际 %v", v)
	}
	if v := testutil.ToFloat64(
		TrackerAvgTrackLife.WithLabelValues(channelID),
	); !floatEquals(v, 50.0) {
		t.Errorf("TrackerAvgTrackLife 应为最后一次设置的值 50.0, 实际 %v", v)
	}
}

// TestRecordTrackerMetrics_EmptyChannelID 验证空 channel_id 标签的边界情况。
func TestRecordTrackerMetrics_EmptyChannelID(t *testing.T) {
	delta := tracker.TrackerMetricsDelta{
		ActiveTracks: 1,
		TrackCreated: 1,
		MatchRate:    1.0,
	}

	createdBefore := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(""),
	)

	RecordTrackerMetrics("", delta)

	createdAfter := testutil.ToFloat64(
		TrackerTrackCreatedTotal.WithLabelValues(""),
	)
	if got := createdAfter - createdBefore; !floatEquals(got, 1) {
		t.Errorf("空 channel_id 时 TrackerTrackCreatedTotal 增量 = %v, 期望 1", got)
	}
	if v := testutil.ToFloat64(
		TrackerActiveTracks.WithLabelValues(""),
	); !floatEquals(v, 1) {
		t.Errorf("空 channel_id 时 TrackerActiveTracks = %v, 期望 1", v)
	}
}

// ---------------------------------------------------------------------------
// TestMetricsRegistered 验证所有关键指标已注册到 Prometheus 默认注册器，
// 且指标名称符合预期。防止意外重命名导致下游监控面板失效。
// ---------------------------------------------------------------------------

func TestMetricsRegistered(t *testing.T) {
	// 对尚未在任何测试中使用的指标触发一次写入，
	// 确保它们在 Gather() 时有样本输出（Prometheus 仅收集已创建的 label 组合）。
	// 注意：必须覆盖**全部**带 label 的指标——本测试不能依赖其他测试先运行产生样本
	//（测试隔离规范：不假设执行顺序，-shuffle=on 下其他测试未必先执行）。
	GPUMemoryUsedBytes.WithLabelValues("reg-test-gpu").Set(0)
	OverlayCacheHitRatio.WithLabelValues("reg-test-ocr").Set(0)
	VideoFPS.WithLabelValues("reg-test-vfps").Set(0)
	InferenceFPS.WithLabelValues("reg-test-ifps").Set(0)
	InferenceBatchSize.WithLabelValues("reg-test-inf").Set(0)
	InferenceLatencyMs.WithLabelValues("reg-test-inf").Observe(0)
	InferenceTotal.WithLabelValues("reg-test-inf", "success").Inc()
	FrameDropTotal.WithLabelValues("reg-test-drop", "timeout").Inc()
	FrameProcessedTotal.WithLabelValues("reg-test-fp").Inc()
	OverlayCacheOperations.WithLabelValues("reg-test-ov", "hit").Inc()
	ErrorTotal.WithLabelValues("reg-test-err", "test").Inc()
	VideoReaderReconnectTotal.WithLabelValues("reg-test-rc", "success").Inc()
	WebRTCConnectionsActive.Set(0)
	ChannelCount.Set(0)
	TrackerActiveTracks.WithLabelValues("reg-test-trk").Set(0)
	TrackerLostTracks.WithLabelValues("reg-test-trk").Set(0)
	TrackerTrackCreatedTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerTrackRemovedTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerTrackReactivatedTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerIDSwitchesTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerMatchRate.WithLabelValues("reg-test-trk").Set(0)
	TrackerKalmanFailuresTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerAssociationRejectsTotal.WithLabelValues("reg-test-trk").Inc()
	TrackerAvgTrackLife.WithLabelValues("reg-test-trk").Set(0)

	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather 默认注册器失败: %v", err)
	}

	registered := make(map[string]*dto.MetricFamily, len(mfs))
	for _, mf := range mfs {
		registered[mf.GetName()] = mf
	}

	tests := []struct {
		name     string
		wantName string
		wantType dto.MetricType
	}{
		// Counter 指标
		{"InferenceTotal", "raven_inference_total", dto.MetricType_COUNTER},
		{"FrameDropTotal", "raven_frame_drop_total", dto.MetricType_COUNTER},
		{"FrameProcessedTotal", "raven_frame_processed_total", dto.MetricType_COUNTER},
		{"OverlayCacheOperations", "raven_overlay_cache_operations_total", dto.MetricType_COUNTER},
		{"ErrorTotal", "raven_error_total", dto.MetricType_COUNTER},
		{"VideoReaderReconnectTotal", "raven_video_reader_reconnect_total", dto.MetricType_COUNTER},
		{"TrackerTrackCreatedTotal", "raven_tracker_track_created_total", dto.MetricType_COUNTER},
		{"TrackerTrackRemovedTotal", "raven_tracker_track_removed_total", dto.MetricType_COUNTER},
		{"TrackerTrackReactivatedTotal", "raven_tracker_track_reactivated_total", dto.MetricType_COUNTER},
		{"TrackerIDSwitchesTotal", "raven_tracker_id_switches_total", dto.MetricType_COUNTER},
		{"TrackerKalmanFailuresTotal", "raven_tracker_kalman_failures_total", dto.MetricType_COUNTER},
		{"TrackerAssociationRejectsTotal", "raven_tracker_association_rejects_total", dto.MetricType_COUNTER},
		// Gauge 指标
		{"InferenceBatchSize", "raven_inference_batch_size", dto.MetricType_GAUGE},
		{"GPUMemoryUsedBytes", "raven_gpu_memory_used_bytes", dto.MetricType_GAUGE},
		{"OverlayCacheHitRatio", "raven_overlay_cache_hit_ratio", dto.MetricType_GAUGE},
		{"WebRTCConnectionsActive", "raven_webrtc_connections_active", dto.MetricType_GAUGE},
		{"ChannelCount", "raven_channel_count", dto.MetricType_GAUGE},
		{"VideoFPS", "raven_video_fps", dto.MetricType_GAUGE},
		{"InferenceFPS", "raven_inference_fps", dto.MetricType_GAUGE},
		{"TrackerActiveTracks", "raven_tracker_active_tracks", dto.MetricType_GAUGE},
		{"TrackerLostTracks", "raven_tracker_lost_tracks", dto.MetricType_GAUGE},
		{"TrackerMatchRate", "raven_tracker_match_rate", dto.MetricType_GAUGE},
		{"TrackerAvgTrackLife", "raven_tracker_avg_track_life", dto.MetricType_GAUGE},
		// Histogram 指标
		{"InferenceLatencyMs", "raven_inference_latency_ms", dto.MetricType_HISTOGRAM},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			mf, ok := registered[tc.wantName]
			if !ok {
				t.Errorf("指标 %q 未注册到默认注册器", tc.wantName)
				return
			}
			if mf.GetType() != tc.wantType {
				t.Errorf("指标 %q 类型 = %v, 期望 %v",
					tc.wantName, mf.GetType(), tc.wantType)
			}
		})
	}
}

// TestMetricsLabelDimensions 验证带标签指标的标签维度。
// 通过触发一次 WithLabelValues 调用后 Gather 检查标签名称。
func TestMetricsLabelDimensions(t *testing.T) {
	// 使用独立注册器收集单个 Collector，避免默认注册器中其他指标的干扰
	tests := []struct {
		name       string
		metric     prometheus.Collector
		wantLabels []string
		// trigger 调用一次以产生一个 metric 样本，使其标签维度可被 Gather 检查
		trigger func()
	}{
		{
			name:       "InferenceTotal",
			metric:     InferenceTotal,
			wantLabels: []string{"model_key", "status"},
			trigger:    func() { InferenceTotal.WithLabelValues("dim-test-inf", "success").Inc() },
		},
		{
			name:       "FrameDropTotal",
			metric:     FrameDropTotal,
			wantLabels: []string{"channel_id", "reason"},
			trigger:    func() { FrameDropTotal.WithLabelValues("dim-test-drop", "timeout").Inc() },
		},
		{
			name:       "FrameProcessedTotal",
			metric:     FrameProcessedTotal,
			wantLabels: []string{"channel_id"},
			trigger:    func() { FrameProcessedTotal.WithLabelValues("dim-test-proc").Inc() },
		},
		{
			name:       "OverlayCacheOperations",
			metric:     OverlayCacheOperations,
			wantLabels: []string{"channel_id", "result"},
			trigger:    func() { OverlayCacheOperations.WithLabelValues("dim-test-oc", "hit").Inc() },
		},
		{
			name:       "ErrorTotal",
			metric:     ErrorTotal,
			wantLabels: []string{"component", "error_class"},
			trigger:    func() { ErrorTotal.WithLabelValues("dim-test-comp", "dim-test-class").Inc() },
		},
		{
			name:       "VideoReaderReconnectTotal",
			metric:     VideoReaderReconnectTotal,
			wantLabels: []string{"channel_id", "result"},
			trigger:    func() { VideoReaderReconnectTotal.WithLabelValues("dim-test-rc", "success").Inc() },
		},
		{
			name:       "InferenceBatchSize",
			metric:     InferenceBatchSize,
			wantLabels: []string{"model_key"},
			trigger:    func() { InferenceBatchSize.WithLabelValues("dim-test-bs").Set(1) },
		},
		{
			name:       "TrackerActiveTracks",
			metric:     TrackerActiveTracks,
			wantLabels: []string{"channel_id"},
			trigger:    func() { TrackerActiveTracks.WithLabelValues("dim-test-tat").Set(1) },
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// 触发一次写入以产生带标签的样本
			tc.trigger()

			// 从默认注册器 Gather 并查找对应的 MetricFamily
			mfs, err := prometheus.DefaultGatherer.Gather()
			if err != nil {
				t.Fatalf("Gather 失败: %v", err)
			}

			// 通过收集到临时注册器来隔离检查
			reg := prometheus.NewRegistry()
			if err := reg.Register(tc.metric); err != nil {
				t.Fatalf("注册到临时 registry 失败: %v", err)
			}
			isolated, err := reg.Gather()
			if err != nil {
				t.Fatalf("临时 registry Gather 失败: %v", err)
			}
			if len(isolated) == 0 {
				t.Fatalf("临时 registry 未收集到任何 MetricFamily")
			}
			mf := isolated[0]
			if len(mf.Metric) == 0 {
				t.Fatalf("MetricFamily %q 无样本", mf.GetName())
			}

			// 提取标签名
			gotLabels := make([]string, 0, len(mf.Metric[0].Label))
			for _, lp := range mf.Metric[0].Label {
				gotLabels = append(gotLabels, lp.GetName())
			}

			if len(gotLabels) != len(tc.wantLabels) {
				t.Errorf("%s 标签维度数量 = %d, 期望 %d (got=%v, want=%v)",
					tc.name, len(gotLabels), len(tc.wantLabels), gotLabels, tc.wantLabels)
				return
			}
			for i, want := range tc.wantLabels {
				if gotLabels[i] != want {
					t.Errorf("%s 标签[%d] = %q, 期望 %q",
						tc.name, i, gotLabels[i], want)
				}
			}

			_ = mfs // 抑制 unused 警告
		})
	}
}
