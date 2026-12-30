package scenario

import (
	"github.com/DavidSche/raven-go/internal/store/model"
)

// Manifest 场景包清单结构（独立 DTO，不直接绑定运行时 DSL 类型）
type Manifest struct {
	SchemaVersion         string                 `json:"schema_version"`
	PkgID                 string                 `json:"pkg_id"`
	Version               string                 `json:"version"`
	Name                  string                 `json:"name"`
	Description           string                 `json:"description,omitempty"`
	Category              string                 `json:"category,omitempty"`
	Thumbnail             string                 `json:"thumbnail,omitempty"`
	Author                string                 `json:"author,omitempty"`
	Tags                  []string               `json:"tags,omitempty"`
	RequiredChannels      []ChannelContract      `json:"required_channels"`
	RequiredSpatialAssets []SpatialAssetContract `json:"required_spatial_assets"`
	RequiredModels        []ModelContract        `json:"required_models"`
	Profile               string                 `json:"profile,omitempty"`
	Pipeline              *model.PipelineDef     `json:"pipeline,omitempty"`
	Rules                 []ManifestRule         `json:"rules,omitempty"`
}

// ChannelContract 通道契约
type ChannelContract struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	IsPrimary bool   `json:"is_primary"`
}

// SpatialAssetContract 空间资产契约
type SpatialAssetContract struct {
	Key       string `json:"key"`
	Type      string `json:"type"` // polygon / line / shield
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	MinPoints int    `json:"min_points"` // polygon=3, line=2, shield=3
}

// ModelContract 模型依赖契约
type ModelContract struct {
	Key     string `json:"key"`            // 契约 key，用于 ${key} 占位符引用
	ModelID string `json:"model_id"`       // 对应平台 ModelRecord.ID
	Task    string `json:"task,omitempty"` // detect/segment/pose/obb/classify
}

// ManifestTrigger 规则触发器（清单层 DTO）
type ManifestTrigger struct {
	Event          string   `json:"event"`
	RoiRefs        []string `json:"roi_refs,omitempty"`
	DwellThreshold int      `json:"dwell_threshold,omitempty"`
	CountOperator  string   `json:"count_operator,omitempty"`
	CountValue     int      `json:"count_value,omitempty"`
}

// ManifestRule 规则定义（清单层 DTO，实例化时映射到 model.RuleDef）
type ManifestRule struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Enabled bool                `json:"enabled"`
	Trigger ManifestTrigger     `json:"trigger"`
	When    model.RuleCondition `json:"when,omitempty"`
	Then    []model.ActionRef   `json:"then"`
}

// ManifestRuleToRuleDef 将清单层 ManifestRule 转换为持久化层 model.RuleDef
func ManifestRuleToRuleDef(mr ManifestRule, channelID string) *model.RuleDef {
	return &model.RuleDef{
		ID:        mr.ID,
		Name:      mr.Name,
		Enabled:   mr.Enabled,
		ChannelID: channelID,
		Trigger: model.RuleTrigger{
			Event:          mr.Trigger.Event,
			RoiRefs:        mr.Trigger.RoiRefs,
			DwellThreshold: mr.Trigger.DwellThreshold,
			CountOperator:  mr.Trigger.CountOperator,
			CountValue:     mr.Trigger.CountValue,
		},
		When: mr.When,
		Then: mr.Then,
	}
}

// RuleDefToManifestRule 将 model.RuleDef 转换为 ManifestRule（导出用反向映射）
func RuleDefToManifestRule(rd *model.RuleDef) ManifestRule {
	roiRefs := make([]string, len(rd.Trigger.RoiRefs))
	copy(roiRefs, rd.Trigger.RoiRefs)

	return ManifestRule{
		ID:      rd.ID,
		Name:    rd.Name,
		Enabled: rd.Enabled,
		Trigger: ManifestTrigger{
			Event:          rd.Trigger.Event,
			RoiRefs:        roiRefs,
			DwellThreshold: rd.Trigger.DwellThreshold,
			CountOperator:  rd.Trigger.CountOperator,
			CountValue:     rd.Trigger.CountValue,
		},
		When: rd.When,
		Then: rd.Then,
	}
}
