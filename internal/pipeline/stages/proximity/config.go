package proximity

// ProximityConfig — 接近度检测参数（Struct Tag 自动生成 JSON Schema）
type ProximityConfig struct {
	SafeRatio   float64 `json:"safe_ratio" title:"Safe Ratio" desc:"Depth ratio below which is considered safe (green)" default:"0.15" minimum:"0" maximum:"1" raven_step:"0.05"`
	DangerRatio float64 `json:"danger_ratio" title:"Danger Ratio" desc:"Depth ratio above which is considered danger (red)" default:"0.70" minimum:"0" maximum:"1" raven_step:"0.05"`
	DepthMethod string  `json:"depth_method" title:"Depth Method" desc:"Method to compute depth from detection region" default:"median" raven_widget:"select"`
}
