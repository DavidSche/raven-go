package lane_detect

import (
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// LaneDetectConfig — 车道线检测参数（Struct Tag 自动生成 JSON Schema）
//
// 算法来源：adas_project.ipynb
//   - 定义传感器区域（8点多边形）
//   - 对车道类别的分割掩码，检测其与传感器区域的交叉
//   - 根据交叉点相对于区域中心的位置，判断左偏/右偏方向
type LaneDetectConfig struct {
	// 传感器区域引用（ROI Polygon 资产）
	ZoneRef string `json:"zone_ref" title:"Sensor Zone" desc:"Spatial asset defining the sensor/monitoring polygon zone" raven_ref:"asset" raven_asset_kind:"roi_polygon" required:"true"`

	// 车道线类别 ID 列表
	LaneClassIDs []int `json:"lane_class_ids" title:"Lane Class IDs" desc:"YOLO class IDs that represent lane lines" raven_class_selector:"true" required:"true"`

	// 置信度阈值
	ConfThreshold float64 `json:"conf_threshold" title:"Confidence Threshold" default:"0.15" minimum:"0" maximum:"1"`

	// 连续帧确认阈值（减少闪烁）
	ConfirmFrames int `json:"confirm_frames" title:"Confirm Frames" desc:"Number of consecutive frames to confirm departure" default:"3" minimum:"1" maximum:"30"`

	// 方向平滑 Alpha
	SmoothAlpha float64 `json:"smooth_alpha" title:"EMA Smooth Alpha" desc:"Direction smoothing factor" default:"0.4" minimum:"0.01" maximum:"1.0" raven_step:"0.05"`
}

// DefaultLaneDetectConfig returns the default config.
func DefaultLaneDetectConfig() *LaneDetectConfig {
	cfg, _ := core.ParseConfig[LaneDetectConfig](map[string]any{
		"zone_ref":       "",
		"lane_class_ids": []int{2, 4},
		"conf_threshold": 0.15,
		"confirm_frames": 3,
		"smooth_alpha":   0.4,
	})
	return cfg
}

// DepartureDirection — 偏离方向
type DepartureDirection string

const (
	DirectionClear DepartureDirection = "clear" // 车道清晰，无偏离
	DirectionLeft  DepartureDirection = "left"  // 左偏（车道线在传感器区域右侧交叉）
	DirectionRight DepartureDirection = "right" // 右偏（车道线在传感器区域左侧交叉")
)

// LaneDepartureState — 车道偏离状态
type LaneDepartureState struct {
	Direction       DepartureDirection // 当前方向
	ConsecFrames    int                // 连续帧计数
	SmoothDirection DepartureDirection // EMA 平滑后方向
	LastUpdate      time.Time
}

// LaneDetectResult — StageData 中的车道检测结果
type LaneDetectResult struct {
	Direction     DepartureDirection          // 最终判定方向
	RawDirection  DepartureDirection          // 当前帧原始方向
	ConsecFrames  int                         // 连续帧计数
	ZoneCenterX   float64                     // 传感器区域中心 X
	Intersections []LaneIntersection          // 交叉点信息
	State         map[int]*LaneDepartureState // laneClassID → 状态
}

// LaneIntersection — 车道线与传感器区域的交叉信息
type LaneIntersection struct {
	ClassID int
	PointX  float64            // 交叉点 X 坐标
	PointY  float64            // 交叉点 Y 坐标
	Side    DepartureDirection // 交叉点在中心哪侧
}

// LaneDetectStage — 车道线检测 + 偏离方向判断
//
// 核心算法（参考 adas_project.ipynb）：
//  1. 从 Detections 中筛选车道类别的分割掩码
//  2. 检查掩码点是否在传感器区域（Zone Polygon）内
//  3. 若交叉点 X < 区域中心 X → 右偏（Turn Right）
//     若交叉点 X >= 区域中心 X → 左偏（Turn Left）
//  4. 连续帧确认 + EMA 平滑，减少闪烁
type LaneDetectStage struct {
	Cfg         *LaneDetectConfig
	State       map[int]*LaneDepartureState // laneClassID → 状态
	ZonePts     []Point2D                   // 传感器区域顶点（从资产加载）
	ZoneMinX    float64                     // 区域 X 最小值
	ZoneMaxX    float64                     // 区域 X 最大值
	ZoneCenterX float64                     // 区域中心 X
	laneSet     map[int]bool                // M16: 构造期预计算车道类别集合，避免每帧重建 map
	Log         *zap.SugaredLogger
	ZoneLoaded  bool
}

// Point2D — 像素坐标点
type Point2D struct {
	X float64
	Y float64
}

// NewLaneDetectStage creates a new LaneDetectStage.
func NewLaneDetectStage(cfg *LaneDetectConfig) *LaneDetectStage {
	if cfg == nil {
		cfg = DefaultLaneDetectConfig()
	}
	// M16: 构造期预计算 laneSet，避免热路径每帧 make + 填充 map
	laneSet := make(map[int]bool, len(cfg.LaneClassIDs))
	for _, id := range cfg.LaneClassIDs {
		laneSet[id] = true
	}
	return &LaneDetectStage{
		Cfg:     cfg,
		State:   make(map[int]*LaneDepartureState),
		laneSet: laneSet,
		Log:     logger.With(zap.String("stage", "lane_detect")),
	}
}

// SetZonePoints — 设置传感器区域顶点（从资产系统加载后调用）
func (s *LaneDetectStage) SetZonePoints(pts []Point2D) {
	s.ZonePts = pts
	s.ZoneLoaded = len(pts) >= 3

	if s.ZoneLoaded {
		s.ZoneMinX = pts[0].X
		s.ZoneMaxX = pts[0].X
		for _, p := range pts {
			if p.X < s.ZoneMinX {
				s.ZoneMinX = p.X
			}
			if p.X > s.ZoneMaxX {
				s.ZoneMaxX = p.X
			}
		}
		s.ZoneCenterX = (s.ZoneMinX + s.ZoneMaxX) / 2.0
	}
}

func (s *LaneDetectStage) Name() string { return core.StageLaneDetect }

func (s *LaneDetectStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0
}

func (s *LaneDetectStage) Process(ctx *core.PipelineContext) error {
	// 如果区域未加载，尝试从 StageData 获取 ROI 资产
	if !s.ZoneLoaded {
		s.loadZoneFromAssets(ctx)
	}
	if !s.ZoneLoaded {
		// 无区域定义，跳过处理
		return nil
	}

	// M16: laneSet 已在构造期预计算，热路径直接使用 s.laneSet
	laneSet := s.laneSet

	// 遍历检测，寻找车道线与传感器区域的交叉
	var intersections []LaneIntersection
	rawDirection := DirectionClear

	for _, det := range ctx.Detections {
		if !laneSet[det.ClassID] && len(laneSet) > 0 {
			continue
		}
		if det.Score < float32(s.Cfg.ConfThreshold) {
			continue
		}

		// 检查检测框顶点是否在传感器区域内
		// 使用检测框的四个角 + 四条边中点作为采样点
		samplePoints := s.sampleDetectionPoints(det)

		for _, pt := range samplePoints {
			if s.pointInPolygon(pt) {
				side := DirectionLeft
				if pt.X < s.ZoneCenterX {
					side = DirectionRight
				}
				intersections = append(intersections, LaneIntersection{
					ClassID: det.ClassID,
					PointX:  pt.X,
					PointY:  pt.Y,
					Side:    side,
				})

				// 第一个交叉点即确定方向（与 Python 实现一致：break on first hit）
				if rawDirection == DirectionClear {
					rawDirection = side
				}
			}
		}
	}

	// 更新连续帧状态
	confirmFrames := s.Cfg.ConfirmFrames

	// 使用全局方向状态（合并所有车道类别的交叉结果）
	globalState, exists := s.State[-1] // key=-1 表示全局状态
	if !exists {
		globalState = &LaneDepartureState{
			Direction: DirectionClear,
		}
		s.State[-1] = globalState
	}

	if rawDirection != DirectionClear {
		if globalState.Direction == rawDirection {
			globalState.ConsecFrames++
		} else {
			globalState.ConsecFrames = 1
			globalState.Direction = rawDirection
		}
	} else {
		globalState.ConsecFrames = 0
		globalState.Direction = DirectionClear
	}
	globalState.LastUpdate = ctx.Timestamp

	// 连续帧确认
	confirmedDirection := DirectionClear
	if globalState.ConsecFrames >= confirmFrames {
		confirmedDirection = globalState.Direction
	}

	// EMA 平滑方向
	if confirmedDirection != DirectionClear {
		if globalState.SmoothDirection == DirectionClear || globalState.SmoothDirection == confirmedDirection {
			globalState.SmoothDirection = confirmedDirection
		} else {
			// 方向切换时使用 alpha 平滑
			// 简化处理：方向切换需要连续帧确认后才更新
			globalState.SmoothDirection = confirmedDirection
		}
	} else {
		// 逐渐衰减回 clear
		if globalState.SmoothDirection != DirectionClear {
			globalState.SmoothDirection = DirectionClear
		}
	}

	// 清理过期状态
	cutoff := ctx.Timestamp.Add(-60 * time.Second)
	for id, state := range s.State {
		if state.LastUpdate.Before(cutoff) {
			delete(s.State, id)
		}
	}

	// 写入 Detection 属性（车道偏离标记）
	if confirmedDirection != DirectionClear {
		for _, det := range ctx.Detections {
			if laneSet[det.ClassID] {
				if det.Attributes == nil {
					det.Attributes = make(map[string]any)
				}
				det.Attributes["lane_departure"] = string(confirmedDirection)
			}
		}
	}

	// 写入 StageData
	// C5: 深拷贝 State map + LaneDepartureState 指针后写入 StageData，
	// 避免下游跨帧使用时被本 Stage 下一帧原地修改（ConsecFrames/Direction 累加）篡改
	stateCopy := make(map[int]*LaneDepartureState, len(s.State))
	for id, st := range s.State {
		stCopy := *st
		stateCopy[id] = &stCopy
	}
	result := &LaneDetectResult{
		Direction:     globalState.SmoothDirection,
		RawDirection:  rawDirection,
		ConsecFrames:  globalState.ConsecFrames,
		ZoneCenterX:   s.ZoneCenterX,
		Intersections: intersections,
		State:         stateCopy,
	}
	core.SetStageData(ctx, string(core.DataLaneDeparture), result)

	if ctx.FrameID%100 == 0 {
		s.Log.Debugw("lane detect stats",
			"direction", globalState.SmoothDirection,
			"rawDir", rawDirection,
			"consecFrames", globalState.ConsecFrames,
			"intersections", len(intersections),
		)
	}

	return nil
}

// loadZoneFromAssets — 尝试从 StageData 或 ROI 资产加载传感器区域
func (s *LaneDetectStage) loadZoneFromAssets(ctx *core.PipelineContext) {
	if s.Cfg.ZoneRef == "" {
		return
	}

	// 尝试从 ROI Context 获取区域定义
	// ROI 区域通常以 Box 形式存储在 DetectedRegionRef 中
	// 对于多边形区域，需要从 StageData 中获取
	if ctx.ROICtx != nil && ctx.ROICtx.Regions != nil {
		for _, region := range ctx.ROICtx.Regions {
			if region.Label == s.Cfg.ZoneRef {
				// 使用 Box 的四个角作为区域顶点（简化实现）
				// 完整实现应从 SpatialAsset 系统加载多边形
				pts := []Point2D{
					{X: float64(region.Box.Min.X), Y: float64(region.Box.Min.Y)},
					{X: float64(region.Box.Max.X), Y: float64(region.Box.Min.Y)},
					{X: float64(region.Box.Max.X), Y: float64(region.Box.Max.Y)},
					{X: float64(region.Box.Min.X), Y: float64(region.Box.Max.Y)},
				}
				s.SetZonePoints(pts)
				return
			}
		}
	}
}

// sampleDetectionPoints — 从检测框采样点（4角 + 4边中点）
func (s *LaneDetectStage) sampleDetectionPoints(det *types.Detection) []Point2D {
	minX := float64(det.Box.Min.X)
	maxX := float64(det.Box.Max.X)
	minY := float64(det.Box.Min.Y)
	maxY := float64(det.Box.Max.Y)
	midX := (minX + maxX) / 2.0
	midY := (minY + maxY) / 2.0

	return []Point2D{
		{X: minX, Y: minY}, // 左上
		{X: maxX, Y: minY}, // 右上
		{X: maxX, Y: maxY}, // 右下
		{X: minX, Y: maxY}, // 左下
		{X: midX, Y: minY}, // 上中
		{X: maxX, Y: midY}, // 右中
		{X: midX, Y: maxY}, // 下中
		{X: minX, Y: midY}, // 左中
	}
}

// pointInPolygon — 射线法判断点是否在多边形内
// 等价于 Python 中的 cv2.pointPolygonTest(ZONE_POINTS, pt, False) >= 0
func (s *LaneDetectStage) pointInPolygon(pt Point2D) bool {
	n := len(s.ZonePts)
	if n < 3 {
		return false
	}

	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := s.ZonePts[i].X, s.ZonePts[i].Y
		xj, yj := s.ZonePts[j].X, s.ZonePts[j].Y

		if ((yi > pt.Y) != (yj > pt.Y)) &&
			(pt.X < (xj-xi)*(pt.Y-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// FormatDirection — 格式化方向为可读字符串
func FormatDirection(d DepartureDirection) string {
	switch d {
	case DirectionLeft:
		return "Turn Left"
	case DirectionRight:
		return "Turn Right"
	default:
		return "Path Clear"
	}
}

// DirectionColor — 返回方向对应的颜色标识
func DirectionColor(d DepartureDirection) string {
	switch d {
	case DirectionLeft:
		return "yellow"
	case DirectionRight:
		return "orange"
	default:
		return "green"
	}
}

// Ensure LaneDetectStage implements PipelineStage
var _ core.PipelineStage = (*LaneDetectStage)(nil)

// m7: removed pseudo-use `var _ = func() {...}` guard for LaneDetectResult
// and unused import guards (`var _ = math.Round`, `var _ = fmt.Sprintf`).
// `fmt` and `math` imports removed as they were only referenced by the guards.
