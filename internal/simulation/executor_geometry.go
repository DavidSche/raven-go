package simulation

import (
	"math"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 交叉面积占比计算 ──────────────────────────────────────────────────────

// pt 二维点，用于多边形裁剪。
type simPoint struct{ X, Y float64 }

// calcBoxROIIntersectionRatio 计算检测框与 ROI 多边形的交叉面积占比。
// 返回值为 intersectionArea / boxArea，范围 [0, 1]。
// 使用 Sutherland-Hodgman 多边形裁剪算法。
func calcBoxROIIntersectionRatio(det *types.Detection, roi *types.ROI, frameWidth, frameHeight int) float64 {
	boxW := float64(det.Box.Max.X - det.Box.Min.X)
	boxH := float64(det.Box.Max.Y - det.Box.Min.Y)
	if boxW <= 0 || boxH <= 0 {
		return 0
	}
	boxArea := boxW * boxH

	// 检测框四个角（像素坐标）
	boxPoly := []simPoint{
		{X: float64(det.Box.Min.X), Y: float64(det.Box.Min.Y)},
		{X: float64(det.Box.Max.X), Y: float64(det.Box.Min.Y)},
		{X: float64(det.Box.Max.X), Y: float64(det.Box.Max.Y)},
		{X: float64(det.Box.Min.X), Y: float64(det.Box.Max.Y)},
	}

	// ROI 多边形（像素坐标）
	roiPoly := make([]simPoint, len(roi.Polygon))
	for i, p := range roi.Polygon {
		roiPoly[i] = simPoint{
			X: float64(p.X) * float64(frameWidth) / 10000,
			Y: float64(p.Y) * float64(frameHeight) / 10000,
		}
	}

	// Sutherland-Hodgman 裁剪
	clipped := clipPolygonByBox(boxPoly, roiPoly)
	if len(clipped) < 3 {
		return 0
	}

	interArea := simPolygonArea(clipped)
	if interArea <= 0 {
		return 0
	}

	ratio := interArea / boxArea
	if ratio > 1 {
		ratio = 1
	}
	return ratio
}

// clipPolygonByBox 用矩形（box）裁剪多边形（subject），返回裁剪后的多边形。
// 使用 Sutherland-Hodgman 算法。
func clipPolygonByBox(box, subject []simPoint) []simPoint {
	if len(subject) < 3 {
		return nil
	}
	output := make([]simPoint, len(subject))
	copy(output, subject)

	// 对矩形的四条边依次裁剪
	for i := 0; i < 4; i++ {
		if len(output) < 3 {
			return nil
		}
		edgeStart := box[i]
		edgeEnd := box[(i+1)%4]
		input := output
		output = nil

		for j := 0; j < len(input); j++ {
			current := input[j]
			next := input[(j+1)%len(input)]

			currentInside := isInsideEdge(current, edgeStart, edgeEnd)
			nextInside := isInsideEdge(next, edgeStart, edgeEnd)

			if currentInside && nextInside {
				output = append(output, next)
			} else if currentInside && !nextInside {
				output = append(output, simLineIntersect(current, next, edgeStart, edgeEnd))
			} else if !currentInside && nextInside {
				output = append(output, simLineIntersect(current, next, edgeStart, edgeEnd))
				output = append(output, next)
			}
		}
	}
	return output
}

// isInsideEdge 判断点 p 在边 (a,b) 的哪一侧（右侧为内部）。
func isInsideEdge(p, a, b simPoint) bool {
	return (b.X-a.X)*(p.Y-a.Y)-(b.Y-a.Y)*(p.X-a.X) >= 0
}

// simLineIntersect 计算两条线段的交点。
func simLineIntersect(p, q, a, b simPoint) simPoint {
	dx1 := q.X - p.X
	dy1 := q.Y - p.Y
	dx2 := b.X - a.X
	dy2 := b.Y - a.Y
	denom := dx1*dy2 - dy1*dx2
	if math.Abs(denom) < 1e-12 {
		return p
	}
	t := ((a.X-p.X)*dy2 - (a.Y-p.Y)*dx2) / denom
	return simPoint{X: p.X + t*dx1, Y: p.Y + t*dy1}
}

// simPolygonArea 计算多边形面积（鞋带公式）。
func simPolygonArea(poly []simPoint) float64 {
	if len(poly) < 3 {
		return 0
	}
	var area float64
	for i := 0; i < len(poly); i++ {
		j := (i + 1) % len(poly)
		area += poly[i].X*poly[j].Y - poly[j].X*poly[i].Y
	}
	return math.Abs(area) / 2
}
