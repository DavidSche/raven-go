package scenario

import (
	"context"
	"fmt"
	"strings"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/store/model"
)

func (m *Manager) DeployScenario(ctx context.Context, id string) error {
	m.deployMu.Lock()
	defer m.deployMu.Unlock()

	sc, err := m.store.GetScenario(ctx, id)
	if err != nil {
		return fmt.Errorf("get scenario: %w", err)
	}

	isAlreadyActive := sc.Status == string(ScenarioStatusActive)

	if !isAlreadyActive {
		// Validate that the scenario is ready for deployment
		if err := m.validateScenarioForDeploy(ctx, sc); err != nil {
			return fmt.Errorf("deployment validation failed: %w", err)
		}

		bindings := m.getChannelBindings(sc)
		if len(bindings) == 0 {
			return fmt.Errorf("scenario %s has no channels", id)
		}

		previousStatus := sc.Status
		sc.Status = string(ScenarioStatusActive)
		if err := m.store.UpdateScenario(ctx, sc); err != nil {
			return fmt.Errorf("update scenario %s status to active: %w", id, err)
		}

		// attach-first 模式：先 attach 新通道，不先 detach，确保失败时原绑定不丢失
		var deployedChannels []string
		spatialAssets := m.buildSpatialAssets(sc)
		bindingSet := make(map[string]bool, len(bindings))

		for _, binding := range bindings {
			bindingSet[binding.ChannelID] = true
			dslRules := m.buildDSLRulesForChannel(sc, binding.ChannelID)
			if err := m.attachScenarioToChannel(ctx, sc, binding, spatialAssets, dslRules); err != nil {
				m.log.Errorw("failed to attach scenario to channel",
					"scenarioID", id, "channelID", binding.ChannelID, "error", err)
				// 回滚已部署通道
				for _, prevCh := range deployedChannels {
					if rt := m.GetChannelRuntime(prevCh); rt != nil {
						rt.DetachScenario(id)
						// v2.1：回滚 detach 后重算该通道下行白名单（清除残留 keys）
						m.reconcileVideoForwardKeys(context.Background(), prevCh)
					}
				}
				// 回滚状态（原通道绑定因未 detach 而保留）
				sc.Status = previousStatus
				if rbErr := m.store.UpdateScenario(ctx, sc); rbErr != nil {
					m.log.Errorw("failed to rollback scenario status", "scenarioID", id, "error", rbErr)
				}
				if m.notifier != nil {
					m.notifier.ScenarioStartFailed(id, fmt.Sprintf("场景 %s 部署失败: %v", id, err), map[string]any{"error": err.Error()})
				}
				return fmt.Errorf("scenario %s deploy failed: %w", id, err)
			}
			deployedChannels = append(deployedChannels, binding.ChannelID)
		}

		// attach 全部成功后，detach 不在新绑定中的旧通道
		m.detachScenarioFromUnboundChannels(id, bindingSet)

		m.log.Infow("scenario deployed", "scenarioID", id, "channels", len(deployedChannels))
	} else {
		// 已 active 的场景：跳过校验和状态更新，只重新附加规则到 Runtime
		// 服务重启后 RuleEngine 是全新的，需要重新调用 AttachGroup
		m.log.Infow("scenario already active, re-attaching to runtimes", "scenarioID", id)
		bindings := m.getChannelBindings(sc)
		if len(bindings) == 0 {
			return nil
		}
		spatialAssets := m.buildSpatialAssets(sc)
		bindingSet := make(map[string]bool, len(bindings))
		for _, binding := range bindings {
			bindingSet[binding.ChannelID] = true
			dslRules := m.buildDSLRulesForChannel(sc, binding.ChannelID)
			rt := m.GetChannelRuntime(binding.ChannelID)
			if rt == nil {
				continue
			}
			taskTypesWithMode := m.extractTaskTypes(sc, binding)
			taskTypes := make([]string, 0, len(taskTypesWithMode))
			taskModes := make(map[string]string)
			for _, ttm := range taskTypesWithMode {
				taskTypes = append(taskTypes, ttm.TaskType)
				if ttm.Mode != "" {
					taskModes[ttm.TaskType] = ttm.Mode
				}
			}
			rt.AttachScenario(sc.ID, taskTypes, taskModes, spatialAssets, dslRules, binding.Display, m.resolveConfig(sc, binding))
			// v2.1：已激活场景重挂载（服务重启路径）同样需要重算下行白名单
			m.reconcileVideoForwardKeys(ctx, binding.ChannelID)
		}
		m.detachScenarioFromUnboundChannels(id, bindingSet)
	}

	if m.ruleEngine != nil {
		m.ruleEngine.LoadRulesFromScenario(sc)
	}

	return nil
}

