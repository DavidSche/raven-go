package scenario

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ExportOptions 导出选项
type ExportOptions struct {
	PkgID         string `json:"pkg_id,omitempty"`
	Version       string `json:"version,omitempty"`
	Name          string `json:"name,omitempty"`
	Description   string `json:"description,omitempty"`
	Author        string `json:"author,omitempty"`
	SchemaVersion string `json:"schema_version,omitempty"` // "1.0"（默认）或 "2.0"
	Category      string `json:"category,omitempty"`
	Thumbnail     string `json:"thumbnail,omitempty"`
}

// Exporter 场景包导出引擎
type Exporter struct {
	store store.Store
}

// NewExporter 创建导出引擎
func NewExporter(s store.Store) *Exporter {
	return &Exporter{store: s}
}

// ExportScenario 将现有 Scenario 导出为场景包 ZIP
//
// 根据 opts.SchemaVersion 选择清单格式：
//   - "2.0" → ManifestV2（含 PipelineDAG / UI / Dependencies 声明）
//   - "1.0" 或空 → Manifest v1.0（线性 Pipeline，向后兼容）
func (e *Exporter) ExportScenario(ctx context.Context, scenarioID string, opts *ExportOptions) ([]byte, error) {
	// 1. 读取 Scenario
	sc, err := e.store.GetScenario(ctx, scenarioID)
	if err != nil {
		return nil, fmt.Errorf("get scenario: %w", err)
	}

	// 2. 根据 schema_version 构建对应 Manifest
	var manifestJSON []byte
	if opts != nil && opts.SchemaVersion == "2.0" {
		manifestV2, err := e.buildManifestV2FromScenario(sc, opts)
		if err != nil {
			return nil, fmt.Errorf("build manifest v2: %w", err)
		}
		manifestJSON, err = json.MarshalIndent(manifestV2, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal manifest v2: %w", err)
		}
	} else {
		manifest, err := e.buildManifestFromScenario(sc, opts)
		if err != nil {
			return nil, fmt.Errorf("build manifest: %w", err)
		}
		manifestJSON, err = json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal manifest: %w", err)
		}
	}

	// 3. 打包为 ZIP
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)

	f, err := w.Create("manifest.json")
	if err != nil {
		return nil, fmt.Errorf("create manifest.json in zip: %w", err)
	}
	if _, err := f.Write(manifestJSON); err != nil {
		return nil, fmt.Errorf("write manifest.json: %w", err)
	}

	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("close zip: %w", err)
	}

	return buf.Bytes(), nil
}

// buildManifestFromScenario 从 Scenario 构建 Manifest
func (e *Exporter) buildManifestFromScenario(sc *model.Scenario, opts *ExportOptions) (*Manifest, error) {
	manifest := &Manifest{
		SchemaVersion:         "1.0",
		RequiredChannels:      []ChannelContract{},
		RequiredSpatialAssets: []SpatialAssetContract{},
		RequiredModels:        []ModelContract{},
		Rules:                 []ManifestRule{},
	}

	// 元信息
	if opts != nil {
		if opts.PkgID != "" {
			manifest.PkgID = opts.PkgID
		} else {
			manifest.PkgID = "com.raven.scene." + sanitizeForPkgID(sc.Name)
		}
		if opts.Version != "" {
			manifest.Version = opts.Version
		} else {
			manifest.Version = "1.0.0"
		}
		if opts.Name != "" {
			manifest.Name = opts.Name
		} else {
			manifest.Name = sc.Name
		}
		if opts.Description != "" {
			manifest.Description = opts.Description
		}
		if opts.Author != "" {
			manifest.Author = opts.Author
		}
	} else {
		manifest.PkgID = "com.raven.scene." + sanitizeForPkgID(sc.Name)
		manifest.Version = "1.0.0"
		manifest.Name = sc.Name
	}

	// ChannelBindings → required_channels
	for i, cb := range sc.ChannelBindings {
		key := fmt.Sprintf("CH_%d", i)
		manifest.RequiredChannels = append(manifest.RequiredChannels, ChannelContract{
			Key:       key,
			Name:      fmt.Sprintf("Channel %d", i+1),
			Required:  true,
			IsPrimary: cb.IsPrimary,
		})
	}

	// SpatialAssets → required_spatial_assets
	for i, sa := range sc.SpatialAssets {
		key := fmt.Sprintf("SA_%d", i)
		minPoints := 3
		if sa.Type == "line" {
			minPoints = 2
		}
		manifest.RequiredSpatialAssets = append(manifest.RequiredSpatialAssets, SpatialAssetContract{
			Key:       key,
			Type:      sa.Type,
			Name:      sa.Name,
			Required:  true,
			MinPoints: minPoints,
		})
	}

	// Pipeline → required_models + 占位符替换
	if sc.DefaultPipeline != nil || sc.Pipeline != nil {
		pipeline := sc.DefaultPipeline
		if pipeline == nil {
			pipeline = sc.Pipeline
		}
		manifest.Pipeline = e.buildPipelineWithPlaceholders(pipeline, sc)
	}

	// Rules → ManifestRule
	for _, rule := range sc.Rules {
		mr := RuleDefToManifestRule(rule)
		manifest.Rules = append(manifest.Rules, mr)
	}

	// Profile
	for _, cb := range sc.ChannelBindings {
		if cb.Profile != "" {
			manifest.Profile = cb.Profile
			break
		}
	}

	return manifest, nil
}

