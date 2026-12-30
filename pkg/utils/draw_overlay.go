// Package utils 提供通用工具函数
// draw_overlay.go 实现检测框渲染、标签、HUD、PiP、Proximity 等高层可视化
package utils

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/DavidSche/raven-go/pkg/types"
)

// DrawDetectionsWithConfig 使用配置绘制检测结果
func DrawDetectionsWithConfig(img draw.Image, detections []Detection, cfg *DrawConfig) {
	DrawDetectionsWithStyle(img, detections, cfg, DrawStyle{Alpha: 1.0})
}

// DrawDetectionsWithStyle 使用配置和样式绘制检测结果
func DrawDetectionsWithStyle(img draw.Image, detections []Detection, cfg *DrawConfig, style DrawStyle) {
	if cfg == nil {
		cfg = DefaultDrawConfig()
	}
	if style.Alpha <= 0 {
		style.Alpha = 1.0
	}

	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	for _, det := range detections {
		box := det.GetBox()

		x1 := max(0, min(box.Min.X, w-1))
		y1 := max(0, min(box.Min.Y, h-1))
		x2 := max(0, min(box.Max.X, w-1))
		y2 := max(0, min(box.Max.Y, h-1))

		boxWidth := x2 - x1
		boxHeight := y2 - y1
		if boxWidth < cfg.MinBoxSize || boxHeight < cfg.MinBoxSize {
			continue
		}

		clampedBox := image.Rect(x1, y1, x2, y2)

		className := det.GetClassName()
		score := det.GetScore()
		trackID := det.GetTrackID()

		// 选色
		var c color.RGBA
		if style.ColorOverride != nil {
			c = *style.ColorOverride
		} else if cfg.DrawProximity {
			c = proximityColor(det, cfg)
		} else {
			baseColors := []color.RGBA{
				{R: 0, G: 255, B: 0, A: 255},
				{R: 0, G: 255, B: 255, A: 255},
			}
			if trackID > 0 {
				c = baseColors[0]
			} else {
				c = baseColors[1]
			}
		}

		// 应用透明度（混合到灰色背景）
		if style.Alpha < 1.0 {
			a := style.Alpha
			c.R = uint8(float64(c.R) * a)
			c.G = uint8(float64(c.G) * a)
			c.B = uint8(float64(c.B) * a)
		}

		if cfg.DrawBbox {
			// OBB：恰好四顶点时优先画旋转四边形（与前端 overlay 的 corners.length===4 对齐）；否则回退水平框
			if obb, ok := det.(OBBDetection); ok && len(obb.GetCorners()) == 4 {
				drawRotatedQuad(img, cornersToPoints(obb.GetCorners()), c, cfg.LineThickness, style.Dashed)
			} else if style.Dashed {
				drawDashedRectangle(img, clampedBox, c, cfg.LineThickness)
			} else {
				drawRectangle(img, clampedBox, c, cfg.LineThickness)
			}
		}

		if cfg.DrawLabel {
			label := ""
			if trackID > 0 {
				label = fmt.Sprintf("#%d", trackID)
			}
			if cfg.DrawConfidence && score > 0 {
				if label != "" {
					label = fmt.Sprintf("%s %.2f", label, score)
				} else {
					label = fmt.Sprintf("%s %.2f", className, score)
				}
			} else if label == "" {
				label = className
			}
			if cfg.DrawProximity {
				if pct := getProximityPctFromDet(det); pct >= 0 {
					label = fmt.Sprintf("%s %d%%", label, pct)
				}
			}
			label += style.LabelSuffix

			textY := y1 - 5
			if textY < 15 {
				textY = y2 + 15
			}
			DrawText(img, label, image.Pt(x1+2, textY), c)
		}

		if poseDet, ok := det.(PoseDetection); ok {
			keyPoints := poseDet.GetKeyPoints()
			if len(keyPoints) > 0 {
				if cfg.DrawSkeleton {
					DrawSkeleton(img, keyPoints, cfg.KeyPointThresh)
				}
				if cfg.DrawKeyPoints {
					DrawKeyPoints(img, keyPoints, cfg.KeyPointRadius, cfg.KeyPointThresh)
				}
			}
		}
	}
}

