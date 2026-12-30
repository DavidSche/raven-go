// Package rules implements concrete rule types for the pipeline system.
//
// Dependency direction: rules → core, spatial (never imports root pipeline).
package rules

import (
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

// m10: 规则类型标识常量，避免各 Type() 方法返回值与 rule_type_init.go 注册名拼写漂移。
// 注意：这些是规则类型标识（对应 rule_type_init.go 中注册的 template Name / Alias），
// 与 core.StageXxx（stage 名称）是不同概念；core 尚未提供规则类型常量。
const (
	RuleTypeIntrusion = "intrusion"
	RuleTypeLoitering = "loitering"
	RuleTypeBlacklist = "blacklist"
	RuleTypeCount     = "count"
	RuleTypeProximity = "proximity_threshold"
)

// NormalizePolygon 将 ROI.Polygon（万分位整数）归一化为 spatial.Point 切片（0~1 浮点）。
// M14: 提取为独立函数，供 Rule 在构造期预计算 polygon，避免热路径每帧重复 make + 缩放。
func NormalizePolygon(roi *types.ROI) []spatial.Point {
	if roi == nil || len(roi.Polygon) < 3 {
		return nil
	}
	polygon := make([]spatial.Point, len(roi.Polygon))
	for i, p := range roi.Polygon {
		polygon[i].X = float64(p.X) / 10000
		polygon[i].Y = float64(p.Y) / 10000
	}
	return polygon
}

// IsDetectionInROI checks whether a detection's center is inside an ROI polygon.
func IsDetectionInROI(det *types.Detection, roi *types.ROI, frameWidth, frameHeight int) bool {
	if roi == nil || len(roi.Polygon) < 3 {
		return false
	}
	return IsDetectionInPolygon(det, NormalizePolygon(roi), frameWidth, frameHeight)
}

// IsDetectionInPolygon 使用预归一化的 polygon 检测检测框中心是否在多边形内。
// M14: 热路径优化，避免每帧重复 make + 缩放 polygon。
// Rule 构造期调用 NormalizePolygon 预计算，Evaluate 中调用本函数。
func IsDetectionInPolygon(det *types.Detection, polygon []spatial.Point, frameWidth, frameHeight int) bool {
	if len(polygon) < 3 {
		return false
	}
	centerX := float64(det.Box.Min.X+det.Box.Max.X) / 2.0 / float64(frameWidth)
	centerY := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0 / float64(frameHeight)
	return spatial.PointInPolygon(centerX, centerY, polygon)
}

// HashROI produces a stable hash for an ROI ID, used for state key generation.
func HashROI(id string) int {
	h := 0
	for _, c := range id {
		h = h*31 + int(c)
	}
	if h < 0 {
		h = -h
	}
	return h
}
