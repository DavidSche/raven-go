package dsl

type Trigger struct {
	Event          string   `json:"event"`
	RoiRefs        []string `json:"roi_refs,omitempty"`
	DwellThreshold float64  `json:"dwell_threshold,omitempty"`
	// region_count 触发器的计数比较：CountOperator 取 compareNum 词表
	// （ge/gt/eq/le/lt/ne），空值时默认 "ge"；CountValue 空时默认 1。
	CountOperator string  `json:"count_operator,omitempty"`
	CountValue    float64 `json:"count_value,omitempty"`
}

type DSLRuleDef struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Enabled       bool             `json:"enabled"`
	Trigger       Trigger          `json:"trigger"`
	DwellTimeMode string           `json:"dwell_time_mode,omitempty"`
	When          Condition        `json:"when,omitempty"`
	Aggregate     *Aggregate       `json:"aggregate,omitempty"`
	Having        *HavingCondition `json:"having,omitempty"`
	Then          []Action         `json:"then"`
}

type Condition struct {
	All      []Condition `json:"all,omitempty"`
	Any      []Condition `json:"any,omitempty"`
	Fact     string      `json:"fact,omitempty"`
	Operator string      `json:"operator,omitempty"`
	Value    any         `json:"value,omitempty"`
	// m5: RoiRefs 携带 ROI 引用列表，使 ParseCondition 构造的 FactCondition
	// 能预填充 RoiRefs 字段，让 PreparseRoiRefs 优化路径生效。
	RoiRefs []string `json:"roi_refs,omitempty"`
}

func (c Condition) IsLeaf() bool {
	return c.Fact != ""
}

type Aggregate struct {
	Type      string `json:"type"`
	WindowSec int    `json:"window_sec,omitempty"`
	GroupBy   string `json:"group_by,omitempty"`
}

type HavingCondition struct {
	Operator string  `json:"operator"`
	Value    float64 `json:"value"`
}

type Action struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
}
