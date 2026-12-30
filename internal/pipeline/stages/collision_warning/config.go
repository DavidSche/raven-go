package collision_warning

// CollisionWarningConfig — 碰撞预警参数
//
// 应用场景：ADAS（高级驾驶辅助系统）、厂区车辆防碰撞、仓储 AGV 安全
// 算法来源：adas_project 落地实施方案
// 核心逻辑：基于 Track 速度 + 距离估计计算 TTC（Time To Collision）
type CollisionWarningConfig struct {
	// TTCThreshold 碰撞时间阈值（秒），低于该值触发预警
	// 默认 2.0 秒（交通工程标准：2 秒为紧急预警）
	TTCThreshold float64 `json:"ttc_threshold,omitempty" title:"TTC Threshold (s)" default:"2.0" minimum:"0.5" maximum:"10.0" desc:"Time-to-collision threshold in seconds"`

	// MinSpeedMs 最小速度（米/秒），低于该速度不计算 TTC
	// 避免静止目标误报
	MinSpeedMs float64 `json:"min_speed_ms,omitempty" title:"Min Speed (m/s)" default:"0.5" minimum:"0" maximum:"10" desc:"Minimum relative speed to compute TTC (m/s)"`

	// ROIKey 关联的车道/危险区域 ROI Key
	// 为空时基于全画面判定
	ROIKey string `json:"roi_key,omitempty" title:"ROI Key" desc:"Spatial asset key for danger zone"`

	// AlertLevels 告警级别配置（按 TTC 从低到高）
	// 默认：safe>5s, warning 2-5s, critical<2s
	AlertLevels AlertLevelConfig `json:"alert_levels,omitempty" title:"Alert Levels"`

	// TrackHistoryLen 用于速度平滑的历史帧数
	// 默认 5（取最近 5 帧的平均速度）
	TrackHistoryLen int `json:"track_history_len,omitempty" title:"Track History Length" default:"5" minimum:"1" maximum:"30" desc:"Number of frames for speed smoothing"`
}

// AlertLevelConfig — 告警级别阈值
type AlertLevelConfig struct {
	// SafeTTC 安全级别 TTC 阈值（秒），高于此值为 safe
	SafeTTC float64 `json:"safe_ttc,omitempty" default:"5.0" desc:"TTC above this is safe (seconds)"`

	// WarningTTC 警告级别 TTC 阈值（秒），低于此值为 warning
	WarningTTC float64 `json:"warning_ttc,omitempty" default:"2.0" desc:"TTC below this is critical (seconds)"`
}

// DefaultAlertLevels 返回默认告警级别
func DefaultAlertLevels() AlertLevelConfig {
	return AlertLevelConfig{
		SafeTTC:    5.0,
		WarningTTC: 2.0,
	}
}
