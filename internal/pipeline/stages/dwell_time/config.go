package dwell_time

// DwellTimeConfig — 驻留时间计算参数
//
// 应用场景：AI_Smart_Store_Analytics（门店客流驻留分析）、ATM 停留检测、敏感区域逗留
// 算法来源：基于 TrackID 的进入/离开时间戳计算驻留时长
type DwellTimeConfig struct {
	// TrackIDs 限定需要统计的 TrackID 列表；为空表示统计所有 Track
	TrackIDs []int `json:"track_ids,omitempty" title:"Track IDs" desc:"Track IDs to monitor (empty = all tracks)"`

	// ROIKey 关联的空间资产 Key（用于判定进入/离开区域）
	// 为空时基于全画面判定
	ROIKey string `json:"roi_key,omitempty" title:"ROI Key" desc:"Spatial asset key for region-based dwell detection"`

	// ThresholdMs 驻留阈值（毫秒），超过该阈值才记录到结果
	// 默认 5000ms（5 秒）
	ThresholdMs int `json:"threshold_ms,omitempty" title:"Threshold (ms)" default:"5000" minimum:"0" maximum:"600000" desc:"Minimum dwell duration to report (ms)"`

	// MaxTracks 最多跟踪的 Track 数量，避免内存膨胀
	// 默认 256
	MaxTracks int `json:"max_tracks,omitempty" title:"Max Tracks" default:"256" minimum:"1" maximum:"4096" desc:"Maximum number of tracks to track dwell time"`

	// ResetOnExit 离开区域时是否重置计时
	// true：离开后重新进入重新计时；false：累计所有停留时间
	ResetOnExit bool `json:"reset_on_exit,omitempty" title:"Reset on Exit" default:"true" desc:"Reset dwell timer when track exits region"`
}
