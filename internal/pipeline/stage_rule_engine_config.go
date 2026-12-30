package pipeline

// RuleEngineConfig — 规则引擎参数（Struct Tag 自动生成 JSON Schema）
type RuleEngineConfig struct {
	RuleRefs             []string `json:"rule_refs" title:"Rule References" desc:"List of rule type names to activate" raven_ref:"rule"`
	ConsecutiveFrames    int      `json:"consecutive_frames,omitempty" title:"Consecutive Frames" desc:"Anomaly frames above threshold required before alerting" minimum:"1" maximum:"300"`
	AlertCooldownSeconds int      `json:"alert_cooldown_seconds,omitempty" title:"Alert Cooldown (s)" desc:"Minimum seconds between anomaly alerts" minimum:"0" maximum:"86400"`
	RecoveryFrames       int      `json:"recovery_frames,omitempty" title:"Recovery Frames" desc:"Normal frames below threshold required before recovery" minimum:"1" maximum:"300"`

	RuleID                          string `json:"rule_id,omitempty" title:"Anomaly Rule ID" desc:"Identity used to isolate anomaly temporal state"`
	RuleVersion                     string `json:"rule_version,omitempty" title:"Anomaly Rule Version" desc:"Identity used to isolate anomaly temporal state"`
	StreamDiscontinuityResetSeconds int    `json:"stream_discontinuity_reset_seconds,omitempty" title:"Stream Discontinuity Reset (s)" desc:"Reset anomaly temporal state when StreamPTS regresses or advances by more than this interval" minimum:"1" maximum:"86400"`
}
