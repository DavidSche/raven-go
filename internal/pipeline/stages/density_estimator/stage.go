package density_estimator

import (
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// DensityLevel — 密度等级
type DensityLevel string

const (
	DensityLow      DensityLevel = "low"
	DensityModerate DensityLevel = "moderate"
	DensityHigh     DensityLevel = "high"
	DensityCritical DensityLevel = "critical"
)

// DensityGrid — 网格密度数据
type DensityGrid struct {
	Rows    int          `json:"rows"`
	Cols    int          `json:"cols"`
	Cells   [][]float64  `json:"cells"`    // density ratio per cell [row][col]
	MaxCell float64      `json:"max_cell"` // max density across all cells
	Average float64      `json:"average"`  // average density
	Level   DensityLevel `json:"level"`
}

// DensityEstimatorResult — StageData 中的密度估算结果
type DensityEstimatorResult struct {
	Grid      *DensityGrid `json:"grid"`
	TotalDets int          `json:"total_dets"`
	TotalArea float64      `json:"total_area"` // sum of detection areas (normalized)
	Timestamp time.Time    `json:"timestamp"`
}

// DensityEstimatorStage — 基于网格划分的密度估算
//
// 算法来源：Crowd_analysis_using_YOLOv12.ipynb, Fine-Tune-YOLO-for-Cell-Counting.ipynb
// 核心逻辑：
//   - 将帧划分为 gridSize × gridSize 的网格
//   - 统计每个网格单元中的检测数量
//   - 计算密度比 = 检测面积 / 网格面积
//   - 根据阈值判定密度等级
type DensityEstimatorStage struct {
	Cfg *DensityEstimatorConfig
	Log *zap.SugaredLogger
	// m6: 预分配网格，每帧清零复用，避免 make 分配
	cells         [][]float64
	effectiveGrid int
}

// NewDensityEstimatorStage creates a new DensityEstimatorStage.
func NewDensityEstimatorStage(cfg *DensityEstimatorConfig) *DensityEstimatorStage {
	if cfg == nil {
		cfg = &DensityEstimatorConfig{
			GridSize:  8,
			Threshold: 0.5,
			MinConf:   0.25,
		}
	}
	// m6: 构造期预分配网格
	grid := cfg.GridSize
	if grid <= 0 {
		grid = 8
	}
	cells := make([][]float64, grid)
	for r := 0; r < grid; r++ {
		cells[r] = make([]float64, grid)
	}
	return &DensityEstimatorStage{
		Cfg:           cfg,
		Log:           logger.With(zap.String("stage", "density_estimator")),
		cells:         cells,
		effectiveGrid: grid,
	}
}

func (s *DensityEstimatorStage) Name() string { return core.StageDensityEstimator }

func (s *DensityEstimatorStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *DensityEstimatorStage) Process(ctx *core.PipelineContext) error {
	gridSize := s.effectiveGrid

	frameW := float64(ctx.FrameWidth)
	frameH := float64(ctx.FrameHeight)
	if frameW <= 0 || frameH <= 0 {
		return nil
	}

	cellW := frameW / float64(gridSize)
	cellH := frameH / float64(gridSize)

	// m6: 清零预分配网格，避免每帧 make
	cells := s.cells
	for r := 0; r < gridSize; r++ {
		for c := 0; c < gridSize; c++ {
			cells[r][c] = 0
		}
	}

	totalDets := 0
	totalArea := 0.0

	for _, det := range ctx.Detections {
		if det.Score < s.Cfg.MinConf {
			continue
		}
		if s.Cfg.TargetClass != "" && det.ClassName != s.Cfg.TargetClass {
			continue
		}

		totalDets++

		// 计算检测框中心
		cx := float64(det.Box.Min.X+det.Box.Max.X) / 2.0
		cy := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0

		// 映射到网格
		col := int(cx / cellW)
		row := int(cy / cellH)
		if col >= gridSize {
			col = gridSize - 1
		}
		if row >= gridSize {
			row = gridSize - 1
		}
		if col < 0 {
			col = 0
		}
		if row < 0 {
			row = 0
		}

		// 检测框面积（归一化到帧面积）
		boxArea := float64(det.Box.Max.X-det.Box.Min.X) * float64(det.Box.Max.Y-det.Box.Min.Y)
		normalizedArea := boxArea / (frameW * frameH)
		totalArea += normalizedArea

		// 累加到网格单元
		cells[row][col] += normalizedArea
	}

	// 计算统计量
	maxCell := 0.0
	sumCell := 0.0
	for r := 0; r < gridSize; r++ {
		for c := 0; c < gridSize; c++ {
			if cells[r][c] > maxCell {
				maxCell = cells[r][c]
			}
			sumCell += cells[r][c]
		}
	}
	avg := 0.0
	totalCells := float64(gridSize * gridSize)
	if totalCells > 0 {
		avg = sumCell / totalCells
	}

	// 判定密度等级
	level := classifyDensity(maxCell, s.Cfg.Threshold)

	// C5: 深拷贝 cells 后再写入 StageData，避免下游跨帧使用时被本 Stage 下一帧原地清零篡改
	cellsCopy := make([][]float64, gridSize)
	for r := 0; r < gridSize; r++ {
		cellsCopy[r] = make([]float64, gridSize)
		copy(cellsCopy[r], cells[r])
	}

	grid := &DensityGrid{
		Rows:    gridSize,
		Cols:    gridSize,
		Cells:   cellsCopy,
		MaxCell: math.Round(maxCell*10000) / 10000,
		Average: math.Round(avg*10000) / 10000,
		Level:   level,
	}

	// 写入 StageData
	result := &DensityEstimatorResult{
		Grid:      grid,
		TotalDets: totalDets,
		TotalArea: math.Round(totalArea*10000) / 10000,
		Timestamp: ctx.Timestamp,
	}
	core.SetStageData(ctx, string(core.DataDensity), result)

	// 写入 Detection 属性
	for _, det := range ctx.Detections {
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["density_level"] = string(level)
		det.Attributes["density_max"] = grid.MaxCell
	}

	if ctx.FrameID%100 == 0 && totalDets > 0 {
		s.Log.Debugw("density estimator stats",
			"totalDets", totalDets,
			"maxCell", grid.MaxCell,
			"average", grid.Average,
			"level", string(level),
		)
	}

	return nil
}

// classifyDensity 根据最大密度比和阈值判定密度等级
func classifyDensity(maxCell, threshold float64) DensityLevel {
	if threshold <= 0 {
		threshold = 0.5
	}
	switch {
	case maxCell < threshold*0.5:
		return DensityLow
	case maxCell < threshold:
		return DensityModerate
	case maxCell < threshold*1.5:
		return DensityHigh
	default:
		return DensityCritical
	}
}

// DensityLevelColor 返回密度等级对应的颜色
func DensityLevelColor(level DensityLevel) string {
	switch level {
	case DensityLow:
		return "green"
	case DensityModerate:
		return "yellow"
	case DensityHigh:
		return "orange"
	case DensityCritical:
		return "red"
	default:
		return "gray"
	}
}

// Ensure DensityEstimatorStage implements PipelineStage
var _ core.PipelineStage = (*DensityEstimatorStage)(nil)
