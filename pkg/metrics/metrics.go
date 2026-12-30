package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/DavidSche/raven-go/pkg/tracker"
)

var (
	InferenceBatchSize = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_inference_batch_size",
		Help: "Current inference batch size per model",
	}, []string{"model_key"})

	InferenceLatencyMs = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "raven_inference_latency_ms",
		Help:    "Inference latency in milliseconds",
		Buckets: prometheus.DefBuckets,
	}, []string{"model_key"})

	InferenceTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_inference_total",
		Help: "Total number of inference requests",
	}, []string{"model_key", "status"})

	AnomalyTaskRejectedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_anomaly_task_rejected_total",
		Help: "Total anomaly tasks rejected before inference admission",
	}, []string{"reason"})

	FrameDropTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_frame_drop_total",
		Help: "Total number of dropped frames per channel",
	}, []string{"channel_id", "reason"})

	FrameProcessedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_frame_processed_total",
		Help: "Total number of processed frames per channel",
	}, []string{"channel_id"})

	GPUMemoryUsedBytes = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_gpu_memory_used_bytes",
		Help: "GPU memory used in bytes",
	}, []string{"device"})

	OverlayCacheHitRatio = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_overlay_cache_hit_ratio",
		Help: "Overlay cache hit ratio per channel",
	}, []string{"channel_id"})

	OverlayCacheOperations = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_overlay_cache_operations_total",
		Help: "Overlay cache operations total (hit/miss)",
	}, []string{"channel_id", "result"})

	WebRTCConnectionsActive = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "raven_webrtc_connections_active",
		Help: "Number of active WebRTC connections",
	})

	ChannelCount = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "raven_channel_count",
		Help: "Number of active channels",
	})

	VideoReaderReconnectTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_video_reader_reconnect_total",
		Help: "Total number of reconnection attempts per channel",
	}, []string{"channel_id", "result"})

	ErrorTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_error_total",
		Help: "Total number of errors by class and component",
	}, []string{"component", "error_class"})

	VideoFPS = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_video_fps",
		Help: "Video FPS per channel",
	}, []string{"channel_id"})

	InferenceFPS = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_inference_fps",
		Help: "Inference FPS per channel",
	}, []string{"channel_id"})

	// Tracker 指标
	TrackerActiveTracks = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_tracker_active_tracks",
		Help: "Number of active tracked objects per channel",
	}, []string{"channel_id"})

	TrackerLostTracks = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_tracker_lost_tracks",
		Help: "Number of lost tracks per channel",
	}, []string{"channel_id"})

	TrackerTrackCreatedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_track_created_total",
		Help: "Total number of tracks created per channel",
	}, []string{"channel_id"})

	TrackerTrackRemovedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_track_removed_total",
		Help: "Total number of tracks removed per channel",
	}, []string{"channel_id"})

	TrackerTrackReactivatedTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_track_reactivated_total",
		Help: "Total number of tracks reactivated per channel",
	}, []string{"channel_id"})

	TrackerIDSwitchesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_id_switches_total",
		Help: "Total number of ID switches per channel",
	}, []string{"channel_id"})

	TrackerMatchRate = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_tracker_match_rate",
		Help: "Current match rate (match / (match + miss)) per channel",
	}, []string{"channel_id"})

	TrackerKalmanFailuresTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_kalman_failures_total",
		Help: "Total number of Kalman filter failures per channel",
	}, []string{"channel_id"})

	TrackerAssociationRejectsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "raven_tracker_association_rejects_total",
		Help: "Total number of association rejects per channel",
	}, []string{"channel_id"})

	TrackerAvgTrackLife = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "raven_tracker_avg_track_life",
		Help: "Average track life in frames per channel",
	}, []string{"channel_id"})
)

func RecordInference(modelKey string, latencyMs float64, batchSize int, err error) {
	status := "success"
	if err != nil {
		status = "error"
	}

	InferenceTotal.WithLabelValues(modelKey, status).Inc()
	InferenceLatencyMs.WithLabelValues(modelKey).Observe(latencyMs)
	InferenceBatchSize.WithLabelValues(modelKey).Set(float64(batchSize))
}

func RecordFrameDrop(channelID, reason string) {
	FrameDropTotal.WithLabelValues(channelID, reason).Inc()
}

func RecordAnomalyTaskRejected(reason string) {
	AnomalyTaskRejectedTotal.WithLabelValues(reason).Inc()
}

func RecordFrameProcessed(channelID string) {
	FrameProcessedTotal.WithLabelValues(channelID).Inc()
}

func RecordOverlayCacheOp(channelID string, hit bool) {
	result := "miss"
	if hit {
		result = "hit"
	}
	OverlayCacheOperations.WithLabelValues(channelID, result).Inc()
}

func RecordError(component, errorClass string) {
	ErrorTotal.WithLabelValues(component, errorClass).Inc()
}

func RecordReconnect(channelID, result string) {
	VideoReaderReconnectTotal.WithLabelValues(channelID, result).Inc()
}

// RecordTrackerMetrics 将 TrackerMetrics 推送到 Prometheus
// 传入 channelID 和 delta 值（自上次调用以来的增量）
func RecordTrackerMetrics(channelID string, m tracker.TrackerMetricsDelta) {
	TrackerActiveTracks.WithLabelValues(channelID).Set(float64(m.ActiveTracks))
	TrackerLostTracks.WithLabelValues(channelID).Set(float64(m.LostTracks))
	TrackerMatchRate.WithLabelValues(channelID).Set(m.MatchRate)
	TrackerAvgTrackLife.WithLabelValues(channelID).Set(m.AvgTrackLife)

	if m.TrackCreated > 0 {
		TrackerTrackCreatedTotal.WithLabelValues(channelID).Add(float64(m.TrackCreated))
	}
	if m.TrackRemoved > 0 {
		TrackerTrackRemovedTotal.WithLabelValues(channelID).Add(float64(m.TrackRemoved))
	}
	if m.TrackReactivated > 0 {
		TrackerTrackReactivatedTotal.WithLabelValues(channelID).Add(float64(m.TrackReactivated))
	}
	if m.IDSwitches > 0 {
		TrackerIDSwitchesTotal.WithLabelValues(channelID).Add(float64(m.IDSwitches))
	}
	if m.KalmanFailures > 0 {
		TrackerKalmanFailuresTotal.WithLabelValues(channelID).Add(float64(m.KalmanFailures))
	}
	if m.AssociationRejects > 0 {
		TrackerAssociationRejectsTotal.WithLabelValues(channelID).Add(float64(m.AssociationRejects))
	}
}