// DrawDetections 使用默认配置绘制检测结果
func DrawDetections(img draw.Image, detections []Detection) {
	DrawDetectionsWithConfig(img, detections, DefaultDrawConfig())
}

// DrawBoundingBoxes 绘制检测框
func DrawBoundingBoxes(img draw.Image, detections []Detection, cfg *DrawConfig) {
	if cfg == nil {
		cfg = DefaultDrawConfig()
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	for _, det := range detections {
		box := det.GetBox()
		x1 := max(0, min(box.Min.X, w-1))
		y1 := max(0, min(box.Min.Y, h-1))
		x2 := max(0, min(box.Max.X, w-1))
		y2 := max(0, min(box.Max.Y, h-1))

		boxWidth := x2 - x1
		boxHeight := y2 - y1
		if boxWidth < cfg.MinBoxSize || boxHeight < cfg.MinBoxSize {
			continue
		}

		trackID := det.GetTrackID()
		scenarioIDs := det.GetScenarioIDs()
		var c color.RGBA
		if len(scenarioIDs) > 0 {
			idx := 0
			for _, b := range scenarioIDs[0] {
				idx += int(b)
			}
			c = ScenarioPalette[idx%len(ScenarioPalette)]
		} else if trackID > 0 {
			c = color.RGBA{R: 0, G: 255, B: 0, A: 255}
		} else {
			c = color.RGBA{R: 0, G: 255, B: 255, A: 255}
		}
		// OBB：恰好四顶点时优先画旋转四边形（与前端 overlay 的 corners.length===4 对齐）；否则回退水平框
		if obb, ok := det.(OBBDetection); ok && len(obb.GetCorners()) == 4 {
			drawRotatedQuad(img, cornersToPoints(obb.GetCorners()), c, cfg.LineThickness, false)
		} else {
			drawRectangle(img, image.Rect(x1, y1, x2, y2), c, cfg.LineThickness)
		}
	}
}

// cornersToPoints 将 OBB 像素顶点转为 image.Point 列表
func cornersToPoints(corners []types.Corner) []image.Point {
	pts := make([]image.Point, len(corners))
	for i, c := range corners {
		pts[i] = image.Point{X: c.X, Y: c.Y}
	}
	return pts
}

// DrawLabels 绘制检测标签
func DrawLabels(img draw.Image, detections []Detection, cfg *DrawConfig) {
	if cfg == nil {
		cfg = DefaultDrawConfig()
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	for _, det := range detections {
		box := det.GetBox()
		x1 := max(0, min(box.Min.X, w-1))
		y1 := max(0, min(box.Min.Y, h-1))
		x2 := max(0, min(box.Max.X, w-1))

		boxWidth := x2 - x1
		if boxWidth < cfg.MinBoxSize {
			continue
		}

		className := det.GetClassName()
		score := det.GetScore()
		trackID := det.GetTrackID()

		label := ""
		if trackID > 0 {
			label = fmt.Sprintf("#%d", trackID)
		}
		if cfg.DrawConfidence && score > 0 {
			if label != "" {
				label = fmt.Sprintf("%s %.2f", label, score)
			} else {
				label = fmt.Sprintf("%s %.2f", className, score)
			}
		} else if label == "" {
			label = className
		}

		textY := y1 - 5
		if textY < 15 {
			textY = box.Max.Y + 15
		}

		var c color.RGBA
		if trackID > 0 {
			c = color.RGBA{R: 0, G: 255, B: 0, A: 255}
		} else {
			c = color.RGBA{R: 0, G: 255, B: 255, A: 255}
		}
		DrawText(img, label, image.Pt(x1+2, textY), c)
	}
}

// DrawMasks 绘制分割掩码
func DrawMasks(img draw.Image, detections []Detection, _ *DrawConfig) {
	for _, det := range detections {
		if maskDet, ok := det.(MaskDetection); ok {
			mask := maskDet.GetMask()
			if mask != nil {
				DrawMask(img, mask, 0.5, color.RGBA{R: 0, G: 255, B: 0, A: 128})
			}
		}
	}
}

// DrawSkeletons 绘制骨架
func DrawSkeletons(img draw.Image, detections []Detection, cfg *DrawConfig) {
	if cfg == nil {
		cfg = DefaultDrawConfig()
	}
	for _, det := range detections {
		if poseDet, ok := det.(PoseDetection); ok {
			keyPoints := poseDet.GetKeyPoints()
			if len(keyPoints) > 0 {
				DrawSkeleton(img, keyPoints, cfg.KeyPointThresh)
				if cfg.DrawKeyPoints {
					DrawKeyPoints(img, keyPoints, cfg.KeyPointRadius, cfg.KeyPointThresh)
				}
			}
		}
	}
}

// DrawTrajectories 绘制轨迹
func DrawTrajectories(img draw.Image, detections []Detection, _ *DrawConfig) {
	for _, det := range detections {
		if trailDet, ok := det.(TrailDetection); ok {
			history := trailDet.GetTrail()
			if len(history) > 1 {
				DrawTrackTrail(img, history, color.RGBA{R: 255, G: 165, B: 0, A: 255})
			}
		}
	}
}

// DrawEvents 事件绘制（当前无实现，保留接口供扩展）
func DrawEvents(img draw.Image, detections []Detection, cfg *DrawConfig) {
}

// --- Proximity 可视化 ---

// proximityColor 根据检测属性的 proximity_color 或 proximity_pct 返回颜色
func proximityColor(det Detection, cfg *DrawConfig) color.RGBA {
	pd, ok := det.(ProximityDetection)
	if !ok || pd.GetAttributes() == nil {
		return color.RGBA{R: 0, G: 255, B: 0, A: 255}
	}
	attrs := pd.GetAttributes()

	if c, ok := attrs["proximity_color"]; ok {
		if s, ok := c.(string); ok {
			return proximityColorFromString(s)
		}
	}

	if v, ok := attrs["proximity_pct"]; ok {
		pct := toProximityInt(v)
		ratio := float64(pct) / 100.0
		if ratio >= cfg.ProximityDangerRatio {
			return color.RGBA{R: 255, G: 0, B: 0, A: 255}
		} else if ratio >= cfg.ProximitySafeRatio {
			return color.RGBA{R: 255, G: 255, B: 0, A: 255}
		}
	}

	return color.RGBA{R: 0, G: 255, B: 0, A: 255}
}

// proximityColorFromString 将颜色名映射到 RGBA
func proximityColorFromString(s string) color.RGBA {
	switch s {
	case "red":
		return color.RGBA{R: 255, G: 0, B: 0, A: 255}
	case "orange":
		return color.RGBA{R: 255, G: 165, B: 0, A: 255}
	case "yellow":
		return color.RGBA{R: 255, G: 255, B: 0, A: 255}
	case "green":
		return color.RGBA{R: 0, G: 255, B: 0, A: 255}
	default:
		return color.RGBA{R: 0, G: 255, B: 0, A: 255}
	}
}

// getProximityPctFromDet 从检测属性中提取 proximity_pct，不存在则返回 -1
func getProximityPctFromDet(det Detection) int {
	pd, ok := det.(ProximityDetection)
	if !ok || pd.GetAttributes() == nil {
		return -1
	}
	v, ok := pd.GetAttributes()["proximity_pct"]
	if !ok {
		return -1
	}
	return toProximityInt(v)
}

// toProximityInt 将 any 类型转换为 int
func toProximityInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case float32:
		return int(n)
	}
	return 0
}

