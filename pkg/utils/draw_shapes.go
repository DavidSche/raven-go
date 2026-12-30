// Package utils 提供通用工具函数
// draw_shapes.go 实现基础图元绘制：矩形、虚线、直线、ROI、文字、FPS、掩码、轨迹
package utils

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// drawRectangle 绘制矩形边框
func drawRectangle(img draw.Image, rect image.Rectangle, c color.RGBA, thickness int) {
	bounds := img.Bounds()
	for t := 0; t < thickness; t++ {
		for x := rect.Min.X; x <= rect.Max.X; x++ {
			if x >= bounds.Min.X && x < bounds.Max.X {
				if rect.Min.Y+t >= bounds.Min.Y && rect.Min.Y+t < bounds.Max.Y {
					img.Set(x, rect.Min.Y+t, c)
				}
				if rect.Max.Y-t >= bounds.Min.Y && rect.Max.Y-t < bounds.Max.Y {
					img.Set(x, rect.Max.Y-t, c)
				}
			}
		}
		for y := rect.Min.Y; y <= rect.Max.Y; y++ {
			if y >= bounds.Min.Y && y < bounds.Max.Y {
				if rect.Min.X+t >= bounds.Min.X && rect.Min.X+t < bounds.Max.X {
					img.Set(rect.Min.X+t, y, c)
				}
				if rect.Max.X-t >= bounds.Min.X && rect.Max.X-t < bounds.Max.X {
					img.Set(rect.Max.X-t, y, c)
				}
			}
		}
	}
}

// drawDashedRectangle 绘制虚线矩形边框（用于预测框）
// 每 dashLen 像素画线，每 dashGap 像素跳过
func drawDashedRectangle(img draw.Image, rect image.Rectangle, c color.RGBA, thickness int) {
	const dashLen = 6
	const dashGap = 4
	bounds := img.Bounds()

	setPixel := func(x, y int) {
		if x >= bounds.Min.X && x < bounds.Max.X && y >= bounds.Min.Y && y < bounds.Max.Y {
			img.Set(x, y, c)
		}
	}

	for t := 0; t < thickness; t++ {
		// 上边
		for x := rect.Min.X; x <= rect.Max.X; x++ {
			if ((x - rect.Min.X) % (dashLen + dashGap)) < dashLen {
				setPixel(x, rect.Min.Y+t)
			}
		}
		// 下边
		for x := rect.Min.X; x <= rect.Max.X; x++ {
			if ((x - rect.Min.X) % (dashLen + dashGap)) < dashLen {
				setPixel(x, rect.Max.Y-t)
			}
		}
		// 左边
		for y := rect.Min.Y; y <= rect.Max.Y; y++ {
			if ((y - rect.Min.Y) % (dashLen + dashGap)) < dashLen {
				setPixel(rect.Min.X+t, y)
			}
		}
		// 右边
		for y := rect.Min.Y; y <= rect.Max.Y; y++ {
			if ((y - rect.Min.Y) % (dashLen + dashGap)) < dashLen {
				setPixel(rect.Max.X-t, y)
			}
		}
	}
}

// drawDashedLine 绘制虚线线段（dashLen=6, dashGap=4，与 drawDashedRectangle 同参数）
// 沿 p1→p2 步进，按像素距离取模落笔，用于旋转四边形（OBB）的虚线边。
func drawDashedLine(img draw.Image, p1, p2 image.Point, c color.Color) {
	const dashLen = 6
	const dashGap = 4
	period := dashLen + dashGap

	dx := p2.X - p1.X
	dy := p2.Y - p1.Y
	steps := Abs(dx)
	if Abs(dy) > steps {
		steps = Abs(dy)
	}
	if steps == 0 {
		return
	}

	bounds := img.Bounds()
	for i := 0; i <= steps; i++ {
		if i%period >= dashLen {
			continue
		}
		x := p1.X + dx*i/steps
		y := p1.Y + dy*i/steps
		if x >= bounds.Min.X && x < bounds.Max.X && y >= bounds.Min.Y && y < bounds.Max.Y {
			img.Set(x, y, c)
		}
	}
}