func (m *Manager) StopScenario(ctx context.Context, id string) error {
	m.deployMu.Lock()
	defer m.deployMu.Unlock()

	sc, err := m.store.GetScenario(ctx, id)
	if err != nil {
		return fmt.Errorf("get scenario: %w", err)
	}

	// 幂等守卫：非 active 状态无需停止
	if sc.Status != string(ScenarioStatusActive) {
		return nil
	}

	m.detachScenarioFromAllChannels(id)

	if m.ruleEngine != nil {
		m.ruleEngine.ClearRulesForScenario(id)
	}

	sc.Status = string(ScenarioStatusPaused)
	if err := m.store.UpdateScenario(ctx, sc); err != nil {
		m.log.Errorw("failed to update scenario status to paused", "scenarioID", id, "error", err)
		return fmt.Errorf("update scenario %s status to paused: %w", id, err)
	}

	m.log.Infow("scenario stopped", "scenarioID", id)
	return nil
}

func (m *Manager) attachScenarioToChannel(ctx context.Context, sc *model.Scenario, binding model.ChannelBinding, spatialAssets []pipeline.SpatialAssetDef, dslRules []*dsl.DSLRuleDef) error {
	ch, exists := m.channelMgr.GetChannel(binding.ChannelID)
	if !exists {
		var source string
		if rec, err := m.store.GetChannel(ctx, binding.ChannelID); err == nil {
			source = rec.Source
		}
		newCh, err := m.channelMgr.CreateChannel(binding.ChannelID, source)
		if err != nil {
			return fmt.Errorf("create channel %s: %w", binding.ChannelID, err)
		}
		ch = newCh
	}

	resolved := m.resolveConfig(sc, binding)

	rt := m.EnsureChannelRuntime(binding.ChannelID)
	if rt == nil {
		return fmt.Errorf("cannot ensure channel runtime for %s", binding.ChannelID)
	}

	if rt.GetState() != RuntimeStateRunning {
		rt.SetResolvedConfig(resolved)
		if err := rt.Start(); err != nil {
			if m.notifier != nil {
				m.notifier.ScenarioStartFailed(sc.ID, fmt.Sprintf("通道运行时 %s 启动失败: %v", binding.ChannelID, err), map[string]any{"channelID": binding.ChannelID, "error": err.Error()})
			}
			return fmt.Errorf("start channel runtime %s: %w", binding.ChannelID, err)
		}
	}

	taskTypesWithMode := m.extractTaskTypes(sc, binding)
	taskTypes := make([]string, 0, len(taskTypesWithMode))
	taskModes := make(map[string]string)
	for _, ttm := range taskTypesWithMode {
		taskTypes = append(taskTypes, ttm.TaskType)
		if ttm.Mode != "" {
			taskModes[ttm.TaskType] = ttm.Mode
		}
	}
	rt.AttachScenario(sc.ID, taskTypes, taskModes, spatialAssets, dslRules, binding.Display, resolved)

	// v2.1：场景 attach 后重算结构化数据下行白名单（manifest.ui.video data_key）
	m.reconcileVideoForwardKeys(ctx, binding.ChannelID)

	if ch.GetState() != channel.ChannelStateRunning {
		if err := ch.Start(); err != nil {
			m.log.Errorw("failed to start channel", "channelID", binding.ChannelID, "error", err)
			rt.DetachScenario(sc.ID)
			// v2.1：attach 失败回滚后重算下行白名单（清除残留 keys）
			m.reconcileVideoForwardKeys(ctx, binding.ChannelID)
			return fmt.Errorf("start channel %s: %w", binding.ChannelID, err)
		}
	}

	if m.store != nil {
		w, h := ch.GetResolution()
		if pErr := m.store.PatchChannelStatus(ctx, binding.ChannelID, string(channel.PersistStatusRunning)); pErr != nil {
			m.log.Warnw("failed to patch channel status", "channelID", binding.ChannelID, "error", pErr)
		}
		if w > 0 && h > 0 {
			if rErr := m.store.PatchChannelResolution(ctx, binding.ChannelID, w, h); rErr != nil {
				m.log.Warnw("failed to patch channel resolution", "channelID", binding.ChannelID, "error", rErr)
			}
		}
	}

	m.log.Infow("scenario attached to channel",
		"scenarioID", sc.ID, "channelID", binding.ChannelID,
		"roiCount", len(spatialAssets), "ruleCount", len(dslRules))

	return nil
}

