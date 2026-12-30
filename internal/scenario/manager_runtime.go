package scenario

import (
	"context"
	"fmt"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (m *Manager) EnsureChannelRuntime(channelID string) *ChannelRuntime {
	m.rtMu.Lock()
	defer m.rtMu.Unlock()

	if rt, exists := m.runtimes[channelID]; exists {
		return rt
	}

	ch, exists := m.channelMgr.GetChannel(channelID)
	if !exists {
		return nil
	}

	resolved := config.ResolveChannelProfile(&m.cfg.Channel, &m.cfg.Outputs, m.cfg.Pipeline, nil)

	rt := NewChannelRuntime(
		channelID,
		ch,
		m.inferenceSvc,
		m.depthProvider,
		m.webrtcEp,
		m.bridge,
		m.eventBus,
		m.stateStore,
		m.timelineStore,
		m.cfg,
		resolved,
	)
	rt.SetNotifier(m.notifier)

	m.runtimes[channelID] = rt
	return rt
}

func (m *Manager) GetChannelRuntime(channelID string) *ChannelRuntime {
	m.rtMu.RLock()
	defer m.rtMu.RUnlock()
	return m.runtimes[channelID]
}

func (m *Manager) RemoveChannelRuntime(channelID string) {
	m.rtMu.Lock()
	if rt, exists := m.runtimes[channelID]; exists {
		rt.Stop()
		delete(m.runtimes, channelID)
	}
	m.rtMu.Unlock()

	// 清理 ChannelStateStore 中的检测状态缓存
	if m.stateStore != nil {
		m.stateStore.RemoveChannel(channelID)
	}
}

func (m *Manager) CleanupAllIdleTaskPipelines() {
	m.rtMu.RLock()
	runtimes := make([]*ChannelRuntime, 0, len(m.runtimes))
	for _, rt := range m.runtimes {
		runtimes = append(runtimes, rt)
	}
	m.rtMu.RUnlock()

	for _, rt := range runtimes {
		rt.CleanupIdleTaskPipelines()
	}
}

// ============================================================
// RuntimeManager 接口适配：channel.Service 通过 RuntimeManager 接口
// 与 scenario.Manager 协作，避免包间循环依赖（channel ↔ scenario）。
// 以下方法是对 scenario.Manager + ChannelRuntime 已有能力的包装。
// ============================================================

func (m *Manager) EnsureRuntime(ctx context.Context, channelID string, resolvedCfg *config.ResolvedChannelConfig) error {
	rt := m.EnsureChannelRuntime(channelID)
	if rt == nil {
		return fmt.Errorf("channel %s not found, cannot ensure runtime", channelID)
	}
	if resolvedCfg != nil {
		rt.SetResolvedConfig(*resolvedCfg)
	}
	if rt.GetState() != RuntimeStateRunning {
		return rt.Start()
	}
	return nil
}

func (m *Manager) StopRuntime(ctx context.Context, channelID string) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.Stop()
	}
}

func (m *Manager) RemoveRuntime(channelID string) {
	m.RemoveChannelRuntime(channelID)
}

func (m *Manager) SetDisplayMode(channelID, mode string) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.SetDisplayMode(mode)
	}
}

func (m *Manager) GetPipelineRuntimeStatus(channelID string) map[string]any {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		return rt.GetPipelineRuntimeStatus()
	}
	return nil
}

func (m *Manager) InjectSpatialAssets(channelID string, assets []pipeline.SpatialAssetDef) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.InjectSpatialAssets(assets)
	}
}

func (m *Manager) GetRuntimeState(channelID string) string {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		return rt.GetState()
	}
	return ""
}

func (m *Manager) GetROIRegions(channelID string) []*types.ROI {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		return rt.GetROIRegions()
	}
	return nil
}

func (m *Manager) GetROILines(channelID string) []channel.LineFormatData {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		return rt.GetROILines()
	}
	return nil
}

func (m *Manager) SetROIPolygons(channelID string, polygons []types.ROIPolygonData) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.SetROIPolygons(polygons)
	}
}

func (m *Manager) ClearROIPolygons(channelID string) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.ClearROIPolygons()
	}
}

func (m *Manager) SetROILines(channelID string, lines []types.LineData) {
	rt := m.GetChannelRuntime(channelID)
	if rt != nil {
		rt.SetROILines(lines)
	}
}
