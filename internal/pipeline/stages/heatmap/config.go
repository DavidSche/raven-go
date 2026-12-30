package heatmap

// HeatmapConfig — 热力图参数
type HeatmapConfig struct {
	Resolution int     `json:"resolution" title:"Resolution" default:"64" minimum:"16" maximum:"256" desc:"Heatmap grid resolution (pixels per axis)"`
	DecayAlpha float64 `json:"decay_alpha" title:"Decay Alpha" default:"0.95" minimum:"0.5" maximum:"1.0" desc:"Exponential decay factor per frame (1.0 = no decay, 0.5 = fast decay)"`
	Sigma      float64 `json:"sigma" title:"Gaussian Sigma" default:"2.0" minimum:"0.5" maximum:"10.0" desc:"Gaussian kernel sigma for heatmap smoothing"`
	MinConf    float32 `json:"min_conf,omitempty" title:"Min Confidence" default:"0.25" minimum:"0" maximum:"1" desc:"Minimum detection confidence to include"`
	UseTracks  bool    `json:"use_tracks,omitempty" title:"Use Tracks" default:"true" desc:"Use tracked positions instead of raw detections for smoother heatmap"`
}