func (m *Manager) detachScenarioFromAllChannels(scenarioID string) {
	m.rtMu.RLock()
	runtimes := make([]*ChannelRuntime, 0, len(m.runtimes))
	for _, rt := range m.runtimes {
		runtimes = append(runtimes, rt)
	}
	m.rtMu.RUnlock()

	for _, rt := range runtimes {
		rt.mu.RLock()
		_, attached := rt.AttachedScenarios[scenarioID]
		rt.mu.RUnlock()
		if attached {
			rt.DetachScenario(scenarioID)
			// v2.1：detach 后重算该通道下行白名单（可能仍有其他场景 attach）
			m.reconcileVideoForwardKeys(context.Background(), rt.ChannelID)
		}
	}
}

// detachScenarioFromUnboundChannels 从不在 boundChannels 集合中的 runtime 上解绑 scenario。
// 用于 DeployScenario 的 attach-first 模式：attach 新通道后，清理旧通道。
func (m *Manager) detachScenarioFromUnboundChannels(scenarioID string, boundChannels map[string]bool) {
	m.rtMu.RLock()
	runtimes := make([]*ChannelRuntime, 0, len(m.runtimes))
	for _, rt := range m.runtimes {
		runtimes = append(runtimes, rt)
	}
	m.rtMu.RUnlock()

	for _, rt := range runtimes {
		if boundChannels[rt.ChannelID] {
			continue
		}
		rt.mu.RLock()
		_, attached := rt.AttachedScenarios[scenarioID]
		rt.mu.RUnlock()
		if attached {
			rt.DetachScenario(scenarioID)
			// v2.1：detach 后重算该通道下行白名单
			m.reconcileVideoForwardKeys(context.Background(), rt.ChannelID)
		}
	}
}

func (m *Manager) buildSpatialAssets(sc *model.Scenario) []pipeline.SpatialAssetDef {
	result := make([]pipeline.SpatialAssetDef, 0, len(sc.SpatialAssets))
	for _, asset := range sc.SpatialAssets {
		if asset == nil {
			continue
		}
		points := make([]pipeline.SpatialAssetPoint, 0, len(asset.Points))
		for _, pt := range asset.Points {
			points = append(points, pipeline.SpatialAssetPoint{X: pt.X, Y: pt.Y})
		}
		result = append(result, pipeline.SpatialAssetDef{
			ID:       asset.ID,
			Name:     asset.Name,
			Type:     asset.Type,
			Points:   points,
			Metadata: asset.Metadata,
		})
	}
	return result
}

