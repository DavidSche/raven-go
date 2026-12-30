package overlay

// OverlayConfig — 渲染叠加参数（Struct Tag 自动生成 JSON Schema）
type OverlayConfig struct {
	// Cache
	MaxAgeMs int `json:"max_age_ms" title:"Cache Max Age (ms)" desc:"Maximum age for overlay cache entries" default:"1000" minimum:"100" maximum:"10000"`

	// Drawing toggles
	DrawBbox      bool `json:"draw_bbox" title:"Draw BBox" desc:"Draw bounding boxes around detections" default:"true"`
	DrawLabel     bool `json:"draw_label" title:"Draw Label" desc:"Draw class labels above detections" default:"true"`
	DrawConf      bool `json:"draw_conf" title:"Draw Confidence" desc:"Show confidence score alongside label" default:"true"`
	DrawMask      bool `json:"draw_mask" title:"Draw Mask" desc:"Draw segmentation masks" default:"false"`
	DrawKeypoints bool `json:"draw_keypoints" title:"Draw Keypoints" desc:"Draw pose keypoints" default:"false"`
	DrawSkeleton  bool `json:"draw_skeleton" title:"Draw Skeleton" desc:"Draw skeleton connections between keypoints" default:"false"`

	// Drawing style
	LineThickness  int     `json:"line_thickness" title:"Line Thickness" desc:"Bounding box line thickness in pixels" default:"2" minimum:"1" maximum:"10"`
	FontScale      float64 `json:"font_scale" title:"Font Scale" desc:"Label font scale factor" default:"0.45" minimum:"0.1" maximum:"2.0" raven_step:"0.05"`
	KeyPointRadius int     `json:"keypoint_radius" title:"Keypoint Radius" desc:"Radius of keypoint circles in pixels" default:"4" minimum:"1" maximum:"20"`
	KeyPointThresh float64 `json:"keypoint_thresh" title:"Keypoint Threshold" desc:"Minimum confidence to display a keypoint" default:"0.5" minimum:"0" maximum:"1" raven_step:"0.05"`

	// EMA smoothing
	EmaAlpha  float64 `json:"ema_alpha" title:"EMA Alpha" desc:"Exponential moving average smoothing factor" default:"0.75" minimum:"0" maximum:"1" raven_step:"0.05"`
	EmaMaxAge int     `json:"ema_max_age" title:"EMA Max Age" desc:"Maximum age in frames for EMA tracking" default:"45" minimum:"1" maximum:"300"`

	// Proximity visualization
	DrawProximity        bool    `json:"draw_proximity" title:"Draw Proximity" desc:"Color bounding boxes by proximity level" default:"false"`
	DrawProximityHUD     bool    `json:"draw_proximity_hud" title:"Draw Proximity HUD" desc:"Show proximity status HUD panel" default:"false"`
	DrawDepthPiP         bool    `json:"draw_depth_pip" title:"Draw Depth PiP" desc:"Show picture-in-picture depth map" default:"false"`
	DepthPiPScale        float64 `json:"depth_pip_scale" title:"Depth PiP Scale" desc:"Scale ratio for depth picture-in-picture" default:"0.22" minimum:"0.05" maximum:"0.5" raven_step:"0.01"`
	ProximitySafeRatio   float64 `json:"proximity_safe_ratio" title:"Proximity Safe Ratio" desc:"Depth ratio below which is safe (green)" default:"0.15" minimum:"0" maximum:"1" raven_step:"0.05"`
	ProximityDangerRatio float64 `json:"proximity_danger_ratio" title:"Proximity Danger Ratio" desc:"Depth ratio above which is danger (red)" default:"0.70" minimum:"0" maximum:"1" raven_step:"0.05"`
}