// DrawProximityHUD 在左上角绘制 HUD 面板，显示 Proximity 信息
func DrawProximityHUD(img draw.Image, detections []Detection, cfg *DrawConfig) {
	if !cfg.DrawProximityHUD {
		return
	}

	type proxEntry struct {
		className    string
		proximityPct int
		color        color.RGBA
	}
	entries := make([]proxEntry, 0, len(detections))

	for _, det := range detections {
		pct := getProximityPctFromDet(det)
		if pct < 0 {
			continue
		}
		c := proximityColor(det, cfg)
		entries = append(entries, proxEntry{
			className:    det.GetClassName(),
			proximityPct: pct,
			color:        c,
		})
	}

	if len(entries) == 0 {
		return
	}

	panelW := 280
	panelH := 30 + len(entries)*22
	panelX := 10
	panelY := 10

	// 背景
	for y := panelY; y < panelY+panelH; y++ {
		for x := panelX; x < panelX+panelW; x++ {
			if x < img.Bounds().Dx() && y < img.Bounds().Dy() {
				img.Set(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 180})
			}
		}
	}

	// 标题
	DrawText(img, "DETECTION TARGETS (HUD)", image.Pt(panelX+8, panelY+20), color.RGBA{R: 255, G: 255, B: 255, A: 255})

	// 条目
	for i, e := range entries {
		y := panelY + 38 + i*22
		// 颜色点
		for dx := 0; dx < 8; dx++ {
			for dy := 0; dy < 8; dy++ {
				img.Set(panelX+8+dx, y+dy, e.color)
			}
		}
		text := fmt.Sprintf("%s: %d%% Proximity", e.className, e.proximityPct)
		DrawText(img, text, image.Pt(panelX+22, y+10), e.color)
	}
}