func (m *Manager) resolveConfig(sc *model.Scenario, binding model.ChannelBinding) config.ResolvedChannelConfig {
	var profile *config.ChannelProfile
	if binding.Profile != "" {
		if rec, err := m.store.GetProfile(context.Background(), binding.Profile); err == nil && rec != nil {
			cp := config.ChannelProfile{
				Description: rec.Description,
				ModelKey:    rec.ModelKey,
				TargetFPS:   rec.TargetFPS,
				DSLRules:    rec.DSLRules,
				Graph:       rec.Graph,
			}
			if rec.Pipeline != nil {
				cp.Pipeline = &config.PipelineConfig{
					Stages: make([]config.StageConfig, len(rec.Pipeline.Stages)),
				}
				for i, s := range rec.Pipeline.Stages {
					cp.Pipeline.Stages[i] = config.StageConfig{
						Name:       s.Name,
						Enabled:    s.Enabled,
						Params:     s.Params,
						ChannelRef: s.ChannelRef,
						ModelKey:   s.ModelKey,
						Mode:       s.Mode,
					}
				}
			}
			profile = &cp
		}
	}
	resolved := config.ResolveChannelProfile(&m.cfg.Channel, &m.cfg.Outputs, m.cfg.Pipeline, profile)

	effectivePipeline := m.getEffectivePipeline(sc)
	if binding.PipelineOverride != nil && len(binding.PipelineOverride.Stages) > 0 {
		effectivePipeline = binding.PipelineOverride
	}

	if effectivePipeline != nil && len(effectivePipeline.Stages) > 0 {
		pipelineCfg := &config.PipelineConfig{Stages: make([]config.StageConfig, len(effectivePipeline.Stages))}
		for i, s := range effectivePipeline.Stages {
			pipelineCfg.Stages[i] = config.StageConfig{
				Name:       s.Name,
				Enabled:    s.Enabled,
				Params:     s.Params,
				ChannelRef: s.ChannelRef,
				ModelKey:   s.ModelKey,
			}
		}
		resolved.Pipeline = pipelineCfg
	}

	if resolved.ModelKey == "" && effectivePipeline != nil {
		for _, s := range effectivePipeline.Stages {
			if s.Name == "inferencer" && s.ModelKey != "" {
				resolved.ModelKey = s.ModelKey
				break
			}
		}
	}

	if binding.ModelKey != "" {
		resolved.ModelKey = binding.ModelKey
	}

	if binding.ChannelID != "" && resolved.Pipeline != nil {
		for i, s := range resolved.Pipeline.Stages {
			if s.Name == "decoder" {
				resolved.Pipeline.Stages[i].ChannelRef = binding.ChannelID
				break
			}
		}
	}

	return resolved
}

type taskTypeWithMode struct {
	TaskType string
	Mode     string
}

func (m *Manager) extractTaskTypes(sc *model.Scenario, binding model.ChannelBinding) []taskTypeWithMode {
	taskTypes := []taskTypeWithMode{{TaskType: "detect", Mode: "frame"}}

	effectivePipeline := m.getEffectivePipeline(sc)
	if binding.PipelineOverride != nil && len(binding.PipelineOverride.Stages) > 0 {
		effectivePipeline = binding.PipelineOverride
	}

	if effectivePipeline != nil {
		seen := map[string]bool{"detect": true}
		taskTypes = taskTypes[:0]
		for _, stage := range effectivePipeline.Stages {
			if stage.Name == "inferencer" && stage.Enabled {
				taskType := "detect"
				if stage.ModelKey != "" {
					taskType = stage.ModelKey
				}
				if !seen[taskType] {
					seen[taskType] = true
					mode := stage.Mode
					if mode == "" {
						mode = "frame"
					}
					taskTypes = append(taskTypes, taskTypeWithMode{TaskType: taskType, Mode: mode})
				}
			}
		}
		if len(taskTypes) == 0 {
			taskTypes = []taskTypeWithMode{{TaskType: "detect", Mode: "frame"}}
		}
	}

	if binding.ModelKey != "" && binding.ModelKey != "detect" {
		found := false
		for _, t := range taskTypes {
			if t.TaskType == binding.ModelKey {
				found = true
				break
			}
		}
		if !found {
			taskTypes = append(taskTypes, taskTypeWithMode{TaskType: binding.ModelKey, Mode: ""})
		}
	}

	return taskTypes
}

