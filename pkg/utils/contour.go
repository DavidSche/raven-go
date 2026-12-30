package utils

import (
	"image"
	"math"
)

// FindContour 使用 Moore 邻域轮廓追踪算法精确提取掩码外轮廓
func FindContour(mask *image.Gray) []image.Point {
	bounds := mask.Bounds()

	isFG := func(x, y int) bool {
		if x < bounds.Min.X || x >= bounds.Max.X || y < bounds.Min.Y || y >= bounds.Max.Y {
			return false
		}
		return mask.GrayAt(x, y).Y > 127
	}

	// 找到起始点：最上方的最左前景像素
	var startX, startY int = -1, -1
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if isFG(x, y) {
				startX, startY = x, y
				break
			}
		}
		if startX >= 0 {
			break
		}
	}
	if startX < 0 {
		return nil
	}

	// Moore 邻域方向：8 个方向 (E, SE, S, SW, W, NW, N, NE)
	dx := []int{1, 1, 0, -1, -1, -1, 0, 1}
	dy := []int{0, 1, 1, 1, 0, -1, -1, -1}

	var contour []image.Point
	visited := make(map[[2]int]bool)

	cx, cy := startX, startY
	// 从上方进入起始点，回溯方向为 N(6)
	enterDir := 6

	maxSteps := (bounds.Dx() * bounds.Dy()) * 2
	for step := 0; step < maxSteps; step++ {
		if visited[[2]int{cx, cy}] && cx == startX && cy == startY && step > 0 {
			break
		}
		contour = append(contour, image.Point{X: cx, Y: cy})
		visited[[2]int{cx, cy}] = true

		// 从回溯方向的顺时针下一个方向开始搜索
		startDir := (enterDir + 1) % 8
		found := false
		for i := 0; i < 8; i++ {
			dir := (startDir + i) % 8
			nx, ny := cx+dx[dir], cy+dy[dir]
			if isFG(nx, ny) {
				enterDir = (dir + 4) % 8 // 回溯方向是对面
				cx, cy = nx, ny
				found = true
				break
			}
		}
		if !found {
			break // 孤立像素点
		}
	}

	return contour
}

// DouglasPeucker 对轮廓点进行 Douglas-Peucker 简化
func DouglasPeucker(points []image.Point, epsilon float64) []image.Point {
	if len(points) <= 2 {
		return points
	}

	maxDist := 0.0
	maxIdx := 0
	end := len(points) - 1

	for i := 1; i < end; i++ {
		d := PointLineDist(points[i], points[0], points[end])
		if d > maxDist {
			maxDist = d
			maxIdx = i
		}
	}

	if maxDist > epsilon {
		left := DouglasPeucker(points[:maxIdx+1], epsilon)
		right := DouglasPeucker(points[maxIdx:], epsilon)
		return append(left[:len(left)-1], right...)
	}

	return []image.Point{points[0], points[end]}
}

// PointLineDist 计算点 p 到线段 (a, b) 的垂直距离
func PointLineDist(p, a, b image.Point) float64 {
	dx := float64(b.X - a.X)
	dy := float64(b.Y - a.Y)
	length := math.Sqrt(dx*dx + dy*dy)
	if length == 0 {
		return math.Sqrt(float64((p.X-a.X)*(p.X-a.X) + (p.Y-a.Y)*(p.Y-a.Y)))
	}
	return math.Abs(float64(p.X-a.X)*dy-float64(p.Y-a.Y)*dx) / length
}