// drawRotatedQuad 绘制旋转四边形边框（OBB 四顶点，像素坐标）
// 顶点顺序需为顺时针或逆时针闭合；支持 thickness 加粗（沿右下方逐次偏移）与虚线。
func drawRotatedQuad(img draw.Image, corners []image.Point, c color.RGBA, thickness int, dashed bool) {
	if len(corners) < 4 {
		return
	}
	if thickness < 1 {
		thickness = 1
	}
	for t := 0; t < thickness; t++ {
		for i := 0; i < 4; i++ {
			p1 := image.Point{X: corners[i].X + t, Y: corners[i].Y + t}
			p2 := image.Point{X: corners[(i+1)%4].X + t, Y: corners[(i+1)%4].Y + t}
			if dashed {
				drawDashedLine(img, p1, p2, c)
			} else {
				drawLine(img, p1, p2, c)
			}
		}
	}
}

// drawLine 使用 Bresenham 算法绘制直线
func drawLine(img draw.Image, p1, p2 image.Point, c color.Color) {
	dx := Abs(p2.X - p1.X)
	dy := Abs(p2.Y - p1.Y)
	sx := 1
	if p1.X >= p2.X {
		sx = -1
	}
	sy := 1
	if p1.Y >= p2.Y {
		sy = -1
	}
	err := dx - dy

	x, y := p1.X, p1.Y
	bounds := img.Bounds()

	for {
		if x >= bounds.Min.X && x < bounds.Max.X && y >= bounds.Min.Y && y < bounds.Max.Y {
			img.Set(x, y, c)
		}
		if x == p2.X && y == p2.Y {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x += sx
		}
		if e2 < dx {
			err += dx
			y += sy
		}
	}
}

// DrawROI 绘制 ROI 多边形区域边界线
func DrawROI(img draw.Image, points []image.Point, c color.RGBA) {
	if len(points) < 3 {
		return
	}
	for i := 0; i < len(points); i++ {
		next := (i + 1) % len(points)
		drawLine(img, points[i], points[next], c)
	}
}

// DrawText 使用 golang.org/x/image/font 库绘制文字
func DrawText(img draw.Image, text string, pos image.Point, c color.Color) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: basicfont.Face7x13,
		Dot: fixed.Point26_6{
			X: fixed.Int26_6(pos.X * 64),
			Y: fixed.Int26_6(pos.Y * 64),
		},
	}
	d.DrawString(text)
}

// DrawFPS 绘制帧率信息
func DrawFPS(img draw.Image, fps float64) {
	text := fmt.Sprintf("FPS: %.1f", fps)
	DrawText(img, text, image.Pt(10, 30), color.RGBA{R: 0, G: 255, B: 0, A: 255})
}

// DrawTimestamp 绘制时间戳
func DrawTimestamp(img draw.Image, timestamp string) {
	bounds := img.Bounds()
	DrawText(img, timestamp, image.Pt(10, bounds.Dy()-10), color.RGBA{R: 255, G: 255, B: 255, A: 255})
}

// DrawMask 以半透明方式将分割掩码叠加到图像上
func DrawMask(img draw.Image, mask *image.Gray, alpha float64, c color.RGBA) {
	if mask == nil {
		return
	}

	bounds := img.Bounds()
	maskBounds := mask.Bounds()

	for y := bounds.Min.Y; y < bounds.Max.Y && y-maskBounds.Min.Y < maskBounds.Dy(); y++ {
		for x := bounds.Min.X; x < bounds.Max.X && x-maskBounds.Min.X < maskBounds.Dx(); x++ {
			maskX := x - maskBounds.Min.X
			maskY := y - maskBounds.Min.Y
			if mask.Pix[maskY*mask.Stride+maskX] > 0 {
				orig := img.At(x, y).(color.RGBA)
				newR := uint8(float64(orig.R)*(1-alpha) + float64(c.R)*alpha)
				newG := uint8(float64(orig.G)*(1-alpha) + float64(c.G)*alpha)
				newB := uint8(float64(orig.B)*(1-alpha) + float64(c.B)*alpha)
				img.Set(x, y, color.RGBA{R: newR, G: newG, B: newB, A: orig.A})
			}
		}
	}
}

// DrawTrackTrail 连接历史位置点形成轨迹线
func DrawTrackTrail(img draw.Image, history []image.Point, c color.RGBA) {
	if len(history) < 2 {
		return
	}
	for i := 1; i < len(history); i++ {
		drawLine(img, history[i-1], history[i], c)
	}
}
