package simulation

import (
	"fmt"
)

// ─── Profile 编译 ────────────────────────────────────────────────────────

// PipelineOverride 定义仿真 pipeline 请求中的 override 参数。
// 用户可在前端 PipelineStagePanel 中临时修改 stage 参数，
// 这些 override 会合并到 Profile 原始配置上。
type PipelineOverride struct {
	Stages   []PipelineStageConfig `json:"stages,omitempty"`
	ModelKey string                `json:"model_key,omitempty"`
}

// ResolveProfile 将 ProfileRecord 编译为 SimulationPipelineConfig。
//
// 编译规则：
//  1. model_key: 优先使用 override，其次使用 profile modelKey
//  2. stages:    以 profile.Pipeline.Stages 为基础，
//     将 override.Stages 中同 name 的 stage 合并覆盖（只覆盖 enabled 和 params），
//     stage 级 model_key 通过 params.model_key 透传
func ResolveProfile(profileName, modelKey string, pipelineStages []ProfilePipelineStage, override *PipelineOverride) (*SimulationPipelineConfig, error) {
	if len(pipelineStages) == 0 {
		return nil, fmt.Errorf("profile %q has no pipeline stages", profileName)
	}

	// 1. 确定 model_key
	if override != nil && override.ModelKey != "" {
		modelKey = override.ModelKey
	}

	// 2. Build override index by stage name
	overrideIdx := make(map[string]*PipelineStageConfig)
	if override != nil {
		for i := range override.Stages {
			overrideIdx[override.Stages[i].Name] = &override.Stages[i]
		}
	}

	stages := make([]PipelineStageConfig, 0, len(pipelineStages))
	for _, src := range pipelineStages {
		sc := PipelineStageConfig{
			Name:    src.Name,
			Enabled: src.Enabled,
			Params:  make(map[string]any),
		}
		for k, v := range src.Params {
			sc.Params[k] = v
		}
		if src.ModelKey != "" {
			sc.Params["model_key"] = src.ModelKey
		}
		if ov, ok := overrideIdx[src.Name]; ok {
			sc.Enabled = ov.Enabled
			for k, v := range ov.Params {
				sc.Params[k] = v
			}
		}
		stages = append(stages, sc)
	}

	return &SimulationPipelineConfig{
		ModelKey: modelKey,
		Stages:   stages,
	}, nil
}

// ProfilePipelineStage 描述 Profile pipeline 中一个 stage 的必要字段，
// 供 ResolveProfile 使用，避免直接依赖 model 包。
type ProfilePipelineStage struct {
	Name     string
	Enabled  bool
	Params   map[string]any
	ModelKey string
}
