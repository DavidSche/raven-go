package tracker

// TrackerConfig — 目标跟踪参数（Struct Tag 自动生成 JSON Schema）
type TrackerConfig struct {
	TrackThresh float64 `json:"track_thresh" title:"Track Threshold" desc:"Tracking confidence threshold" default:"0.5" minimum:"0" maximum:"1" raven_step:"0.05"`
	MatchThresh float64 `json:"match_thresh" title:"Match Threshold" desc:"Matching threshold for track association" default:"0.8" minimum:"0" maximum:"1" raven_step:"0.05"`
	MinHits     int     `json:"min_hits" title:"Min Hits" desc:"Minimum detections before track is confirmed" default:"3" minimum:"1" maximum:"30"`
	MaxAge      int     `json:"max_age" title:"Max Age" desc:"Maximum frames to keep lost track" default:"30" minimum:"1" maximum:"300"`
}