// validateScenarioForDeploy performs comprehensive pre-deployment validation.
// Checks: channel bindings, model availability, spatial assets, rules.
func (m *Manager) validateScenarioForDeploy(ctx context.Context, sc *model.Scenario) error {
	var errors []string

	// 1. Validate channel bindings
	bindings := sc.ChannelBindings
	if len(bindings) == 0 {
		errors = append(errors, "场景未绑定任何通道，请先绑定至少一个摄像头通道")
	} else {
		for _, binding := range bindings {
			if binding.ChannelID == "" {
				errors = append(errors, "存在空的通道绑定，请检查通道配置")
				continue
			}
			// Check channel record exists
			ch, err := m.store.GetChannel(ctx, binding.ChannelID)
			if err != nil || ch == nil {
				errors = append(errors, fmt.Sprintf("通道[%s] 不存在，请先创建该通道", binding.ChannelID))
			} else if ch.Source == "" {
				errors = append(errors, fmt.Sprintf("通道[%s] 未配置视频源", binding.ChannelID))
			}
		}
	}

	// 2. Validate model keys are registered and enabled
	modelKeys := m.collectScenarioModelKeys(sc)
	for _, key := range modelKeys {
		record, err := m.store.GetModel(ctx, key)
		if err != nil || record == nil {
			errors = append(errors, fmt.Sprintf("模型[%s] 未注册，请先在模型管理中添加该模型", key))
		} else if !record.Enabled {
			errors = append(errors, fmt.Sprintf("模型[%s] 已注册但未启用，请先启用该模型", key))
		}
	}

	// 3. Validate that each channel binding has a resolvable model key
	for _, binding := range bindings {
		if binding.ChannelID == "" {
			continue
		}
		modelKey := binding.ModelKey
		if modelKey == "" && binding.Profile != "" {
			if profileRec, pErr := m.store.GetProfile(ctx, binding.Profile); pErr == nil && profileRec != nil {
				modelKey = profileRec.ModelKey
			}
		}
		if modelKey == "" {
			modelKey = m.cfg.Channel.ModelKey
		}
		if modelKey == "" {
			errors = append(errors, fmt.Sprintf("通道[%s] 未配置推理模型，请在通道绑定或Profile中指定ModelKey", binding.ChannelID))
			continue
		}
		record, err := m.store.GetModel(ctx, modelKey)
		if err != nil || record == nil {
			errors = append(errors, fmt.Sprintf("通道[%s] 使用的模型[%s] 未注册，请先在模型管理中添加该模型", binding.ChannelID, modelKey))
		} else if !record.Enabled {
			errors = append(errors, fmt.Sprintf("通道[%s] 使用的模型[%s] 已注册但未启用，请先启用该模型", binding.ChannelID, modelKey))
		}
	}

	// 4. Validate rules reference valid spatial assets
	assetIDs := make(map[string]bool)
	for _, asset := range sc.SpatialAssets {
		assetIDs[asset.ID] = true
	}
	for _, rule := range sc.Rules {
		if !rule.Enabled {
			continue
		}
		for _, roiRef := range rule.Trigger.RoiRefs {
			if roiRef != "" && !assetIDs[roiRef] {
				errors = append(errors, fmt.Sprintf("规则[%s] 引用的ROI[%s] 不存在，请检查空间资产配置", rule.Name, roiRef))
			}
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("场景部署校验失败:\n%s", strings.Join(errors, "\n"))
	}
	return nil
}

// collectScenarioModelKeys extracts all unique model keys referenced by a scenario.
func (m *Manager) collectScenarioModelKeys(sc *model.Scenario) []string {
	seen := make(map[string]bool)
	var keys []string

	// From channel bindings
	for _, binding := range sc.ChannelBindings {
		if binding.ModelKey != "" && !seen[binding.ModelKey] {
			seen[binding.ModelKey] = true
			keys = append(keys, binding.ModelKey)
		}
	}

	// From pipeline stages
	effectivePipeline := m.getEffectivePipeline(sc)
	if effectivePipeline != nil {
		for _, stage := range effectivePipeline.Stages {
			if stage.Name == "inferencer" && stage.ModelKey != "" && !seen[stage.ModelKey] {
				seen[stage.ModelKey] = true
				keys = append(keys, stage.ModelKey)
			}
		}
	}

	// From default pipeline
	if sc.DefaultPipeline != nil {
		for _, stage := range sc.DefaultPipeline.Stages {
			if stage.Name == "inferencer" && stage.ModelKey != "" && !seen[stage.ModelKey] {
				seen[stage.ModelKey] = true
				keys = append(keys, stage.ModelKey)
			}
		}
	}

	return keys
}
