package pipeline

// Template Config structs for ConfigZero-based JSON Schema generation.
// Each struct corresponds to a Rule Template that accepts configuration parameters.

// ProximityConfig is the ConfigZero for the proximity template.
type ProximityConfig struct {
	ProximityThreshold int     `json:"proximity_threshold" jsonschema:"title=接近阈值,minimum=1,default=60"`
	ClassFilter        string  `json:"class_filter,omitempty" jsonschema:"title=类别过滤"`
	Cooldown           float64 `json:"cooldown,omitempty" jsonschema:"title=冷却时间(秒),minimum=0,default=5"`
}

// LoiteringConfig is the ConfigZero for the loitering template.
type LoiteringConfig struct {
	LoiteringTime float64 `json:"loitering_time" jsonschema:"title=停留时间(秒),minimum=0,default=5"`
}

// DslConfig is the ConfigZero for the dsl template.
type DslConfig struct {
	Conditions string `json:"conditions,omitempty" jsonschema:"title=条件表达式(JSON)"`
	Actions    string `json:"actions,omitempty" jsonschema:"title=动作列表(JSON)"`
}
