package scenario

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (r *ChannelRuntime) GetPipelineRuntimeStatus() map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()

	taskPipelines := make([]map[string]any, 0)
	for taskType, tp := range r.TaskPipelines {
		tp.mu.RLock()
		taskPipelines = append(taskPipelines, map[string]any{
			"task_type": taskType,
			"state":     tp.Status,
			"model_key": tp.ModelKey,
			"mode":      string(tp.Mode),
			"paused":    tp.paused,
			"last_used": tp.LastUsedAt.Format(time.RFC3339),
			"fps":       tp.GetFPS(),
		})
		tp.mu.RUnlock()
	}

	attachedScenarios := make([]string, 0, len(r.AttachedScenarios))
	for id := range r.AttachedScenarios {
		attachedScenarios = append(attachedScenarios, id)
	}

	return map[string]any{
		"channel_id":         r.ChannelID,
		"state":              r.State,
		"mode":               r.Mode,
		"health":             r.Health,
		"previous_mode":      r.prevMode,
		"attached_scenarios": attachedScenarios,
		"task_pipelines":     taskPipelines,
		"overlay_cache_size": r.OverlayCache.Size(),
	}
}

// UpdatePipelineFromReload replaces the shared ChannelPipeline pointer across all task pipelines.
// Note: All TaskPipelines within a ChannelRuntime share the same *pipeline.ChannelPipeline instance;
// updating it here atomically re-points every pipeline to the new object, so no pipeline retains
// a stale reference after reload.
func (r *ChannelRuntime) UpdatePipelineFromReload(p *pipeline.ChannelPipeline) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.State != RuntimeStateRunning {
		return
	}

	for taskType, tp := range r.TaskPipelines {
		tp.mu.Lock()
		if tp.Pipeline != nil {
			tp.Pipeline = p
		}
		tp.mu.Unlock()
		r.log.Infow("task pipeline reloaded", "channelID", r.ChannelID, "taskType", taskType)
	}

	r.initDisplayBuffer(p)
	r.log.Infow("pipeline reloaded from API", "channelID", r.ChannelID)
}

// GetDisplayMode returns the effective display mode for this channel.
func (r *ChannelRuntime) GetDisplayMode() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.DisplayMode == "" {
		return "always"
	}
	return r.DisplayMode
}

func (r *ChannelRuntime) SetDisplayMode(mode string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.DisplayMode = mode
}

func (r *ChannelRuntime) GetTaskPipeline(taskType string) *TaskPipeline {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.TaskPipelines[taskType]
}

func (r *ChannelRuntime) GetDetectPipeline() *pipeline.ChannelPipeline {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if tp, ok := r.TaskPipelines["detect"]; ok {
		return tp.Pipeline
	}
	return nil
}

func (r *ChannelRuntime) GetMode() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.Mode
}

func (r *ChannelRuntime) GetCurrentFrame() image.Image {
	r.rawFrameMu.RLock()
	defer r.rawFrameMu.RUnlock()
	return r.rawFrame
}

func (r *ChannelRuntime) GetState() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.State
}

// scenarioConfig 辅助方法：从 cfg 读取 Scenario 配置，提供默认值
func (r *ChannelRuntime) idleTimeout() time.Duration {
	ms := defaultIdleTimeoutMs
	if r.cfg != nil && r.cfg.Scenario.IdleTimeoutMs > 0 {
		ms = r.cfg.Scenario.IdleTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (r *ChannelRuntime) cleanupInterval() time.Duration {
	ms := defaultCleanupIntervalMs
	if r.cfg != nil && r.cfg.Scenario.CleanupIntervalMs > 0 {
		ms = r.cfg.Scenario.CleanupIntervalMs
	}
	return time.Duration(ms) * time.Millisecond
}

func (r *ChannelRuntime) GetHealth() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.Health
}

func (r *ChannelRuntime) GetAttachedScenarioCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.AttachedScenarios)
}

func (r *ChannelRuntime) SetResolvedConfig(cfg config.ResolvedChannelConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resolvedCfg = cfg
}

func (r *ChannelRuntime) UpdateOverlayPredictor(p *pipeline.ChannelPipeline) {
	if r.webrtcEp == nil || p == nil {
		return
	}
	displayBuf := r.webrtcEp.GetDisplayBuffer(r.ChannelID)
	if displayBuf != nil {
		predictorCfg := stages.DefaultPredictionConfig()
		predictor := stages.NewTrackerOverlayPredictor(p, predictorCfg)
		displayBuf.SetOverlayPredictor(predictor)
	}
}

// GetROIRegions 返回通道当前所有 ROI 区域（从 detect pipeline 的 ROIManager 读取）。
func (r *ChannelRuntime) GetROIRegions() []*types.ROI {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()
	if detectTP != nil && detectTP.Pipeline != nil {
		return detectTP.Pipeline.GetROIManager().GetAllRegions()
	}
	return nil
}

// GetROILines 返回通道当前所有标线（以 channel.LineFormatData 表示）。
func (r *ChannelRuntime) GetROILines() []channel.LineFormatData {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()
	if detectTP != nil && detectTP.Pipeline != nil {
		lines := detectTP.Pipeline.GetROIManager().GetAllLines()
		result := make([]channel.LineFormatData, len(lines))
		for i, l := range lines {
			result[i] = channel.LineFormatData{
				ID: l.ID, Name: l.Name,
				X1: l.X1, Y1: l.Y1,
				X2: l.X2, Y2: l.Y2,
			}
		}
		return result
	}
	return nil
}

// SetROIPolygons 批量设置通道 ROI 多边形（绕过 AttachGroup，直接设置 ROIManager）。
func (r *ChannelRuntime) SetROIPolygons(polygons []types.ROIPolygonData) {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()
	if detectTP != nil && detectTP.Pipeline != nil {
		detectTP.Pipeline.GetROIManager().SetPolygons(polygons)
	}
}

// ClearROIPolygons 清除通道所有 ROI 区域和标线。
func (r *ChannelRuntime) ClearROIPolygons() {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()
	if detectTP != nil && detectTP.Pipeline != nil {
		detectTP.Pipeline.GetROIManager().Clear()
	}
}

// SetROILines 批量设置通道标线。
func (r *ChannelRuntime) SetROILines(lines []types.LineData) {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()
	if detectTP != nil && detectTP.Pipeline != nil {
		detectTP.Pipeline.GetROIManager().SetLines(lines)
	}
}

func (r *ChannelRuntime) InjectSpatialAssets(assets []pipeline.SpatialAssetDef) {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()

	if detectTP != nil && detectTP.Pipeline != nil {
		detectTP.Pipeline.GetROIManager().LoadFromSpatialAssets(assets)
	}
}

func (r *ChannelRuntime) InjectDSLRules(rules []*dsl.DSLRuleDef) {
	r.mu.RLock()
	detectTP := r.TaskPipelines["detect"]
	r.mu.RUnlock()

	if detectTP != nil && detectTP.Pipeline != nil {
		for _, def := range rules {
			dslRule, err := dsl.NewDSLRule(def, detectTP.Pipeline.GetROIManager())
			if err != nil {
				logger.Errorw("failed to create DSL rule", "ruleID", def.ID, "error", err)
				continue
			}
			adapter := pipeline.NewDSLRuleAdapter(dslRule, detectTP.Pipeline.GetROIManager())
			detectTP.Pipeline.GetRuleEngine().AddGlobalRule(adapter)
		}
	}
}