// DrawDepthPiP 在右下角绘制 PiP 深度图覆盖层
func DrawDepthPiP(img draw.Image, depthMap []float32, depthW, depthH int, minDepth, maxDepth float32, scale float64) {
	if len(depthMap) == 0 || depthW == 0 || depthH == 0 {
		return
	}

	bounds := img.Bounds()
	frameW := bounds.Dx()
	frameH := bounds.Dy()

	pipW := int(float64(depthW) * scale)
	pipH := int(float64(depthH) * scale)
	if pipW < 10 || pipH < 10 {
		return
	}

	if pipW > frameW/2 {
		pipW = frameW / 2
	}
	if pipH > frameH/2 {
		pipH = frameH / 2
	}

	pipX := frameW - pipW - 10
	pipY := frameH - pipH - 10

	depthRange := maxDepth - minDepth
	if depthRange < 1e-5 {
		depthRange = 1e-5
	}

	// 边框
	borderC := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	for x := pipX - 1; x <= pipX+pipW; x++ {
		if x >= 0 && x < frameW {
			if pipY-1 >= 0 && pipY-1 < frameH {
				img.Set(x, pipY-1, borderC)
			}
			if pipY+pipH < frameH {
				img.Set(x, pipY+pipH, borderC)
			}
		}
	}
	for y := pipY - 1; y <= pipY+pipH; y++ {
		if y >= 0 && y < frameH {
			if pipX-1 >= 0 && pipX-1 < frameW {
				img.Set(pipX-1, y, borderC)
			}
			if pipX+pipW < frameW {
				img.Set(pipX+pipW, y, borderC)
			}
		}
	}

	// 绘制深度图像素
	for py := 0; py < pipH; py++ {
		for px := 0; px < pipW; px++ {
			dx := px * depthW / pipW
			dy := py * depthH / pipH
			if dx >= depthW || dy >= depthH {
				continue
			}

			d := depthMap[dy*depthW+dx]
			norm := float64((d - minDepth) / depthRange)
			if norm < 0 {
				norm = 0
			}
			if norm > 1 {
				norm = 1
			}

			var r, g, b uint8
			if norm < 0.25 {
				r = 0
				g = uint8(norm * 4 * 255)
				b = 255
			} else if norm < 0.5 {
				r = 0
				g = 255
				b = uint8((1 - (norm-0.25)*4) * 255)
			} else if norm < 0.75 {
				r = uint8((norm - 0.5) * 4 * 255)
				g = 255
				b = 0
			} else {
				r = 255
				g = uint8((1 - (norm-0.75)*4) * 255)
				b = 0
			}

			fx := pipX + px
			fy := pipY + py
			if fx >= 0 && fx < frameW && fy >= 0 && fy < frameH {
				img.Set(fx, fy, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
}
