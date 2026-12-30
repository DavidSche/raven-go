package distance_estimate

import (
	"fmt"
	"math"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// DistanceEstimateConfig — 距离估算参数（Struct Tag 自动生成 JSON Schema）
//
// 算法来源：adas_project.ipynb + 透视缩放距离估算
//   - 方法1（depth-based）：利用 Depth Stage 输出的深度图，取检测框区域中位深度
//   - 方法2（bbox-based）：基于检测框在画面中的位置和大小，透视缩放估算距离
//   - 两种方法互为补充，优先使用 depth-based
type DistanceEstimateConfig struct {
	// 距离估算方法：depth（深度图）或 bbox（检测框透视）
	Method string `json:"method" title:"Estimation Method" desc:"Distance estimation method: depth (uses depth map) or bbox (perspective heuristic)" default:"depth" raven_widget:"select"`

	// 透视缩放因子（bbox 方法使用）
	ScaleFactor float64 `json:"scale_factor" title:"Perspective Scale Factor" desc:"Scale factor for perspective-aware distance mapping" default:"1.0" minimum:"0.1" maximum:"5.0" raven_step:"0.1"`

	// 参考高度（像素）— 已知距离处的目标像素高度，用于 bbox 方法
	RefHeightPx float64 `json:"ref_height_px" title:"Reference Height (px)" desc:"Object height in pixels at the reference distance" default:"200" minimum:"10" maximum:"2000"`

	// 参考距离（米）— RefHeightPx 对应的真实距离
	RefDistanceM float64 `json:"ref_distance_m" title:"Reference Distance (m)" desc:"Real-world distance corresponding to the reference height" default:"10" minimum:"0.1" maximum:"1000"`

	// 最大估算距离（米）
	MaxDistanceM float64 `json:"max_distance_m" title:"Max Distance (m)" desc:"Maximum estimated distance, beyond which distance is capped" default:"200" minimum:"1" maximum:"10000"`

	// 深度图采样方法：median / mean / min
	DepthSampleMethod string `json:"depth_sample_method" title:"Depth Sample Method" desc:"Method to sample depth values from detection region" default:"median" raven_widget:"select"`

	// 平滑 Alpha
	SmoothAlpha float64 `json:"smooth_alpha" title:"EMA Smooth Alpha" desc:"Distance smoothing factor" default:"0.3" minimum:"0.01" maximum:"1.0" raven_step:"0.05"`
}

// DefaultDistanceEstimateConfig returns the default config.
func DefaultDistanceEstimateConfig() *DistanceEstimateConfig {
	cfg, _ := core.ParseConfig[DistanceEstimateConfig](map[string]any{
		"method":              "depth",
		"scale_factor":        1.0,
		"ref_height_px":       200,
		"ref_distance_m":      10,
		"max_distance_m":      200,
		"depth_sample_method": "median",
		"smooth_alpha":        0.3,
	})
	return cfg
}

// DistanceData — 单个检测的距离数据
type DistanceData struct {
	TrackID     int
	DistanceM   float64 // 当前帧估算距离（米）
	SmoothDistM float64 // EMA 平滑后距离
	Method      string  // "depth" 或 "bbox"
	LastUpdate  time.Time
}

// DistanceEstimateResult — StageData 中的距离估算结果
type DistanceEstimateResult struct {
	Distances   map[int]*DistanceData // trackID → distance data
	Method      string
	ScaleFactor float64
}

// DistanceEstimateStage — 距离估算（深度图 + 透视缩放双模式）
type DistanceEstimateStage struct {
	Cfg       *DistanceEstimateConfig
	Distances map[int]*DistanceData // trackID → distance data
	Log       *zap.SugaredLogger
}

// NewDistanceEstimateStage creates a new DistanceEstimateStage.
func NewDistanceEstimateStage(cfg *DistanceEstimateConfig) *DistanceEstimateStage {
	if cfg == nil {
		cfg = DefaultDistanceEstimateConfig()
	}
	return &DistanceEstimateStage{
		Cfg:       cfg,
		Distances: make(map[int]*DistanceData),
		Log:       logger.With(zap.String("stage", "distance_estimate")),
	}
}

func (s *DistanceEstimateStage) Name() string { return core.StageDistanceEstimate }

func (s *DistanceEstimateStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *DistanceEstimateStage) Process(ctx *core.PipelineContext) error {
	// 尝试获取深度图
	depthCtx := core.GetStageData[core.DepthContext](ctx, string(core.DataDepth))
	if depthCtx == nil {
		depthCtx = ctx.DepthCtx
	}

	frameW, frameH := ctx.FrameWidth, ctx.FrameHeight
	// C4: 修复运算符优先级 Bug，原代码等价于 frameW == 0 || (frameH == 0 && ctx.FrameImage != nil)，
	// 当 frameW==0 但 frameH!=0 时不会从 FrameImage.Bounds() 取真实尺寸，导致后续 estimateFromDepth 除零
	if (frameW == 0 || frameH == 0) && ctx.FrameImage != nil {
		bounds := ctx.FrameImage.Bounds()
		frameW, frameH = bounds.Dx(), bounds.Dy()
	}

	alpha := s.Cfg.SmoothAlpha

	for _, det := range ctx.Detections {
		var distM float64
		var method string

		// 优先使用深度图方法
		if depthCtx != nil && s.Cfg.Method == "depth" {
			distM = s.estimateFromDepth(det, depthCtx, frameW, frameH)
			method = "depth"
		}

		// 深度图不可用或失败时，回退到 bbox 透视方法
		if distM <= 0 {
			distM = s.estimateFromBBox(det, frameH)
			method = "bbox"
		}

		if distM <= 0 {
			continue
		}

		// 限制最大距离
		if distM > s.Cfg.MaxDistanceM {
			distM = s.Cfg.MaxDistanceM
		}

		// EMA 平滑
		trackID := det.TrackID
		if trackID <= 0 {
			trackID = det.ClassID*10000 + int(det.Box.Min.X)*100 + int(det.Box.Min.Y)
		}

		dd, exists := s.Distances[trackID]
		if !exists {
			dd = &DistanceData{
				TrackID:     trackID,
				DistanceM:   distM,
				SmoothDistM: distM,
				Method:      method,
				LastUpdate:  ctx.Timestamp,
			}
			s.Distances[trackID] = dd
		} else {
			dd.DistanceM = distM
			dd.Method = method
			dd.SmoothDistM = alpha*distM + (1-alpha)*dd.SmoothDistM
			dd.LastUpdate = ctx.Timestamp
		}

		// 写入 Detection 属性
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["distance_m"] = math.Round(dd.SmoothDistM*100) / 100
		det.Attributes["distance_method"] = method
	}

	// 清理过期 Track（30秒无更新）
	cutoff := ctx.Timestamp.Add(-30 * time.Second)
	for id, dd := range s.Distances {
		if dd.LastUpdate.Before(cutoff) {
			delete(s.Distances, id)
		}
	}

	// 写入 StageData
	// C5: 深拷贝 Distances map + DistanceData 指针后写入 StageData，
	// 避免下游跨帧使用时被本 Stage 下一帧原地修改（SmoothDistM EMA、DistanceM 更新）篡改
	distancesCopy := make(map[int]*DistanceData, len(s.Distances))
	for id, dd := range s.Distances {
		ddCopy := *dd
		distancesCopy[id] = &ddCopy
	}
	result := &DistanceEstimateResult{
		Distances:   distancesCopy,
		Method:      s.Cfg.Method,
		ScaleFactor: s.Cfg.ScaleFactor,
	}
	core.SetStageData(ctx, string(core.DataDistance), result)

	if ctx.FrameID%100 == 0 && len(s.Distances) > 0 {
		s.Log.Debugw("distance estimate stats",
			"activeTracks", len(s.Distances),
			"method", s.Cfg.Method,
		)
	}

	return nil
}

// estimateFromDepth — 从深度图估算距离
// 取检测框区域内的深度值，按配置的采样方法（median/mean/min）计算
func (s *DistanceEstimateStage) estimateFromDepth(det *types.Detection, depthCtx *core.DepthContext, frameW, frameH int) float64 {
	depthW, depthH := depthCtx.Width, depthCtx.Height
	if depthW == 0 || depthH == 0 || frameW == 0 || frameH == 0 {
		return 0
	}

	// 将检测框坐标映射到深度图坐标
	x1 := max(0, int(float64(det.Box.Min.X)*float64(depthW)/float64(frameW)))
	y1 := max(0, int(float64(det.Box.Min.Y)*float64(depthH)/float64(frameH)))
	x2 := min(depthW, int(float64(det.Box.Max.X)*float64(depthW)/float64(frameW)))
	y2 := min(depthH, int(float64(det.Box.Max.Y)*float64(depthH)/float64(frameH)))

	if x2 <= x1 || y2 <= y1 {
		return 0
	}

	// 收集深度值
	var depths []float32
	for y := y1; y < y2; y++ {
		for x := x1; x < x2; x++ {
			d := depthCtx.DepthMap[y*depthW+x]
			if !math.IsNaN(float64(d)) && d > 0 {
				depths = append(depths, d)
			}
		}
	}

	if len(depths) == 0 {
		return 0
	}

	// 按配置方法采样
	var distM float64
	switch s.Cfg.DepthSampleMethod {
	case "median":
		sort.Slice(depths, func(i, j int) bool { return depths[i] < depths[j] })
		mid := len(depths) / 2
		if len(depths)%2 == 0 {
			distM = float64(depths[mid-1]+depths[mid]) / 2.0
		} else {
			distM = float64(depths[mid])
		}
	case "mean":
		sum := float64(0)
		for _, d := range depths {
			sum += float64(d)
		}
		distM = sum / float64(len(depths))
	case "min":
		minD := depths[0]
		for _, d := range depths[1:] {
			if d < minD {
				minD = d
			}
		}
		distM = float64(minD)
	default:
		// 默认 median
		sort.Slice(depths, func(i, j int) bool { return depths[i] < depths[j] })
		distM = float64(depths[len(depths)/2])
	}

	return distM * s.Cfg.ScaleFactor
}

// estimateFromBBox — 基于检测框的透视缩放距离估算
//
// 原理：目标越远，在画面中越小。
//   - 已知参考距离 ref_distance_m 处目标高度为 ref_height_px
//   - 当前检测框高度 h_px，则距离 ≈ ref_distance_m * ref_height_px / h_px
//   - 乘以 scale_factor 进行透视校正
func (s *DistanceEstimateStage) estimateFromBBox(det *types.Detection, frameH int) float64 {
	if frameH <= 0 {
		return 0
	}

	boxH := float64(det.Box.Max.Y - det.Box.Min.Y)
	if boxH <= 0 {
		return 0
	}

	// 反比关系：高度越小，距离越远
	distM := s.Cfg.RefDistanceM * s.Cfg.RefHeightPx / boxH

	// 透视校正
	distM *= s.Cfg.ScaleFactor

	return distM
}

// FormatDistance — 格式化距离为可读字符串
func FormatDistance(distM float64) string {
	if distM < 1 {
		return fmt.Sprintf("%.0f cm", distM*100)
	}
	return fmt.Sprintf("%.1f m", distM)
}

// DistanceLevel — 距离等级（用于告警）
func DistanceLevel(distM, safeM, warnM float64) string {
	if distM <= safeM {
		return "safe"
	}
	if distM <= warnM {
		return "warning"
	}
	return "danger"
}

// Ensure DistanceEstimateStage implements PipelineStage
var _ core.PipelineStage = (*DistanceEstimateStage)(nil)

// m7: removed pseudo-use `var _ = func() {...}` guard for DistanceEstimateResult.
