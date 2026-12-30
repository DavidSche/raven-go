package dsl

import (
	"fmt"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

type ConditionEvaluator interface {
	Eval(state *DSLObjectState, ctx *EvalContext) bool
}

type EvalContext struct {
	FrameWidth   int
	FrameHeight  int
	Frame        image.Image
	ChannelID    string
	ROIMgr       ROIProvider
	Timestamp    time.Time
	RegionCounts map[string]int
	RegionCache  map[string]map[int]bool
	AggResult    *AggResult
	Detections   []*types.Detection

	// CumulativeCounts stores running totals per count key (e.g., "cross_count:line_xxx")
	CumulativeCounts map[string]int
	// CumulativeDirectionCounts stores running totals per count key and direction (forward/backward)
	CumulativeDirectionCounts map[string]map[string]int // key -> direction -> count
	// CountedTracks tracks which TrackIDs have already been counted per regionID
	CountedTracks map[string]map[int]bool // regionID -> set of trackIDs
	// CountedTrackDirs tracks the direction of each already-counted TrackID per regionID
	CountedTrackDirs map[string]map[int]string // regionID -> trackID -> direction
}

// ============================================================
// P2-2: DSL 规则求值器内存分配优化
// 优化策略：
//   1. toString 热路径：避免 fmt.Sprintf 分配，使用 strconv 直接转换
//   2. toStringSlice 热路径：直接 make 分配（小切片成本可忽略，避免 sync.Pool use-after-return 风险）
//   3. pre-parse RoiRefs：在 FactCondition 构建时预解析 ROI 引用列表
// ============================================================

type AllCondition struct {
	Children []ConditionEvaluator
}

func (c *AllCondition) Eval(state *DSLObjectState, ctx *EvalContext) bool {
	for _, child := range c.Children {
		if !child.Eval(state, ctx) {
			return false
		}
	}
	return true
}

type AnyCondition struct {
	Children []ConditionEvaluator
}

func (c *AnyCondition) Eval(state *DSLObjectState, ctx *EvalContext) bool {
	for _, child := range c.Children {
		if child.Eval(state, ctx) {
			return true
		}
	}
	return false
}

type FactCondition struct {
	Fact     string
	Operator string
	Value    any
	RoiRefs  []any

	// P2-2: 预解析的 ROI 引用列表（避免每次 Eval 时重复解析）
	parsedRoiRefs []string
}

// PreparseRoiRefs 预解析 ROI 引用列表，在规则构建时调用一次。
// 避免每次 Eval 时通过 toStringSlice + RoiRefs 重新解析。
// 注意：只从 RoiRefs 字段预解析，不包含 Value 字段（各 eval 方法按需处理）。
func (c *FactCondition) PreparseRoiRefs() {
	if c.parsedRoiRefs == nil && len(c.RoiRefs) > 0 {
		c.parsedRoiRefs = toStringSlice(c.RoiRefs)
	}
}

func (c *FactCondition) Eval(state *DSLObjectState, ctx *EvalContext) bool {
	fact := c.Fact
	// P2-2: 提前检测长度避免 strings.HasPrefix 分配
	if len(fact) > 10 && fact[:10] == "detection." {
		fact = fact[10:]
	}
	switch fact {
	case "class":
		return c.compareString(state.ClassName)
	case "class_id":
		return c.compareInt(state.ClassID)
	case "confidence":
		return c.compareFloat(float64(state.Score))
	case "in_region":
		return c.evalInRegion(state)
	case "enter_region":
		return c.evalEnterRegion(state)
	case "exit_region":
		return c.evalExitRegion(state)
	case "cross_line":
		return c.evalCrossLine(state)
	case "cross_line_dir":
		return c.evalCrossLineDir(state)
	case "dwell_time", "dwell":
		return c.evalDwellTime(state)
	case "speed":
		return c.compareFloat(state.Speed)
	case "bbox_width":
		return c.compareFloat(state.BBoxWidth)
	case "bbox_height":
		return c.compareFloat(state.BBoxHeight)
	case "bbox_area":
		return c.compareFloat(state.BBoxWidth * state.BBoxHeight)
	case "track_id":
		return c.compareInt(state.TrackID)
	case "region_count":
		return c.evalRegionCount(ctx)
	case "keypoint_height":
		return c.compareFloat(state.GetKeypointHeightRatio())
	case "body_angle":
		return c.compareFloat(state.GetBodyAngle())
	case "object_appear":
		return state.IsNew
	case "object_disappear":
		return state.IsDisappearing
	case "proximity_pct":
		return c.evalProximityPct(state)
	case "proximity_color":
		return c.evalProximityColor(state)
	case "class_count":
		return c.evalClassCount(state)
	case "pose_angle":
		return c.evalPoseAngle(state)
	case "ocr_text":
		return c.evalOcrText(state)
	default:
		// P2-2: 使用快速前缀检查
		if len(c.Fact) > 13 && c.Fact[:13] == "region_count:" {
			return c.evalRegionCountWithROI(c.Fact[13:], ctx)
		}
		return false
	}
}

// P2-2: 使用预解析的 ROI 引用列表，避免每次 Eval 重新分配
// 只在 RoiRefs 有内容时触发预解析；返回 nil 表示调用方应从 Value 字段获取。
func (c *FactCondition) getROIList() []string {
	if c.parsedRoiRefs != nil {
		return c.parsedRoiRefs
	}
	if len(c.RoiRefs) > 0 {
		c.PreparseRoiRefs()
	}
	return c.parsedRoiRefs
}

// P2-2: 使用预解析的 ROI 引用列表，避免每次 Eval 重新分配
func (c *FactCondition) evalInRegion(state *DSLObjectState) bool {
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		roiIDs = toStringSlice(c.Value)
	}
	for _, roiID := range roiIDs {
		if state.GetIsInside(roiID) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalEnterRegion(state *DSLObjectState) bool {
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		roiIDs = toStringSlice(c.Value)
	}
	for _, roiID := range roiIDs {
		if state.GetIsInside(roiID) && !state.GetWasInside(roiID) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalExitRegion(state *DSLObjectState) bool {
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		roiIDs = toStringSlice(c.Value)
	}
	for _, roiID := range roiIDs {
		if !state.GetIsInside(roiID) && state.GetWasInside(roiID) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalCrossLine(state *DSLObjectState) bool {
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		roiIDs = toStringSlice(c.Value)
	}
	for _, lineID := range roiIDs {
		if state.GetCrossedLines(lineID) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalCrossLineDir(state *DSLObjectState) bool {
	s := toString(c.Value)
	colonIdx := strings.IndexByte(s, ':')
	if colonIdx > 0 && colonIdx < len(s)-1 {
		lineID := s[:colonIdx]
		dir := s[colonIdx+1:]
		return state.GetCrossedLineDir(lineID) == dir
	}
	return false
}

func (c *FactCondition) evalDwellTime(state *DSLObjectState) bool {
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		return c.compareFloat(state.GetMaxDwellTime())
	}
	threshold := toFloat64(c.Value)
	for _, roiID := range roiIDs {
		dwellSec := state.GetDwellTime(roiID).Seconds()
		if compareNum(c.Operator, dwellSec, threshold) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalRegionCount(ctx *EvalContext) bool {
	// P2-2: 与 in_region/dwell_time 等空间 fact 一致，RoiRefs（触发器形态）优先于 Value。
	// 控制台 flow-compiler 下发 {fact: region_count, value: 阈值, roi_refs: [...]}：
	// 若只查 Value 会把阈值当 ROI 名查找而永不命中；缺省 RoiRefs 时回退旧版
	// When 直写形态（Value 即 ROI 列表，比较基准 0）。
	roiIDs := c.getROIList()
	if len(roiIDs) == 0 {
		roiIDs = toStringSlice(c.Value)
	}
	for _, roiID := range roiIDs {
		if c.compareInt(ctx.RegionCounts[roiID]) {
			return true
		}
	}
	return false
}

func (c *FactCondition) evalProximityPct(state *DSLObjectState) bool {
	// M12: 使用 GetAttribute 单 key 读取，避免 CopyAttributes 整表拷贝
	v, ok := state.GetAttribute("proximity_pct")
	if !ok {
		return false
	}
	switch n := v.(type) {
	case int:
		return c.compareInt(n)
	case float64:
		return c.compareFloat(n)
	case float32:
		return c.compareFloat(float64(n))
	}
	return false
}

func (c *FactCondition) evalProximityColor(state *DSLObjectState) bool {
	// M12: 使用 GetAttribute 单 key 读取，避免 CopyAttributes 整表拷贝
	v, ok := state.GetAttribute("proximity_color")
	if !ok {
		return false
	}
	return c.compareString(toString(v))
}

// evalClassCount 按类别计数阈值比较（class_count 事实）。
//
// value 支持两种形态：
//   - 对象：{"class": "WBC", "threshold": 15} —— 取该类别的计数与阈值比较（场景包 manifest 形态）
//   - 标量：15 —— 直接比较当前检测的属性计数（前端规则编辑器形态）
//
// 计数来源：class_counter 阶段将当前帧各类别计数写入 det.Attributes["class_count"]，
// DSL state 构造时复制该属性（NewDSLObjectState）。
func (c *FactCondition) evalClassCount(state *DSLObjectState) bool {
	// 对象形态：按 class 匹配当前检测类别
	if m, ok := c.Value.(map[string]any); ok {
		cls := toString(m["class"])
		if cls != "" && cls != state.ClassName {
			return false
		}
		if thr, ok := m["threshold"]; ok {
			v, has := state.GetAttribute("class_count")
			if !has {
				return false
			}
			return compareNum(c.Operator, toFloat64(v), toFloat64(thr))
		}
	}
	// 标量形态：直接比较属性计数
	v, ok := state.GetAttribute("class_count")
	if !ok {
		return false
	}
	return c.compareFloat(toFloat64(v))
}

// evalPoseAngle 姿态倾角（pose_angle 事实）。
//
// 角度来源：DSLObjectState.GetBodyAngle() 基于 17 点关键点（肩/髋中点连线与竖直方向的夹角）。
// 与 body_angle 事实共用同一计算，pose_angle 语义更贴近「跌倒检测」场景（角度 < 30° 视为跌倒）。
func (c *FactCondition) evalPoseAngle(state *DSLObjectState) bool {
	return c.compareFloat(state.GetBodyAngle())
}

// evalOcrText OCR 识别文本（ocr_text 事实）。
//
// 文本来源：OCR 阶段写入 det.Attributes["ocr_text"]，DSL state 构造时复制。
// 常用运算符：eq / matches（正则，见 compareString）。
func (c *FactCondition) evalOcrText(state *DSLObjectState) bool {
	v, ok := state.GetAttribute("ocr_text")
	if !ok {
		return false
	}
	return c.compareString(toString(v))
}

func (c *FactCondition) evalRegionCountWithROI(roiID string, ctx *EvalContext) bool {
	count := ctx.RegionCounts[roiID]
	return c.compareInt(count)
}

func (c *FactCondition) compareString(actual string) bool {
	expected := toString(c.Value)
	switch c.Operator {
	case "==", "=", "eq":
		return actual == expected
	case "!=", "ne":
		return actual != expected
	case "in":
		if arr, ok := toSlice(c.Value); ok {
			for _, v := range arr {
				if actual == toString(v) {
					return true
				}
			}
			return false
		}
		return false
	case "matches":
		// 正则匹配：ocr_text 等属性文本的匹配运算
		re, err := regexp.Compile(expected)
		if err != nil {
			return false
		}
		return re.MatchString(actual)
	default:
		return false
	}
}

func (c *FactCondition) compareInt(actual int) bool {
	return compareNum(c.Operator, float64(actual), toFloat64(c.Value))
}

func (c *FactCondition) compareFloat(actual float64) bool {
	return compareNum(c.Operator, actual, toFloat64(c.Value))
}

// compareNum 通用数值比较：operator 支持 ==/!=/>/>=/</<=（含 eq/ne/gt/ge/lt/le 别名）。
func compareNum(operator string, actual, expected float64) bool {
	switch operator {
	case "==", "=", "eq":
		return math.Abs(actual-expected) < 1e-9
	case "!=", "ne":
		return math.Abs(actual-expected) >= 1e-9
	case ">", "gt":
		return actual > expected
	case ">=", "ge":
		return actual >= expected
	case "<", "lt":
		return actual < expected
	case "<=", "le":
		return actual <= expected
	default:
		return false
	}
}

// P2-2: 优化 toString 热路径，避免 fmt.Sprintf 分配
// 使用 strconv 替代 Sprintf，减少 1 alloc/op
func toString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(val), 'g', -1, 32)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func toFloat64(v any) float64 {
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	case string:
		// 前端/第三方可能以字符串形式下发数字条件值（如 "0.7"），
		// 直接返回 0 会导致 confidence >= 0.7 恒真/恒假等语义错乱。
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil {
			return 0
		}
		return f
	default:
		return 0
	}
}

func toInt(v any) int {
	return int(toFloat64(v))
}

func toSlice(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	arr, ok := v.([]any)
	return arr, ok
}

// toStringSlice 将任意值转换为 []string，过滤空值。
// 不使用 sync.Pool：原实现 Put 后 return 同一底层数组，会导致并发/递归调用
// 时返回值被静默清空（use-after-pool-return）。
func toStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	if arr, ok := toSlice(v); ok {
		result := make([]string, 0, len(arr))
		for _, item := range arr {
			if s := toString(item); s != "" {
				result = append(result, s)
			}
		}
		return result
	}
	if arr, ok := v.([]string); ok {
		result := make([]string, 0, len(arr))
		for _, item := range arr {
			if item != "" {
				result = append(result, item)
			}
		}
		return result
	}
	if s := toString(v); s != "" {
		return []string{s}
	}
	return nil
}
