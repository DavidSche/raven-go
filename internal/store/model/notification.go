package model

import "time"

// Notification 通知记录
type Notification struct {
	ID             string         `json:"id"`
	Type           string         `json:"type"`
	Severity       string         `json:"severity"` // info / warning / error / critical
	Title          string         `json:"title"`
	Message        string         `json:"message"`
	Source         string         `json:"source"` // channel / inference / webrtc / store / scenario / system
	ChannelID      string         `json:"channel_id,omitempty"`
	ScenarioID     string         `json:"scenario_id,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"` // 结构化元数据
	Acknowledged   bool           `json:"acknowledged"`
	CreatedAt      time.Time      `json:"created_at"`
	AcknowledgedAt *time.Time     `json:"acknowledged_at,omitempty"`
}

// NotificationSeverity 严重度常量
const (
	NotificationSeverityInfo     = "info"
	NotificationSeverityWarning  = "warning"
	NotificationSeverityError    = "error"
	NotificationSeverityCritical = "critical"
)

// NotificationType 通知类型常量
const (
	NotifTypeChannelDisconnected  = "channel_disconnected"
	NotifTypeChannelReconnecting  = "channel_reconnecting"
	NotifTypeChannelRecovered     = "channel_recovered"
	NotifTypeChannelDegraded      = "channel_degraded"
	NotifTypeChannelPermanentErr  = "channel_permanent_error"
	NotifTypeInferenceTimeout     = "inference_timeout"
	NotifTypeInferenceWorkerPanic = "inference_worker_panic"
	NotifTypeInferenceEngineError = "inference_engine_error"
	NotifTypeEncoderRestart       = "encoder_restart"
	NotifTypeEncoderSuspended     = "encoder_suspended"
	NotifTypeStoreConnError       = "store_connection_error"
	NotifTypeScenarioStartFailed  = "scenario_start_failed"
	NotifTypeScenarioPipelineErr  = "scenario_pipeline_error"
	NotifTypeSystemStartup        = "system_startup"
	NotifTypeSystemShutdown       = "system_shutdown"
	NotifTypeConfigChanged        = "config_changed"
)

// DefaultSeverityForType 返回通知类型对应的默认严重度
func DefaultSeverityForType(notifType string) string {
	switch notifType {
	case NotifTypeChannelDisconnected, NotifTypeChannelPermanentErr,
		NotifTypeEncoderSuspended, NotifTypeStoreConnError:
		return NotificationSeverityCritical
	case NotifTypeChannelReconnecting, NotifTypeChannelDegraded,
		NotifTypeInferenceTimeout, NotifTypeEncoderRestart,
		NotifTypeSystemShutdown:
		return NotificationSeverityWarning
	case NotifTypeInferenceWorkerPanic, NotifTypeInferenceEngineError,
		NotifTypeScenarioStartFailed, NotifTypeScenarioPipelineErr:
		return NotificationSeverityError
	default:
		return NotificationSeverityInfo
	}
}

// NotificationListOpts 通知列表查询选项
type NotificationListOpts struct {
	Severity   string
	Type       string
	Source     string
	ChannelID  string
	UnreadOnly bool
	Limit      int
	Offset     int
}
