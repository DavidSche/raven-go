package model

import (
	"encoding/json"
	"time"
)

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type SpatialAsset struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Points    []Point        `json:"points"`
	ChannelID string         `json:"channel_id,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type ChannelRef struct {
	ChannelID string `json:"channel_id"`
	Profile   string `json:"profile,omitempty"`
	IsPrimary bool   `json:"is_primary,omitempty"`
}

type ChannelBinding struct {
	ChannelID        string       `json:"channel_id"`
	Profile          string       `json:"profile,omitempty"`
	IsPrimary        bool         `json:"is_primary,omitempty"`
	PipelineOverride *PipelineDef `json:"pipeline_override,omitempty"`
	ModelKey         string       `json:"model_key,omitempty"`
	Display          string       `json:"display,omitempty"` // "always" | "on_demand" | "hidden", default "always"
}

type Scenario struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Description     string           `json:"description,omitempty"`
	Status          string           `json:"status"`
	ChannelBindings []ChannelBinding `json:"channel_bindings"`
	ChannelRefs     []ChannelRef     `json:"channel_refs,omitempty"`
	SpatialAssets   []*SpatialAsset  `json:"spatial_assets"`
	DefaultPipeline *PipelineDef     `json:"default_pipeline,omitempty"`
	Pipeline        *PipelineDef     `json:"pipeline,omitempty"`
	Rules           []*RuleDef       `json:"rules,omitempty"`
	Actions         []*ActionDef     `json:"actions,omitempty"`
	Tags            []string         `json:"tags,omitempty"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

type PipelineStageDef struct {
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Params     map[string]any `json:"params,omitempty"`
	ChannelRef string         `json:"channel_ref,omitempty"`
	ModelKey   string         `json:"model_key,omitempty"`
	Mode       string         `json:"mode,omitempty"`
}

type PipelineDef struct {
	Stages []PipelineStageDef `json:"stages"`
}

type RuleTrigger struct {
	Event          string   `json:"event"`
	RoiRefs        []string `json:"roi_refs,omitempty"`
	DwellThreshold int      `json:"dwell_threshold,omitempty"`
	CountOperator  string   `json:"count_operator,omitempty"`
	CountValue     int      `json:"count_value,omitempty"`
	ClassValue     string   `json:"class_value,omitempty"`
}

type RuleCondition struct {
	All      []RuleCondition `json:"all,omitempty"`
	Any      []RuleCondition `json:"any,omitempty"`
	Fact     string          `json:"fact,omitempty"`
	Operator string          `json:"operator,omitempty"`
	Value    any             `json:"value,omitempty"`
	// 条件级 ROI 引用列表：与 dsl.Condition.RoiRefs 对齐，承载空间类 fact
	// （in_region/dwell_time/region_count 等）的 ROI 归属。缺省时下游
	// convertCondition 透传为 nil，DSL 求值按既有回退逻辑处理。
	RoiRefs []string `json:"roi_refs,omitempty"`
}

type AggregateDef struct {
	Type      string `json:"type"`
	WindowSec int    `json:"window_sec,omitempty"`
	GroupBy   string `json:"group_by,omitempty"`
}

type HavingCondition struct {
	Operator string  `json:"operator"`
	Value    float64 `json:"value"`
}

type ActionRef struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
}

type RuleDef struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Enabled       bool             `json:"enabled"`
	Scope         string           `json:"scope,omitempty"`
	ChannelID     string           `json:"channel_id,omitempty"`
	Trigger       RuleTrigger      `json:"trigger"`
	When          RuleCondition    `json:"when,omitempty"`
	Aggregate     *AggregateDef    `json:"aggregate,omitempty"`
	Having        *HavingCondition `json:"having,omitempty"`
	Then          []ActionRef      `json:"then"`
	DwellTimeMode string           `json:"dwell_time_mode,omitempty"`
	ScenarioIDs   []string         `json:"scenario_ids,omitempty"`
}

type ActionDef struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Params      map[string]any `json:"params,omitempty"`
	ScenarioIDs []string       `json:"scenario_ids,omitempty"`
}

type ChannelRecord struct {
	ID            string          `json:"id"`
	Source        string          `json:"source"`
	Profile       string          `json:"profile,omitempty"`
	Status        string          `json:"status"`
	DesiredStatus string          `json:"desired_status,omitempty"`
	Width         int             `json:"width,omitempty"`
	Height        int             `json:"height,omitempty"`
	Config        map[string]any  `json:"config,omitempty"`
	ROI           json.RawMessage `json:"roi,omitempty"`
	SnapshotAt    time.Time       `json:"snapshot_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type SubscriberConfig struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Enabled    bool           `json:"enabled"`
	Config     map[string]any `json:"config"`
	EventTypes []string       `json:"event_types,omitempty"`
	Channels   []string       `json:"channels,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type ModelRecord struct {
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	ModelPath     string    `json:"model_path"`
	NumThreads    int       `json:"num_threads"`
	ConfThreshold float32   `json:"conf_threshold"`
	IOUThreshold  float32   `json:"iou_threshold"`
	MaskThreshold float32   `json:"mask_threshold"`
	InputSize     int       `json:"input_size"`
	NumClasses    int       `json:"num_classes"`
	Classes       []int     `json:"classes"`
	Half          bool      `json:"half"`
	Int8          bool      `json:"int8"` // P2: INT8 量化模型标记
	Segmentation  bool      `json:"segmentation"`
	Task          string    `json:"task"`
	Description   string    `json:"description"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ProfileRecord struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	ModelKey    string       `json:"model_key,omitempty"`
	TargetFPS   *int         `json:"target_fps,omitempty"`
	Version     int          `json:"version,omitempty"`
	Pipeline    *PipelineDef `json:"pipeline,omitempty"`
	// PipelineDAG Manifest v2.0 的 canonical DAG（原始 JSON，避免 model→scenario 循环依赖）
	PipelineDAG *json.RawMessage `json:"pipeline_dag,omitempty"`
	DSLRules    []any            `json:"dsl_rules,omitempty"`
	Graph       string           `json:"graph,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

type UserRecord struct {
	ID                     string     `json:"id"`
	Username               string     `json:"username"`
	PasswordHash           string     `json:"-"`
	DisplayName            string     `json:"display_name,omitempty"`
	Role                   string     `json:"role"`
	Status                 string     `json:"status"`
	LastLoginAt            *time.Time `json:"last_login_at,omitempty"`
	PasswordChangeRequired bool       `json:"password_change_required,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

type SystemConfig struct {
	ID          string    `json:"id"`
	Category    string    `json:"category"`
	Key         string    `json:"key"`
	Value       string    `json:"value"`
	ValueType   string    `json:"value_type"`
	Description string    `json:"description,omitempty"`
	IsPublic    bool      `json:"is_public"`
	SortOrder   int       `json:"sort_order"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type EventSubscription struct {
	ScenarioID string   `json:"scenario_id"`
	EventTypes []string `json:"event_types,omitempty"`
}

type Integration struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Type          string              `json:"type"`
	Status        string              `json:"status"`
	Description   string              `json:"description,omitempty"`
	Config        map[string]any      `json:"config"`
	Subscriptions []EventSubscription `json:"subscriptions,omitempty"`
	Tags          []string            `json:"tags,omitempty"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
}
