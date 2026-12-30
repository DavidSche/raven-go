// Package utils 提供通用工具函数
// draw_pose.go 实现姿态关键点与骨架绘制
package utils

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/DavidSche/raven-go/pkg/types"
)

// COCO 17 关键点骨架连线定义
// 索引对应 COCO 格式：0-鼻子, 1-左眼, 2-右眼, 3-左耳, 4-右耳,
// 5-左肩, 6-右肩, 7-左肘, 8-右肘, 9-左手腕, 10-右手腕,
// 11-左髋, 12-右髋, 13-左膝, 14-右膝, 15-左脚踝, 16-右脚踝
var cocoSkeleton = [][2]int{
	{0, 1}, {0, 2}, {1, 3}, {2, 4},
	{5, 6}, {5, 7}, {7, 9}, {6, 8}, {8, 10},
	{5, 11}, {6, 12}, {11, 13}, {13, 15}, {12, 14}, {14, 16},
	{11, 12},
}

// 骨架连线颜色（按身体部位分组）
var skeletonColors = []color.RGBA{
	{R: 255, G: 0, B: 0, A: 255},   // 头部（红色）
	{R: 0, G: 255, B: 0, A: 255},   // 躯干（绿色）
	{R: 0, G: 0, B: 255, A: 255},   // 左臂（蓝色）
	{R: 255, G: 255, B: 0, A: 255}, // 右臂（黄色）
	{R: 255, G: 0, B: 255, A: 255}, // 左腿（紫色）
	{R: 0, G: 255, B: 255, A: 255}, // 右腿（青色）
	{R: 255, G: 165, B: 0, A: 255}, // 髋部（橙色）
}

// 关键点颜色（按索引分组）
var keyPointColors = []color.RGBA{
	{R: 255, G: 0, B: 0, A: 255},   // 0-4 头部（红色）
	{R: 0, G: 255, B: 0, A: 255},   // 5-6 肩部（绿色）
	{R: 0, G: 0, B: 255, A: 255},   // 7-8 肘部（蓝色）
	{R: 255, G: 255, B: 0, A: 255}, // 9-10 手腕（黄色）
	{R: 255, G: 0, B: 255, A: 255}, // 11-12 髋部（紫色）
	{R: 0, G: 255, B: 255, A: 255}, // 13-14 膝盖（青色）
	{R: 255, G: 165, B: 0, A: 255}, // 15-16 脚踝（橙色）
}

// getKeyPointColor 根据关键点索引返回对应的颜色
func getKeyPointColor(idx int) color.RGBA {
	if idx < 5 {
		return keyPointColors[0]
	} else if idx < 7 {
		return keyPointColors[1]
	} else if idx < 9 {
		return keyPointColors[2]
	} else if idx < 11 {
		return keyPointColors[3]
	} else if idx < 13 {
		return keyPointColors[4]
	} else if idx < 15 {
		return keyPointColors[5]
	}
	return keyPointColors[6]
}

// getSkeletonColor 根据连线索引返回对应的骨架颜色
func getSkeletonColor(connIdx int) color.RGBA {
	if connIdx < 4 {
		return skeletonColors[0]
	} else if connIdx < 5 {
		return skeletonColors[1]
	} else if connIdx < 7 {
		return skeletonColors[2]
	} else if connIdx < 9 {
		return skeletonColors[3]
	} else if connIdx < 11 {
		return skeletonColors[4]
	} else if connIdx < 15 {
		return skeletonColors[5]
	}
	return skeletonColors[6]
}

// CountDrawableKeyPoints 统计可绘制的关键点数量
func CountDrawableKeyPoints(keyPoints []types.KeyPoint, thresh float32, bounds image.Rectangle) (drawable, lowScore, outOfBounds int) {
	for _, kp := range keyPoints {
		if kp.Score < thresh {
			lowScore++
			continue
		}
		if kp.X < bounds.Min.X || kp.X >= bounds.Max.X || kp.Y < bounds.Min.Y || kp.Y >= bounds.Max.Y {
			outOfBounds++
			continue
		}
		drawable++
	}
	return
}

// DrawKeyPoints 在图像上绘制姿态估计的关键点
func DrawKeyPoints(img draw.Image, keyPoints []types.KeyPoint, radius int, thresh float32) int {
	if len(keyPoints) == 0 {
		return 0
	}

	bounds := img.Bounds()
	drawnCount := 0

	for i, kp := range keyPoints {
		if kp.Score < thresh {
			continue
		}

		x := kp.X
		y := kp.Y
		if x < bounds.Min.X || x >= bounds.Max.X || y < bounds.Min.Y || y >= bounds.Max.Y {
			continue
		}

		drawnCount++
		c := getKeyPointColor(i)

		for dx := -radius; dx <= radius; dx++ {
			for dy := -radius; dy <= radius; dy++ {
				px := x + dx
				py := y + dy
				if px >= bounds.Min.X && px < bounds.Max.X && py >= bounds.Min.Y && py < bounds.Max.Y {
					if dx*dx+dy*dy <= radius*radius {
						img.Set(px, py, c)
					}
				}
			}
		}
	}

	return drawnCount
}

// DrawSkeleton 在图像上绘制姿态估计的骨架连线
func DrawSkeleton(img draw.Image, keyPoints []types.KeyPoint, thresh float32) int {
	if len(keyPoints) < 17 {
		return 0
	}

	drawnCount := 0

	for i, conn := range cocoSkeleton {
		p1 := keyPoints[conn[0]]
		p2 := keyPoints[conn[1]]

		if p1.Score < thresh || p2.Score < thresh {
			continue
		}

		drawnCount++
		c := getSkeletonColor(i)
		drawLine(img, image.Pt(p1.X, p1.Y), image.Pt(p2.X, p2.Y), c)
	}

	return drawnCount
}
