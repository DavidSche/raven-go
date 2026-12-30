package class_counter

// ClassCounterConfig — 分类计数参数
type ClassCounterConfig struct {
	ClassLabels []string `json:"class_labels" title:"Class Labels" desc:"List of class labels to count" required:"true"`
	WindowMs    int      `json:"window_ms,omitempty" title:"Time Window (ms)" default:"0" minimum:"0" maximum:"60000" desc:"Sliding time window for counting (0 = cumulative)"`
	MinConf     float32  `json:"min_conf,omitempty" title:"Min Confidence" default:"0.25" minimum:"0" maximum:"1" desc:"Minimum detection confidence to include in count"`
}
