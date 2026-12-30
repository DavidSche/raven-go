package heatmap

import (
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// HeatmapResult — StageData 中的热力图结果
type HeatmapResult struct {
	Grid       []float64 `json:"grid"` // resolution × resolution 热力图值
	Resolution int       `json:"resolution"`
	MaxValue   float64   `json:"max_value"`
	Timestamp  time.Time `json:"timestamp"`
}

// HeatmapStage — 基于检测/轨迹位置累积的热力图生成
//
// 算法来源：AI_Smart_Store_Analysis.ipynb
// 核心逻辑：
//   - 将帧划分为 resolution × resolution 的网格
//   - 每帧将检测/轨迹位置映射到网格，高斯核扩散
//   - 指数衰减：每帧乘以 decay_alpha，使旧数据逐渐消退
//   - 输出 HeatmapResult 到 StageData，供 overlay 渲染
type HeatmapStage struct {
	Cfg        *HeatmapConfig
	Grid       []float64 // 累积热力图
	Log        *zap.SugaredLogger
	frameCount int64
}

// NewHeatmapStage creates a new HeatmapStage.
func NewHeatmapStage(cfg *HeatmapConfig) *HeatmapStage {
	if cfg == nil {
		cfg = &HeatmapConfig{
			Resolution: 64,
			DecayAlpha: 0.95,
			Sigma:      2.0,
			MinConf:    0.25,
			UseTracks:  true,
		}
	}
	res := cfg.Resolution
	if res <= 0 {
		res = 64
	}
	return &HeatmapStage{
		Cfg:  cfg,
		Grid: make([]float64, res*res),
		Log:  logger.With(zap.String("stage", "heatmap")),
	}
}

func (s *HeatmapStage) Name() string { return core.StageHeatmap }

func (s *HeatmapStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *HeatmapStage) Process(ctx *core.PipelineContext) error {
	res := s.Cfg.Resolution
	if res <= 0 {
		res = 64
	}

	frameW := float64(ctx.FrameWidth)
	frameH := float64(ctx.FrameHeight)
	if frameW <= 0 || frameH <= 0 {
		return nil
	}

	// 指数衰减
	alpha := s.Cfg.DecayAlpha
	for i := range s.Grid {
		s.Grid[i] *= alpha
	}

	// 高斯核半径
	sigma := s.Cfg.Sigma
	radius := int(math.Ceil(sigma * 3))
	if radius < 1 {
		radius = 1
	}

	// 遍历检测/轨迹，添加到热力图
	for _, det := range ctx.Detections {
		if det.Score < s.Cfg.MinConf {
			continue
		}

		// 使用轨迹位置（如果有 trackID 且 UseTracks=true）
		cx := float64(det.Box.Min.X+det.Box.Max.X) / 2.0
		cy := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0

		// 映射到网格坐标
		gx := cx / frameW * float64(res)
		gy := cy / frameH * float64(res)

		// 高斯核扩散
		applyGaussian(s.Grid, res, gx, gy, sigma, radius)
	}

	s.frameCount++

	// 计算最大值
	maxVal := 0.0
	for _, v := range s.Grid {
		if v > maxVal {
			maxVal = v
		}
	}

	// 写入 StageData
	// C5: 深拷贝 Grid 后再写入 StageData，避免下游跨帧使用时被本 Stage 下一帧原地修改（指数衰减、高斯核累加）篡改
	gridCopy := make([]float64, len(s.Grid))
	copy(gridCopy, s.Grid)
	result := &HeatmapResult{
		Grid:       gridCopy,
		Resolution: res,
		MaxValue:   math.Round(maxVal*1000) / 1000,
		Timestamp:  ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataHeatmap), result)

	if ctx.FrameID%200 == 0 && maxVal > 0 {
		s.Log.Debugw("heatmap stats",
			"maxValue", result.MaxValue,
			"frameCount", s.frameCount,
		)
	}

	return nil
}

// applyGaussian 将高斯核应用到网格
func applyGaussian(grid []float64, res int, cx, cy float64, sigma float64, radius int) {
	invTwoSigmaSq := 1.0 / (2.0 * sigma * sigma)

	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			ix := int(cx) + dx
			iy := int(cy) + dy
			if ix < 0 || ix >= res || iy < 0 || iy >= res {
				continue
			}

			distSq := float64(dx*dx + dy*dy)
			weight := math.Exp(-distSq * invTwoSigmaSq)
			grid[iy*res+ix] += weight
		}
	}
}

// HeatmapToColorMap 将热力图值映射到颜色（JET colormap）
// 返回 [r, g, b] 0-255
func HeatmapToColorMap(value, maxVal float64) (uint8, uint8, uint8) {
	if maxVal <= 0 {
		return 0, 0, 0
	}
	t := value / maxVal
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}

	// JET colormap approximation
	var r, g, b float64
	switch {
	case t < 0.25:
		r = 0
		g = 4 * t
		b = 1
	case t < 0.5:
		r = 0
		g = 1
		b = 1 - 4*(t-0.25)
	case t < 0.75:
		r = 4 * (t - 0.5)
		g = 1
		b = 0
	default:
		r = 1
		g = 1 - 4*(t-0.75)
		b = 0
	}

	return uint8(r * 255), uint8(g * 255), uint8(b * 255)
}

// Ensure HeatmapStage implements PipelineStage
var _ core.PipelineStage = (*HeatmapStage)(nil)

// m7: removed unused import guard (`var _ = fmt.Sprintf`). `fmt` import removed.
