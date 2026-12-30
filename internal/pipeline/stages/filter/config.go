package filter

// FilterConfig — 检测过滤参数（Struct Tag 自动生成 JSON Schema）
type FilterConfig struct {
	MinBoxSize    int     `json:"min_box_size" title:"Min Box Size (px)" desc:"Minimum bounding box size in pixels" default:"5" minimum:"0" maximum:"1000"`
	MinConf       float64 `json:"min_conf" title:"Min Confidence" desc:"Minimum detection confidence threshold" default:"0.3" minimum:"0" maximum:"1" raven_step:"0.05"`
	MaxObjects    int     `json:"max_objects" title:"Max Objects" desc:"Maximum number of objects to keep (0 = unlimited)" default:"0" minimum:"0" maximum:"1000"`
	FilterClasses []int   `json:"classes" title:"Filter Classes" desc:"Only keep these class IDs (empty = all)" raven_class_selector:"true"`
	MinFrames     int     `json:"min_frames" title:"Min Frames" desc:"Minimum consecutive frames a detection must appear" default:"1" minimum:"1" maximum:"100"`
	CooldownMs    int     `json:"cooldown_ms" title:"Cooldown (ms)" desc:"Cooldown period in ms before re-triggering after disappearance" default:"0" minimum:"0" maximum:"60000"`
}
