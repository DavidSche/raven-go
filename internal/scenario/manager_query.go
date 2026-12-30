package scenario

import (
	"context"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

func (m *Manager) GetScenarioStatus(ctx context.Context, id string) (map[string]any, error) {
	sc, err := m.store.GetScenario(ctx, id)
	if err != nil {
		return nil, err
	}

	bindings := m.getChannelBindings(sc)
	channels := make([]map[string]any, 0, len(bindings))
	deployedChannels := make([]string, 0, len(bindings))

	for _, binding := range bindings {
		ch, exists := m.channelMgr.GetChannel(binding.ChannelID)
		channelState := "unknown"
		channelHealth := "unknown"
		if exists {
			channelState = string(ch.GetState())
			channelHealth = string(ch.GetHealth())
		} else if m.store != nil {
			// 内存找不到时回退查数据库，获取通道真实状态
			if rec, err := m.store.GetChannel(ctx, binding.ChannelID); err == nil && rec != nil {
				channelState = rec.Status
				channelHealth = "disconnected"
			}
		}

		chInfo := map[string]any{
			"channel_id": binding.ChannelID,
			"state":      channelState,
			"health":     channelHealth,
			"is_primary": binding.IsPrimary,
			"profile":    binding.Profile,
			"model_key":  binding.ModelKey,
		}
		if binding.PipelineOverride != nil {
			chInfo["pipeline_override"] = binding.PipelineOverride
		}
		channels = append(channels, chInfo)

		rt := m.GetChannelRuntime(binding.ChannelID)
		if rt != nil {
			rt.mu.RLock()
			if _, attached := rt.AttachedScenarios[id]; attached {
				deployedChannels = append(deployedChannels, binding.ChannelID)
			}
			rt.mu.RUnlock()
		}
	}

	globalRuleCount := countGlobalRules(sc.Rules)
	channelRuleCount := len(sc.Rules) - globalRuleCount
	activeRules := 0
	if sc.Status == string(ScenarioStatusActive) {
		activeRules = len(sc.Rules)
	}

	scenarioHealth := "healthy"
	healthyCount := 0
	stoppedCount := 0
	totalChannels := len(channels)
	for _, chInfo := range channels {
		chHealth, _ := chInfo["health"].(string)
		chState, _ := chInfo["state"].(string)
		switch {
		case chState == "stopped" || chState == "failed":
			stoppedCount++
		case chHealth == "disconnected" || chHealth == "starving":
			if scenarioHealth == "healthy" {
				scenarioHealth = "input_lost"
			}
		case chHealth == "degraded" || chHealth == "reconnecting":
			if scenarioHealth == "healthy" {
				scenarioHealth = "degraded"
			}
			healthyCount++
		default:
			healthyCount++
		}
	}
	if stoppedCount > 0 && stoppedCount == totalChannels {
		scenarioHealth = "unavailable"
	} else if stoppedCount > 0 && healthyCount > 0 {
		scenarioHealth = "partial"
	} else if totalChannels > 1 && scenarioHealth == "degraded" && healthyCount > 0 {
		scenarioHealth = "partial"
	}

	return map[string]any{
		"id":                 sc.ID,
		"name":               sc.Name,
		"status":             sc.Status,
		"health":             scenarioHealth,
		"channels":           channels,
		"deployed_channels":  deployedChannels,
		"active_rules":       activeRules,
		"active_assets":      len(sc.SpatialAssets),
		"roi_count":          len(sc.SpatialAssets),
		"rule_count":         len(sc.Rules),
		"global_rule_count":  globalRuleCount,
		"channel_rule_count": channelRuleCount,
		"action_count":       len(sc.Actions),
		"pipeline":           m.getEffectivePipeline(sc),
		"channel_bindings":   sc.ChannelBindings,
		"runtime":            m.getRuntimeStatusForScenario(sc.ID, bindings),
	}, nil
}

func (m *Manager) getRuntimeStatusForScenario(scenarioID string, bindings []model.ChannelBinding) map[string]any {
	runtimeInfos := make(map[string]any)
	for _, binding := range bindings {
		rt := m.GetChannelRuntime(binding.ChannelID)
		if rt == nil {
			continue
		}
		rt.mu.RLock()
		taskPipelines := make([]map[string]any, 0)
		for taskType, tp := range rt.TaskPipelines {
			tp.mu.RLock()
			taskPipelines = append(taskPipelines, map[string]any{
				"task_type": taskType,
				"state":     tp.Status,
				"model_key": tp.ModelKey,
				"mode":      string(tp.Mode),
				"last_used": tp.LastUsedAt.Format(time.RFC3339),
				"fps":       tp.GetFPS(),
			})
			tp.mu.RUnlock()
		}
		attachedScenarios := make([]string, 0, len(rt.AttachedScenarios))
		for id := range rt.AttachedScenarios {
			attachedScenarios = append(attachedScenarios, id)
		}
		runtimeInfos[binding.ChannelID] = map[string]any{
			"state":              rt.State,
			"health":             rt.Health,
			"mode":               rt.Mode,
			"attached_scenarios": attachedScenarios,
			"task_pipelines":     taskPipelines,
			"overlay_cache_size": rt.OverlayCache.Size(),
		}
		rt.mu.RUnlock()
	}
	return runtimeInfos
}

func (m *Manager) GetRunningRuntimeCount() int {
	m.rtMu.RLock()
	defer m.rtMu.RUnlock()

	count := 0
	for _, rt := range m.runtimes {
		if rt.GetState() == RuntimeStateRunning {
			count++
		}
	}
	return count
}

func (m *Manager) GetRunningRuntimeChannelIDs() []string {
	m.rtMu.RLock()
	defer m.rtMu.RUnlock()

	result := make([]string, 0, len(m.runtimes))
	for channelID, rt := range m.runtimes {
		if rt.GetState() == RuntimeStateRunning {
			result = append(result, channelID)
		}
	}
	return result
}

func (m *Manager) GetStore() store.Store {
	return m.store
}

func (m *Manager) GetChannelStateStore() *ChannelStateStore {
	return m.stateStore
}

func (m *Manager) GetFrameTimelineStore() *engine.FrameTimelineStore {
	return m.timelineStore
}

func (m *Manager) GetRuleEngine() *ScenarioRuleEngine {
	return m.ruleEngine
}

func (m *Manager) GetPipeline(channelID string) *pipeline.ChannelPipeline {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		return rt.GetDetectPipeline()
	}
	return nil
}

func (m *Manager) GetScenarioIDForChannel(channelID string) string {
	rt := m.GetChannelRuntime(channelID)
	if rt == nil {
		return ""
	}
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	for id := range rt.AttachedScenarios {
		return id
	}
	return ""
}

func (m *Manager) GetTotalInferenceFPS() float64 {
	m.rtMu.RLock()
	defer m.rtMu.RUnlock()

	var total float64
	for _, rt := range m.runtimes {
		if rt.GetState() == RuntimeStateRunning {
			if p := rt.GetDetectPipeline(); p != nil {
				total += p.GetInferenceFPS()
			}
		}
	}
	return total
}
