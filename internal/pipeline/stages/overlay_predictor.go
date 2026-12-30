package stages

// overlay_predictor.go
// 基于 tracker 状态的预测框提供器

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// PredictionConfig 预测框配置
type PredictionConfig struct {
	Enabled          bool
	MaxPredictionAge time.Duration
	MaxFutureMs      time.Duration
	MaxBoxShiftPx    int
	MinTrackHits     int
}

// DefaultPredictionConfig 返回推荐的默认预测配置
func DefaultPredictionConfig() PredictionConfig {
	return PredictionConfig{
		Enabled:          true,
		MaxPredictionAge: 10 * time.Second,
		MaxFutureMs:      1 * time.Second,
		MaxBoxShiftPx:    72,
		MinTrackHits:     2,
	}
}

// TrackSnapshotProvider 轨迹快照提供接口
type TrackSnapshotProvider interface {
	GetTrackSnapshots() []*types.Track
}

// OverlayPredictor 预测框提供器接口
type OverlayPredictor interface {
	Predict(captureTime time.Time, frameBounds image.Rectangle) []*types.Detection
}

// TrackerOverlayPredictor 基于 tracker 速度向量的预测框实现
type TrackerOverlayPredictor struct {
	provider TrackSnapshotProvider
	cfg      PredictionConfig
}

// NewTrackerOverlayPredictor 创建预测器
func NewTrackerOverlayPredictor(provider TrackSnapshotProvider, cfg PredictionConfig) *TrackerOverlayPredictor {
	return &TrackerOverlayPredictor{
		provider: provider,
		cfg:      cfg,
	}
}

// Predict 将当前活跃轨迹外推到 captureTime 时刻
func (p *TrackerOverlayPredictor) Predict(captureTime time.Time, frameBounds image.Rectangle) []*types.Detection {
	if !p.cfg.Enabled || p.provider == nil {
		return nil
	}

	tracks := p.provider.GetTrackSnapshots()
	if len(tracks) == 0 {
		return nil
	}

	now := time.Now()
	result := make([]*types.Detection, 0, len(tracks))

	for _, track := range tracks {
		if !track.IsLive {
			continue
		}
		if track.Hits < p.cfg.MinTrackHits {
			continue
		}
		if track.LastSeen.IsZero() || now.Sub(track.LastSeen) > p.cfg.MaxPredictionAge {
			continue
		}

		var dtMs float64
		if !track.CaptureTime.IsZero() {
			dtMs = float64(captureTime.Sub(track.CaptureTime).Milliseconds())
		} else {
			dtMs = float64(captureTime.Sub(track.LastSeen).Milliseconds())
		}

		if dtMs <= 0 || dtMs > float64(p.cfg.MaxFutureMs.Milliseconds()) {
			continue
		}

		dx := int(track.VX * dtMs)
		dy := int(track.VY * dtMs)

		shift := utils.Abs(dx) + utils.Abs(dy)
		if shift > p.cfg.MaxBoxShiftPx {
			continue
		}

		x1 := track.Box.X1 + dx
		y1 := track.Box.Y1 + dy
		x2 := track.Box.X2 + dx
		y2 := track.Box.Y2 + dy

		if frameBounds.Dx() > 0 && frameBounds.Dy() > 0 {
			if x1 < frameBounds.Min.X {
				x1 = frameBounds.Min.X
			}
			if y1 < frameBounds.Min.Y {
				y1 = frameBounds.Min.Y
			}
			if x2 > frameBounds.Max.X {
				x2 = frameBounds.Max.X
			}
			if y2 > frameBounds.Max.Y {
				y2 = frameBounds.Max.Y
			}
		}

		if x2-x1 < 4 || y2-y1 < 4 {
			continue
		}

		det := &types.Detection{
			ClassID:    track.ClassID,
			TrackID:    track.ID,
			Box:        image.Rect(x1, y1, x2, y2),
			Score:      0,
			Attributes: map[string]any{"predicted": true},
		}
		result = append(result, det)
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

// PredictByPTS 基于 PTS 的预测
func (p *TrackerOverlayPredictor) PredictByPTS(streamPTS time.Duration, frameBounds image.Rectangle) []*types.Detection {
	if !p.cfg.Enabled || p.provider == nil {
		return nil
	}

	tracks := p.provider.GetTrackSnapshots()
	if len(tracks) == 0 {
		return nil
	}

	result := make([]*types.Detection, 0, len(tracks))

	for _, track := range tracks {
		if !track.IsLive {
			continue
		}
		if track.Hits < p.cfg.MinTrackHits {
			continue
		}

		if track.LastPTS <= 0 || streamPTS <= 0 {
			continue
		}

		dtMs := float64((streamPTS - track.LastPTS).Milliseconds())
		if dtMs <= 0 || dtMs > float64(p.cfg.MaxFutureMs.Milliseconds()) {
			continue
		}

		dx := int(track.VX * dtMs)
		dy := int(track.VY * dtMs)

		shift := utils.Abs(dx) + utils.Abs(dy)
		if shift > p.cfg.MaxBoxShiftPx {
			continue
		}

		x1 := track.Box.X1 + dx
		y1 := track.Box.Y1 + dy
		x2 := track.Box.X2 + dx
		y2 := track.Box.Y2 + dy

		if frameBounds.Dx() > 0 && frameBounds.Dy() > 0 {
			if x1 < frameBounds.Min.X {
				x1 = frameBounds.Min.X
			}
			if y1 < frameBounds.Min.Y {
				y1 = frameBounds.Min.Y
			}
			if x2 > frameBounds.Max.X {
				x2 = frameBounds.Max.X
			}
			if y2 > frameBounds.Max.Y {
				y2 = frameBounds.Max.Y
			}
		}

		if x2-x1 < 4 || y2-y1 < 4 {
			continue
		}

		det := &types.Detection{
			ClassID:    track.ClassID,
			TrackID:    track.ID,
			Box:        image.Rect(x1, y1, x2, y2),
			Score:      0,
			Attributes: map[string]any{"predicted": true},
		}
		result = append(result, det)
	}

	if len(result) == 0 {
		return nil
	}
	return result
}
