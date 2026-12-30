package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// InstantiationParams 实例化参数
type InstantiationParams struct {
	ScenarioName    string                         `json:"scenario_name"`
	ChannelBindings map[string]string              `json:"channel_bindings"` // manifest key → channel ID
	ModelBindings   map[string]string              `json:"model_bindings"`   // manifest 模型契约 key → 模型 ID（覆盖 manifest 默认 model_id）
	SpatialAssets   map[string]*model.SpatialAsset `json:"spatial_assets"`   // manifest key → asset 定义
	AutoDeploy      bool                           `json:"auto_deploy"`
}

// resolveModelID 解析模型契约 key 对应的实际模型 ID
//
// 用户 model_bindings 覆盖优先，缺省回退 manifest 中声明的默认 model_id。
// 这使实例化弹窗可以在默认模型未注册时让用户绑定其他已注册模型，
// 而不是直接因 manifest 写死的 model_id 不存在而失败。
func resolveModelID(m ModelContract, bindings map[string]string) string {
	if id, ok := bindings[m.Key]; ok && id != "" {
		return id
	}
	return m.ModelID
}

// Instantiator 场景包实例化引擎
type Instantiator struct {
	store       store.Store
	depResolver *DependencyResolver
	log         *zap.SugaredLogger
}

// NewInstantiator 创建实例化引擎
func NewInstantiator(s store.Store) *Instantiator {
	return &Instantiator{
		store:       s,
		depResolver: NewDependencyResolver(s),
		log:         logger.With(zap.String("component", "instantiator")),
	}
}

// InstantiateFromPackage 从场景包实例化 Scenario
//
// 根据 manifest 的 schema_version 分发：
//   - "1.0" → instantiateV1（线性 Pipeline，无依赖）
//   - "2.0" → instantiateV2（DAG Pipeline + 依赖解析 + UI 声明）
func (inst *Instantiator) InstantiateFromPackage(
	ctx context.Context,
	packageID string,
	params *InstantiationParams,
) (*model.Scenario, error) {
	// 1. 读取 ScenePackageRecord
	pkg, err := inst.store.GetScenePackage(ctx, packageID)
	if err != nil {
		return nil, fmt.Errorf("get scene package: %w", err)
	}

	// 2. 探测 schema_version 以决定实例化路径
	var peek struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(pkg.Manifest, &peek); err != nil {
		return nil, fmt.Errorf("parse manifest schema_version: %w", err)
	}

	switch peek.SchemaVersion {
	case "2.0":
		return inst.instantiateV2(ctx, pkg, params)
	case "1.0", "":
		return inst.instantiateV1(ctx, pkg, params)
	default:
		return nil, fmt.Errorf("unsupported schema_version: %s", peek.SchemaVersion)
	}
}

