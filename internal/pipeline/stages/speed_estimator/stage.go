package speed_estimator

import (
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// SpeedEstimatorConfig — 速度估算参数（Struct Tag 自动生成 JSON Schema）
type SpeedEstimatorConfig struct {
	MetersPerPixel float64 `json:"meters_per_pixel" title:"Meters Per Pixel (MPP)" desc:"Calibration factor: real-world meters per image pixel" default:"0.065" minimum:"0.001" maximum:"1.0" raven_step:"0.001" required:"true"`
	FPS            float64 `json:"fps" title:"Video FPS" default:"30" minimum:"1" maximum:"120"`
	SpeedLimitKmh  float64 `json:"speed_limit_kmh" title:"Speed Limit (km/h)" default:"60" minimum:"0" maximum:"300"`
	SmoothAlpha    float64 `json:"smooth_alpha" title:"EMA Smooth Alpha" desc:"Exponential moving average smoothing factor" default:"0.3" minimum:"0.01" maximum:"1.0" raven_step:"0.05"`
}

// DefaultSpeedEstimatorConfig returns the default config.
func DefaultSpeedEstimatorConfig() *SpeedEstimatorConfig {
	cfg, _ := core.ParseConfig[SpeedEstimatorConfig](map[string]any{
		"meters_per_pixel": 0.065,
		"fps":              30,
		"speed_limit_kmh":  60,
		"smooth_alpha":     0.3,
	})
	return cfg
}

// TrackSpeedData — 单个 Track 的速度数据
type TrackSpeedData struct {
	TrackID     int
	SpeedKmh    float64   // 当前速度 km/h
	SmoothSpeed float64   // EMA 平滑后速度
	History     []Point2D // 轨迹历史（最近 N 帧）
	LastUpdate  time.Time
}

// Point2D — 像素坐标点
type Point2D struct {
	X float64
	Y float64
}

// SpeedEstimatorStage — 基于像素位移 × MPP × FPS 的速度估算
//
// 算法来源：Traffic_TopView_Speed_Analysis.ipynb
//   - 帧间位移 = sqrt((x2-x1)^2 + (y2-y1)^2)
//   - 真实距离 = 像素位移 × MPP
//   - 速度 = (真实距离 / 时间) × 3.6 (m/s → km/h)
//   - EMA 平滑：smooth = alpha * current + (1-alpha) * previous
type SpeedEstimatorStage struct {
	Cfg         *SpeedEstimatorConfig
	TrackSpeeds map[int]*TrackSpeedData // trackID → speed data
	Log         *zap.SugaredLogger
	WindowLen   int // 轨迹窗口长度
}

func NewSpeedEstimatorStage(cfg *SpeedEstimatorConfig) *SpeedEstimatorStage {
	if cfg == nil {
		cfg = DefaultSpeedEstimatorConfig()
	}
	return &SpeedEstimatorStage{
		Cfg:         cfg,
		TrackSpeeds: make(map[int]*TrackSpeedData),
		Log:         logger.With(zap.String("stage", "speed_estimator")),
		WindowLen:   20, // 滑动窗口长度，与 Python 实现一致
	}
}

func (s *SpeedEstimatorStage) Name() string { return core.StageSpeedEstimator }

func (s *SpeedEstimatorStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *SpeedEstimatorStage) Process(ctx *core.PipelineContext) error {
	mpp := s.Cfg.MetersPerPixel
	fps := s.Cfg.FPS
	if fps <= 0 {
		fps = ctx.FPS
	}
	alpha := s.Cfg.SmoothAlpha

	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}

		// 计算检测框中心点
		cx := float64(det.Box.Min.X+det.Box.Max.X) / 2.0
		cy := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0
		pt := Point2D{X: cx, Y: cy}

		tsd, exists := s.TrackSpeeds[det.TrackID]
		if !exists {
			tsd = &TrackSpeedData{
				TrackID:    det.TrackID,
				History:    []Point2D{pt},
				LastUpdate: ctx.Timestamp,
			}
			s.TrackSpeeds[det.TrackID] = tsd
			continue
		}

		// 追加轨迹点
		tsd.History = append(tsd.History, pt)
		if len(tsd.History) > s.WindowLen {
			tsd.History = tsd.History[len(tsd.History)-s.WindowLen:]
		}

		// 至少2个点才能计算速度
		if len(tsd.History) < 2 {
			continue
		}

		// 使用滑动窗口首尾点计算位移（降噪）
		pOld := tsd.History[0]
		pNew := tsd.History[len(tsd.History)-1]
		pixelDist := math.Sqrt(math.Pow(pNew.X-pOld.X, 2) + math.Pow(pNew.Y-pOld.Y, 2))
		realDist := pixelDist * mpp // 米
		frameCount := float64(len(tsd.History))
		elapsedSec := frameCount / fps
		if elapsedSec <= 0 {
			continue
		}

		speedMs := realDist / elapsedSec
		speedKmh := speedMs * 3.6

		// EMA 平滑
		if tsd.SmoothSpeed > 0 {
			tsd.SmoothSpeed = alpha*speedKmh + (1-alpha)*tsd.SmoothSpeed
		} else {
			tsd.SmoothSpeed = speedKmh
		}
		tsd.SpeedKmh = speedKmh
		tsd.LastUpdate = ctx.Timestamp

		// 写入 Detection 属性
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["speed_kmh"] = math.Round(tsd.SmoothSpeed*100) / 100
		det.Attributes["speed_raw"] = math.Round(speedKmh*100) / 100
	}

	// 清理过期 Track（30秒无更新）
	cutoff := ctx.Timestamp.Add(-30 * time.Second)
	for id, tsd := range s.TrackSpeeds {
		if tsd.LastUpdate.Before(cutoff) {
			delete(s.TrackSpeeds, id)
		}
	}

	// 写入 StageData
	// C5: 深拷贝 TrackSpeeds map + TrackSpeedData 指针 + History slice 后写入 StageData，
	// 避免下游跨帧使用时被本 Stage 下一帧原地修改（History append、SmoothSpeed EMA）篡改
	trackSpeedsCopy := make(map[int]*TrackSpeedData, len(s.TrackSpeeds))
	for id, tsd := range s.TrackSpeeds {
		tsdCopy := *tsd
		if tsd.History != nil {
			tsdCopy.History = append([]Point2D(nil), tsd.History...)
		}
		trackSpeedsCopy[id] = &tsdCopy
	}
	result := &SpeedEstimatorResult{
		TrackSpeeds: trackSpeedsCopy,
		MPP:         mpp,
		FPS:         fps,
	}
	core.SetStageData(ctx, string(core.DataSpeed), result)

	if ctx.FrameID%100 == 0 && len(s.TrackSpeeds) > 0 {
		s.Log.Debugw("speed estimator stats",
			"activeTracks", len(s.TrackSpeeds),
			"mpp", mpp,
			"fps", fps,
		)
	}

	return nil
}

