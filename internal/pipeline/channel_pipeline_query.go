package pipeline

import (
	"sync/atomic"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── Overlay Age 管理 ────────────────────────────────────────────────────
// M23: 从 channel_pipeline.go 拆出，降低单文件行数至 600 行阈值以下。

func (p *ChannelPipeline) SetOverlayAgeProvider(provider OverlayAgeProvider) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.overlayAgeProvider = provider
}

func (p *ChannelPipeline) SetTimelineStore(store *engine.FrameTimelineStore) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.timelineStore = store
}

func (p *ChannelPipeline) getOverlayMaxAge() time.Duration {
	p.mu.RLock()
	defer p.mu.RUnlock()

	baseAge := p.overlayMaxAge

	if p.overlayAgeProvider != nil {
		if age := p.overlayAgeProvider.GetOverlayMaxAge(); age > 0 {
			baseAge = age
		}
		if lagMs := p.overlayAgeProvider.GetInferenceLagMs(); lagMs > 0 {
			p.lastInferenceLagMs = lagMs
		}
	}

	if p.lastInferenceLagMs > 0 {
		lagDuration := time.Duration(p.lastInferenceLagMs) * time.Millisecond
		adjustedAge := baseAge + lagDuration
		if adjustedAge > 2*time.Second {
			adjustedAge = 2 * time.Second
		}
		return adjustedAge
	}

	return baseAge
}

// timelineStore access still uses mu (infrequent, called once per frame)
func (p *ChannelPipeline) getTimelineStore() *engine.FrameTimelineStore {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.timelineStore
}

// ─── Tracker / ROI / RuleEngine 查询 ─────────────────────────────────────

func (p *ChannelPipeline) GetTracker() pkgtracker.Tracker {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.Tracker
}

func (p *ChannelPipeline) GetDebuggableTracker() (pkgtracker.DebuggableTracker, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	dt, ok := p.Tracker.(pkgtracker.DebuggableTracker)
	return dt, ok
}

func (p *ChannelPipeline) GetROIManager() *ROIManager {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.ROIManager
}

func (p *ChannelPipeline) GetRuleEngine() core.RuleEvaluator {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.RuleEngine
}

// ─── Stage 查询 ──────────────────────────────────────────────────────────

func (p *ChannelPipeline) GetStageStatus() []map[string]any {
	p.mu.RLock()
	defer p.mu.RUnlock()
	result := make([]map[string]any, len(p.stages))
	for i, s := range p.stages {
		_, isDisabled := s.(*disabledStage)
		entry := map[string]any{
			"name":    s.Name(),
			"enabled": !isDisabled,
		}
		if p.ResolvedConfig.Pipeline != nil {
			for _, sc := range p.ResolvedConfig.Pipeline.Stages {
				if sc.Name == s.Name() && len(sc.Params) > 0 {
					entry["params"] = sc.Params
					break
				}
			}
		}
		result[i] = entry
	}
	return result
}

func (p *ChannelPipeline) GetStages() []core.PipelineStage {
	stages := p.stagesAtomic.Load().([]core.PipelineStage)
	result := make([]core.PipelineStage, len(stages))
	copy(result, stages)
	return result
}

func (p *ChannelPipeline) GetStageMetrics() map[string]core.StageMetrics {
	metrics := p.loadStageMetricsSnapshot()
	result := make(map[string]core.StageMetrics, len(metrics))
	for name, m := range metrics {
		result[name] = core.StageMetrics{
			ProcessCount: atomic.LoadUint64(&m.ProcessCount),
			ErrorCount:   atomic.LoadUint64(&m.ErrorCount),
			TotalTimeMs:  atomic.LoadUint64(&m.TotalTimeMs),
			LastTimeMs:   atomic.LoadUint64(&m.LastTimeMs),
		}
	}
	return result
}

// ─── Tracker 调试快照 ────────────────────────────────────────────────────

func (p *ChannelPipeline) GetTrackSnapshots() []*types.Track {
	p.mu.RLock()
	defer p.mu.RUnlock()

	dt, ok := p.Tracker.(pkgtracker.DebuggableTracker)
	if !ok {
		return nil
	}
	snapshot := dt.Snapshot()
	tracks := make([]*types.Track, 0, len(snapshot.Active))
	for _, ti := range snapshot.Active {
		tracks = append(tracks, &types.Track{
			ID:       ti.ID,
			ClassID:  ti.ClassID,
			Box:      ti.Box.ToImageRect(),
			VX:       ti.VX,
			VY:       ti.VY,
			Hits:     ti.ConsecutiveHits,
			LastSeen: ti.LastSeen,
			IsLive:   ti.State == pkgtracker.TrackTracked,
		})
	}
	return tracks
}

// ─── FPS 查询 ────────────────────────────────────────────────────────────

func (p *ChannelPipeline) GetVideoFPS() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.VideoFPSCounter.FPS()
}

func (p *ChannelPipeline) GetInferenceFPS() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.InferenceFPSCounter.FPS()
}