// instantiateV1 从 v1.0 场景包实例化 Scenario（线性 Pipeline，无依赖）
func (inst *Instantiator) instantiateV1(
	ctx context.Context,
	pkg *model.ScenePackageRecord,
	params *InstantiationParams,
) (*model.Scenario, error) {
	// 1. 解析 manifest
	var manifest Manifest
	if err := json.Unmarshal(pkg.Manifest, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}

	// 2. 校验 schema_version
	if manifest.SchemaVersion != "1.0" && manifest.SchemaVersion != "" {
		return nil, fmt.Errorf("unsupported schema_version: %s", manifest.SchemaVersion)
	}

	// 4. 校验契约完整性
	if err := inst.validateContracts(ctx, &manifest, params); err != nil {
		return nil, err
	}

	// 5. 创建 SpatialAsset 记录并构建占位符映射
	bindings := NewPlaceholderBindings()
	createdAssetIDs := make([]struct {
		scenarioID string
		assetID    string
	}, 0)

	// 确定主通道 ID（用于 SpatialAsset.ChannelID）
	primaryChannelID := ""
	for _, ch := range manifest.RequiredChannels {
		if ch.IsPrimary {
			if cid, ok := params.ChannelBindings[ch.Key]; ok {
				primaryChannelID = cid
			}
		}
	}
	if primaryChannelID == "" {
		// 降级：按 key 排序取第一个通道，保证确定性
		keys := make([]string, 0, len(params.ChannelBindings))
		for k := range params.ChannelBindings {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			primaryChannelID = params.ChannelBindings[keys[0]]
		}
	}

	scenarioID := generateID("sc_")

	for _, contract := range manifest.RequiredSpatialAssets {
		asset, ok := params.SpatialAssets[contract.Key]
		if !ok {
			if contract.Required {
				return nil, fmt.Errorf("required spatial asset '%s' not provided", contract.Key)
			}
			continue
		}

		asset.ID = generateID("sa_")
		asset.ChannelID = primaryChannelID
		if asset.Type == "" {
			asset.Type = contract.Type
		}

		// 暂存 ID（scenario 创建后由 CreateScenario 统一持久化）
		// 先记录 ID 用于占位符替换
		bindings.SpatialAssets[contract.Key] = asset.ID
		createdAssetIDs = append(createdAssetIDs, struct {
			scenarioID string
			assetID    string
		}{scenarioID, asset.ID})
	}

	// 6. 构建通道和模型占位符映射
	for _, ch := range manifest.RequiredChannels {
		if cid, ok := params.ChannelBindings[ch.Key]; ok {
			bindings.Channels[ch.Key] = cid
		}
	}
	for _, m := range manifest.RequiredModels {
		bindings.Models[m.Key] = resolveModelID(m, params.ModelBindings)
	}

	// 7. 替换 manifest 中的占位符
	resolvedManifestJSON, err := ResolveManifestPlaceholders(pkg.Manifest, bindings)
	if err != nil {
		inst.rollbackAssets(ctx, createdAssetIDs)
		return nil, fmt.Errorf("resolve placeholders: %w", err)
	}

	var resolvedManifest Manifest
	if err := json.Unmarshal(resolvedManifestJSON, &resolvedManifest); err != nil {
		inst.rollbackAssets(ctx, createdAssetIDs)
		return nil, fmt.Errorf("parse resolved manifest: %w", err)
	}

	// 8. 构建 ChannelBindings
	channelBindings := inst.buildChannelBindings(&manifest, &resolvedManifest, params)

	// 9. 构建 Rules
	rules := make([]*model.RuleDef, 0, len(resolvedManifest.Rules))
	for _, mr := range resolvedManifest.Rules {
		rule := ManifestRuleToRuleDef(mr, primaryChannelID)
		rules = append(rules, rule)
	}

	// 10. 构建 Scenario
	now := time.Now()
	scenario := &model.Scenario{
		ID:              scenarioID,
		Name:            params.ScenarioName,
		Status:          "draft",
		ChannelBindings: channelBindings,
		SpatialAssets:   make([]*model.SpatialAsset, 0),
		DefaultPipeline: resolvedManifest.Pipeline,
		Rules:           rules,
		Tags:            []string{"from_package:" + pkg.PkgID},
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// 填充 SpatialAssets 引用
	for _, contract := range manifest.RequiredSpatialAssets {
		if asset, ok := params.SpatialAssets[contract.Key]; ok {
			scenario.SpatialAssets = append(scenario.SpatialAssets, asset)
		}
	}

	// 11. 持久化 Scenario
	if err := inst.store.CreateScenario(ctx, scenario); err != nil {
		// CreateScenario 可能已部分写入（场景行先于资产/规则），需连同场景一并回滚
		inst.rollbackScenario(ctx, scenarioID, createdAssetIDs)
		return nil, fmt.Errorf("create scenario: %w", err)
	}

	// 12. 持久化 Rules 和关联
	for _, rule := range rules {
		ruleToSave := &model.RuleDef{
			ID:        rule.ID,
			Name:      rule.Name,
			Enabled:   rule.Enabled,
			ChannelID: rule.ChannelID,
			Trigger:   rule.Trigger,
			When:      rule.When,
			Then:      rule.Then,
		}
		if err := inst.store.SaveRule(ctx, ruleToSave); err != nil {
			inst.rollbackScenario(ctx, scenarioID, createdAssetIDs)
			return nil, fmt.Errorf("save rule '%s': %w", rule.ID, err)
		}
		if err := inst.store.AssociateRuleWithScenario(ctx, rule.ID, scenarioID); err != nil {
			inst.rollbackScenario(ctx, scenarioID, createdAssetIDs)
			return nil, fmt.Errorf("associate rule '%s' with scenario: %w", rule.ID, err)
		}
	}

	return scenario, nil
}

// validateContracts 校验契约完整性
func (inst *Instantiator) validateContracts(ctx context.Context, manifest *Manifest, params *InstantiationParams) error {
	// 校验 required_channels
	for _, ch := range manifest.RequiredChannels {
		if !ch.Required {
			continue
		}
		if _, ok := params.ChannelBindings[ch.Key]; !ok {
			return fmt.Errorf("required channel '%s' not provided in channel_bindings", ch.Key)
		}
	}

	// 校验 required_spatial_assets
	for _, sa := range manifest.RequiredSpatialAssets {
		if !sa.Required {
			continue
		}
		asset, ok := params.SpatialAssets[sa.Key]
		if !ok {
			return fmt.Errorf("required spatial asset '%s' not provided", sa.Key)
		}
		if len(asset.Points) < sa.MinPoints {
			return fmt.Errorf("spatial asset '%s' needs at least %d points, got %d", sa.Key, sa.MinPoints, len(asset.Points))
		}
	}

	// 校验 required_models
	for _, m := range manifest.RequiredModels {
		modelID := resolveModelID(m, params.ModelBindings)
		rec, err := inst.store.GetModel(ctx, modelID)
		if err != nil || rec == nil {
			return fmt.Errorf("model '%s' (model_id=%s) not found: register the model or bind an existing one via model_bindings", m.Key, modelID)
		}
	}

	return nil
}

// buildChannelBindings 构建 ChannelBindings
func (inst *Instantiator) buildChannelBindings(manifest *Manifest, resolved *Manifest, params *InstantiationParams) []model.ChannelBinding {
	result := make([]model.ChannelBinding, 0, len(manifest.RequiredChannels))
	for _, ch := range manifest.RequiredChannels {
		channelID, ok := params.ChannelBindings[ch.Key]
		if !ok {
			continue
		}

		profile := ""
		if manifest.Profile != "" {
			profile = manifest.Profile
		}

		result = append(result, model.ChannelBinding{
			ChannelID: channelID,
			Profile:   profile,
			IsPrimary: ch.IsPrimary,
		})
	}
	return result
}

// rollbackAssets 回滚已创建的 SpatialAsset
func (inst *Instantiator) rollbackAssets(ctx context.Context, assets []struct {
	scenarioID string
	assetID    string
}) {
	for _, a := range assets {
		if err := inst.store.DeleteSpatialAsset(ctx, a.scenarioID, a.assetID); err != nil {
			inst.log.Warnw("rollback: delete spatial asset failed",
				"scenarioID", a.scenarioID,
				"assetID", a.assetID,
				"error", err,
			)
		}
	}
}

// rollbackScenario 回滚 Scenario 和关联的 SpatialAsset
func (inst *Instantiator) rollbackScenario(ctx context.Context, scenarioID string, assets []struct {
	scenarioID string
	assetID    string
}) {
	inst.rollbackAssets(ctx, assets)
	if err := inst.store.DeleteScenario(ctx, scenarioID); err != nil {
		inst.log.Warnw("rollback: delete scenario failed",
			"scenarioID", scenarioID,
			"error", err,
		)
	}
}

// ─── v2.0 实例化（DAG Pipeline + 依赖解析）────────────────────────────────

// instantiateV2 从 v2.0 场景包实例化 Scenario
//
// 相比 v1.0 的差异：
//  1. 解析 ManifestV2（含 PipelineDAG / UI / Integrations / Dependencies）
//  2. 递归解析依赖包，以 Alias 命名空间暴露依赖契约（如 "${base.PRIMARY_CAM}"）
//  3. PipelineDAG → 线性 PipelineDef（拓扑排序），回退到 Pipeline（v1 兼容字段）
//  4. 合并主包 + 依赖包的契约，统一校验与占位符替换
//  5. Tags 标记 schema_version=2.0 及依赖列表，便于溯源
func (inst *Instantiator) instantiateV2(
	ctx context.Context,
	pkg *model.ScenePackageRecord,
	params *InstantiationParams,
) (*model.Scenario, error) {
	// 1. 解析 ManifestV2
	manifestV2, err := ParseManifestV2(pkg.Manifest)
	if err != nil {
		return nil, fmt.Errorf("parse manifest v2: %w", err)
	}

	// 2. 校验 ManifestV2 完整性
	if err := manifestV2.Validate(); err != nil {
		return nil, fmt.Errorf("manifest v2 invalid: %w", err)
	}

	// 3. 解析依赖（递归 + 循环检测 + 版本约束匹配）
	depGraph, err := inst.depResolver.Resolve(ctx, manifestV2)
	if err != nil {
		return nil, fmt.Errorf("resolve dependencies: %w", err)
	}

	// 4. 校验契约完整性（主包 + 依赖包）
	if err := inst.validateContractsV2(ctx, manifestV2, depGraph, params); err != nil {
		return nil, err
	}

	// 5. 确定主通道 ID（用于 SpatialAsset.ChannelID）
	primaryChannelID := inst.resolvePrimaryChannelV2(manifestV2, depGraph, params)

	scenarioID := generateID("sc_")

	// 6. 创建 SpatialAsset 记录并构建占位符映射
	bindings := NewPlaceholderBindings()
	createdAssets := make([]struct {
		scenarioID string
		assetID    string
	}, 0)

	// 6a. 主包 SpatialAssets
	for _, contract := range manifestV2.RequiredSpatialAssets {
		asset, ok := params.SpatialAssets[contract.Key]
		if !ok {
			if contract.Required {
				inst.rollbackAssets(ctx, createdAssets)
				return nil, fmt.Errorf("required spatial asset '%s' not provided", contract.Key)
			}
			continue
		}
		asset.ID = generateID("sa_")
		asset.ChannelID = primaryChannelID
		if asset.Type == "" {
			asset.Type = contract.Type
		}
		bindings.SpatialAssets[contract.Key] = asset.ID
		createdAssets = append(createdAssets, struct {
			scenarioID string
			assetID    string
		}{scenarioID, asset.ID})
	}

	// 6b. 依赖包 SpatialAssets（以 Alias 命名空间）
	for _, nc := range depGraph.NamespacedContracts.SpatialAssets {
		asset, ok := params.SpatialAssets[nc.NamespacedKey]
		if !ok {
			if nc.SpatialAsset.Required {
				inst.rollbackAssets(ctx, createdAssets)
				return nil, fmt.Errorf("required dependency spatial asset '%s' not provided", nc.NamespacedKey)
			}
			continue
		}
		asset.ID = generateID("sa_")
		asset.ChannelID = primaryChannelID
		if asset.Type == "" {
			asset.Type = nc.SpatialAsset.Type
		}
		bindings.SpatialAssets[nc.NamespacedKey] = asset.ID
		createdAssets = append(createdAssets, struct {
			scenarioID string
			assetID    string
		}{scenarioID, asset.ID})
	}

	// 7. 构建通道和模型占位符映射
	// 7a. 主包
	for _, ch := range manifestV2.RequiredChannels {
		if cid, ok := params.ChannelBindings[ch.Key]; ok {
			bindings.Channels[ch.Key] = cid
		}
	}
	for _, m := range manifestV2.RequiredModels {
		bindings.Models[m.Key] = resolveModelID(m, params.ModelBindings)
	}
	// 7b. 依赖包（以 Alias 命名空间）
	for _, nc := range depGraph.NamespacedContracts.Channels {
		if cid, ok := params.ChannelBindings[nc.NamespacedKey]; ok {
			bindings.Channels[nc.NamespacedKey] = cid
		}
	}
	for _, nc := range depGraph.NamespacedContracts.Models {
		bindings.Models[nc.NamespacedKey] = nc.Model.ModelID
	}

	// 8. 替换 manifest 中的占位符（含 "${alias.KEY}" 形式）
	resolvedManifestJSON, err := ResolveManifestPlaceholders(pkg.Manifest, bindings)
	if err != nil {
		inst.rollbackAssets(ctx, createdAssets)
		return nil, fmt.Errorf("resolve placeholders: %w", err)
	}

	// 重新解析已替换占位符的 ManifestV2
	var resolved ManifestV2
	if err := json.Unmarshal(resolvedManifestJSON, &resolved); err != nil {
		inst.rollbackAssets(ctx, createdAssets)
		return nil, fmt.Errorf("parse resolved manifest v2: %w", err)
	}

	// 9. 确定 Pipeline：DAG → 线性，或使用 Pipeline（v1 兼容字段）
	var pipeline *model.PipelineDef
	if resolved.HasDAG() {
		pipeline = resolved.PipelineDAG.ToLinearPipeline()
	} else if resolved.Pipeline != nil {
		// v2.0 的 Pipeline 字段是 *json.RawMessage，需解析为 model.PipelineDef
		var p model.PipelineDef
		if err := json.Unmarshal(*resolved.Pipeline, &p); err != nil {
			inst.rollbackAssets(ctx, createdAssets)
			return nil, fmt.Errorf("parse pipeline from manifest v2: %w", err)
		}
		pipeline = &p
	}

	// 10. 构建 ChannelBindings（主包 + 依赖包）
	channelBindings := inst.buildChannelBindingsV2(manifestV2, depGraph, params)

	// 11. 构建 Rules（从已解析的 manifest 提取，使用 v1 兼容的 ManifestRule 结构）
	rules := make([]*model.RuleDef, 0, len(resolved.Rules))
	for _, mr := range resolved.Rules {
		rule := ManifestRuleToRuleDef(mr, primaryChannelID)
		rules = append(rules, rule)
	}

	// 12. 构建 Tags（标记 v2.0 + 依赖列表）
	tags := []string{
		"from_package:" + pkg.PkgID,
		"schema:v2.0",
	}
	for _, dep := range depGraph.Direct {
		tags = append(tags, fmt.Sprintf("dep:%s@%s", dep.PkgID, dep.Version))
	}
	if resolved.HasDAG() {
		tags = append(tags, "pipeline:dag")
	}
	if resolved.HasUI() {
		tags = append(tags, "ui:declared")
	}

	// 13. 构建 Scenario
	now := time.Now()
	scenario := &model.Scenario{
		ID:              scenarioID,
		Name:            params.ScenarioName,
		Status:          "draft",
		ChannelBindings: channelBindings,
		SpatialAssets:   make([]*model.SpatialAsset, 0),
		DefaultPipeline: pipeline,
		Rules:           rules,
		Tags:            tags,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// 填充 SpatialAssets 引用（主包）
	for _, contract := range manifestV2.RequiredSpatialAssets {
		if asset, ok := params.SpatialAssets[contract.Key]; ok {
			scenario.SpatialAssets = append(scenario.SpatialAssets, asset)
		}
	}
	// 填充 SpatialAssets 引用（依赖包）
	for _, nc := range depGraph.NamespacedContracts.SpatialAssets {
		if asset, ok := params.SpatialAssets[nc.NamespacedKey]; ok {
			scenario.SpatialAssets = append(scenario.SpatialAssets, asset)
		}
	}

	// 14. 持久化 Scenario
	if err := inst.store.CreateScenario(ctx, scenario); err != nil {
		// CreateScenario 可能已部分写入（场景行先于资产/规则），需连同场景一并回滚
		inst.rollbackScenario(ctx, scenarioID, createdAssets)
		return nil, fmt.Errorf("create scenario: %w", err)
	}

	// 15. 持久化 Rules 和关联
	for _, rule := range rules {
		ruleToSave := &model.RuleDef{
			ID:        rule.ID,
			Name:      rule.Name,
			Enabled:   rule.Enabled,
			ChannelID: rule.ChannelID,
			Trigger:   rule.Trigger,
			When:      rule.When,
			Then:      rule.Then,
		}
		if err := inst.store.SaveRule(ctx, ruleToSave); err != nil {
			inst.rollbackScenario(ctx, scenarioID, createdAssets)
			return nil, fmt.Errorf("save rule '%s': %w", rule.ID, err)
		}
		if err := inst.store.AssociateRuleWithScenario(ctx, rule.ID, scenarioID); err != nil {
			inst.rollbackScenario(ctx, scenarioID, createdAssets)
			return nil, fmt.Errorf("associate rule '%s' with scenario: %w", rule.ID, err)
		}
	}

	return scenario, nil
}

// validateContractsV2 校验 v2.0 契约完整性（主包 + 依赖包）
func (inst *Instantiator) validateContractsV2(
	ctx context.Context,
	manifest *ManifestV2,
	depGraph *ResolvedDependencyGraph,
	params *InstantiationParams,
) error {
	// 主包 required_channels
	for _, ch := range manifest.RequiredChannels {
		if !ch.Required {
			continue
		}
		if _, ok := params.ChannelBindings[ch.Key]; !ok {
			return fmt.Errorf("required channel '%s' not provided in channel_bindings", ch.Key)
		}
	}

	// 依赖包 required_channels（以 Alias 命名空间）
	for _, nc := range depGraph.NamespacedContracts.Channels {
		if !nc.Channel.Required {
			continue
		}
		if _, ok := params.ChannelBindings[nc.NamespacedKey]; !ok {
			return fmt.Errorf("required dependency channel '%s' not provided in channel_bindings", nc.NamespacedKey)
		}
	}

	// 主包 required_spatial_assets
	for _, sa := range manifest.RequiredSpatialAssets {
		if !sa.Required {
			continue
		}
		asset, ok := params.SpatialAssets[sa.Key]
		if !ok {
			return fmt.Errorf("required spatial asset '%s' not provided", sa.Key)
		}
		if len(asset.Points) < sa.MinPoints {
			return fmt.Errorf("spatial asset '%s' needs at least %d points, got %d", sa.Key, sa.MinPoints, len(asset.Points))
		}
	}

	// 依赖包 required_spatial_assets
	for _, nc := range depGraph.NamespacedContracts.SpatialAssets {
		if !nc.SpatialAsset.Required {
			continue
		}
		asset, ok := params.SpatialAssets[nc.NamespacedKey]
		if !ok {
			return fmt.Errorf("required dependency spatial asset '%s' not provided", nc.NamespacedKey)
		}
		if len(asset.Points) < nc.SpatialAsset.MinPoints {
			return fmt.Errorf("dependency spatial asset '%s' needs at least %d points, got %d",
				nc.NamespacedKey, nc.SpatialAsset.MinPoints, len(asset.Points))
		}
	}

	// 主包 required_models
	for _, m := range manifest.RequiredModels {
		modelID := resolveModelID(m, params.ModelBindings)
		rec, err := inst.store.GetModel(ctx, modelID)
		if err != nil || rec == nil {
			return fmt.Errorf("model '%s' (model_id=%s) not found: register the model or bind an existing one via model_bindings", m.Key, modelID)
		}
	}

	// 依赖包 required_models
	for _, nc := range depGraph.NamespacedContracts.Models {
		rec, err := inst.store.GetModel(ctx, nc.Model.ModelID)
		if err != nil || rec == nil {
			return fmt.Errorf("dependency model '%s' (model_id=%s) not found", nc.NamespacedKey, nc.Model.ModelID)
		}
	}

	return nil
}

// resolvePrimaryChannelV2 确定主通道 ID（主包优先，降级到依赖包）
func (inst *Instantiator) resolvePrimaryChannelV2(
	manifest *ManifestV2,
	depGraph *ResolvedDependencyGraph,
	params *InstantiationParams,
) string {
	// 主包主通道
	for _, ch := range manifest.RequiredChannels {
		if ch.IsPrimary {
			if cid, ok := params.ChannelBindings[ch.Key]; ok {
				return cid
			}
		}
	}
	// 依赖包主通道
	for _, nc := range depGraph.NamespacedContracts.Channels {
		if nc.Channel.IsPrimary {
			if cid, ok := params.ChannelBindings[nc.NamespacedKey]; ok {
				return cid
			}
		}
	}
	// 降级：按 key 排序取第一个通道，保证确定性
	keys := make([]string, 0, len(params.ChannelBindings))
	for k := range params.ChannelBindings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return params.ChannelBindings[keys[0]]
	}
	return ""
}

// buildChannelBindingsV2 构建 ChannelBindings（主包 + 依赖包）
func (inst *Instantiator) buildChannelBindingsV2(
	manifest *ManifestV2,
	depGraph *ResolvedDependencyGraph,
	params *InstantiationParams,
) []model.ChannelBinding {
	result := make([]model.ChannelBinding, 0)

	profile := ""
	if manifest.Profile != "" {
		profile = manifest.Profile
	}

	// 主包
	for _, ch := range manifest.RequiredChannels {
		channelID, ok := params.ChannelBindings[ch.Key]
		if !ok {
			continue
		}
		result = append(result, model.ChannelBinding{
			ChannelID: channelID,
			Profile:   profile,
			IsPrimary: ch.IsPrimary,
		})
	}

	// 依赖包
	for _, nc := range depGraph.NamespacedContracts.Channels {
		channelID, ok := params.ChannelBindings[nc.NamespacedKey]
		if !ok {
			continue
		}
		result = append(result, model.ChannelBinding{
			ChannelID: channelID,
			Profile:   profile,
			IsPrimary: nc.Channel.IsPrimary,
		})
	}

	return result
}