// SpeedEstimatorResult — StageData 中的速度估算结果
type SpeedEstimatorResult struct {
	TrackSpeeds map[int]*TrackSpeedData
	MPP         float64
	FPS         float64
}

// GetSpeedForTrack returns the smoothed speed for a given track ID.
func (r *SpeedEstimatorResult) GetSpeedForTrack(trackID int) (float64, bool) {
	tsd, ok := r.TrackSpeeds[trackID]
	if !ok {
		return 0, false
	}
	return tsd.SmoothSpeed, true
}

// FormatSpeed formats speed as a string with unit.
func FormatSpeed(speedKmh float64) string {
	return fmt.Sprintf("%.1f km/h", speedKmh)
}

// SpeedColor returns a color string based on speed vs limit.
func SpeedColor(speedKmh, limitKmh float64) string {
	if limitKmh <= 0 {
		return "green"
	}
	ratio := speedKmh / limitKmh
	switch {
	case ratio <= 0.7:
		return "green"
	case ratio <= 0.9:
		return "yellow"
	case ratio <= 1.0:
		return "orange"
	default:
		return "red"
	}
}

// Ensure SpeedEstimatorStage implements PipelineStage
var _ core.PipelineStage = (*SpeedEstimatorStage)(nil)

// m7: removed pseudo-use `var _ = func() {...}` guard for SpeedEstimatorResult.