// buildPipelineWithPlaceholders 将 Pipeline 中的真实 ID 替换为占位符
func (e *Exporter) buildPipelineWithPlaceholders(pipeline *model.PipelineDef, sc *model.Scenario) *model.PipelineDef {
	result := &model.PipelineDef{
		Stages: make([]model.PipelineStageDef, len(pipeline.Stages)),
	}

	modelIdx := 0
	saIdx := 0

	for i, stage := range pipeline.Stages {
		s := stage // copy
		s.Params = make(map[string]any)
		for k, v := range stage.Params {
			s.Params[k] = v
		}

		// 替换 model_key
		if s.ModelKey != "" {
			key := fmt.Sprintf("MODEL_%d", modelIdx)
			s.ModelKey = "${" + key + "}"
			modelIdx++
		}

		// 替换 params 中的 ROI 引用
		if s.Params != nil {
			for k, v := range s.Params {
				if str, ok := v.(string); ok {
					// 检查是否是 SpatialAsset ID（sa_ 前缀）
					if strings.HasPrefix(str, "sa_") {
						saKey := fmt.Sprintf("SA_%d", saIdx)
						s.Params[k] = "${" + saKey + "}"
						saIdx++
					}
				}
			}
		}

		result.Stages[i] = s
	}

	return result
}

// sanitizeForPkgID 将名称转换为合法的 pkg_id 片段
func sanitizeForPkgID(name string) string {
	result := strings.ToLower(name)
	result = strings.ReplaceAll(result, " ", "_")
	result = strings.ReplaceAll(result, "-", "_")
	// 只保留字母、数字和下划线
	var b strings.Builder
	for _, r := range result {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	// 去掉连续下划线
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	return strings.Trim(s, "_")
}

// ─── v2.0 导出（PipelineDAG / UI / Dependencies 序列化）────────────────────

// buildManifestV2FromScenario 从 Scenario 构建 ManifestV2
//
// 复用 v1 的契约构建逻辑，额外完成：
//  1. 将线性 Pipeline 转换为 PipelineDAG（线性链式 DAG）
//  2. 设置 schema_version = "2.0"
//  3. 保留 Pipeline 字段（v1 兼容，便于 v1 实例化器回退）
//  4. UI / Integrations / Dependencies 留空（Scenario 不持有这些声明）
func (e *Exporter) buildManifestV2FromScenario(sc *model.Scenario, opts *ExportOptions) (*ManifestV2, error) {
	// 1. 复用 v1 构建逻辑
	v1Manifest, err := e.buildManifestFromScenario(sc, opts)
	if err != nil {
		return nil, err
	}

	// 2. 转换为 ManifestV2
	manifestV2 := &ManifestV2{
		SchemaVersion:         "2.0",
		PkgID:                 v1Manifest.PkgID,
		Version:               v1Manifest.Version,
		Name:                  v1Manifest.Name,
		Description:           v1Manifest.Description,
		Category:              "",
		Thumbnail:             "",
		RequiredChannels:      v1Manifest.RequiredChannels,
		RequiredSpatialAssets: v1Manifest.RequiredSpatialAssets,
		RequiredModels:        v1Manifest.RequiredModels,
		Profile:               v1Manifest.Profile,
		Rules:                 v1Manifest.Rules,
	}

	// 从 opts 补充 v2.0 扩展字段
	if opts != nil {
		manifestV2.Category = opts.Category
		manifestV2.Thumbnail = opts.Thumbnail
		if opts.Description != "" {
			manifestV2.Description = opts.Description
		}
	}

	// 3. Pipeline 处理：同时保留 Pipeline（v1 兼容）和 PipelineDAG（v2 声明）
	if v1Manifest.Pipeline != nil && len(v1Manifest.Pipeline.Stages) > 0 {
		// 保留 v1 Pipeline（json.RawMessage 形式）
		pipelineJSON, err := json.Marshal(v1Manifest.Pipeline)
		if err != nil {
			return nil, fmt.Errorf("marshal pipeline for v2: %w", err)
		}
		raw := json.RawMessage(pipelineJSON)
		manifestV2.Pipeline = &raw

		// 转换为 DAG（线性链式）
		manifestV2.PipelineDAG = linearPipelineToDAG(v1Manifest.Pipeline)
	}

	return manifestV2, nil
}

// linearPipelineToDAG 将线性 Pipeline 转换为链式 DAG
//
// 每个 Stage 映射为一个 DAG Node，相邻 Stage 之间通过 Edge 连接：
//
//	node_0 → node_1 → node_2 → ...
//
// 节点位置按 X 轴等距排列，便于前端 ReactFlow 渲染。
func linearPipelineToDAG(pipeline *model.PipelineDef) *PipelineDAG {
	stages := pipeline.Stages
	nodes := make([]PipelineNode, 0, len(stages))
	edges := make([]PipelineEdge, 0)

	for i, stage := range stages {
		nodeID := fmt.Sprintf("node_%d", i)
		node := PipelineNode{
			ID:       nodeID,
			Stage:    stage.Name,
			Enabled:  stage.Enabled,
			Params:   stage.Params,
			ModelKey: stage.ModelKey,
			Mode:     stage.Mode,
			Position: &NodePosition{
				X: float64(i * 250),
				Y: 100,
			},
		}
		nodes = append(nodes, node)

		if i > 0 {
			edges = append(edges, PipelineEdge{
				From:  fmt.Sprintf("node_%d", i-1),
				To:    nodeID,
				Label: stage.Name,
			})
		}
	}

	return &PipelineDAG{Nodes: nodes, Edges: edges}
}
