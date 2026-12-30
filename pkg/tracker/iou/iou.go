// Package iou 提供 IoU 计算接口和实现
package iou

import "github.com/DavidSche/raven-go/pkg/tracker"

// IoUMetric IoU 计算接口
type IoUMetric interface {
	// Compute 计算两组边界框之间的 IoU 距离矩阵
	// 返回距离矩阵 [len(boxes1)][len(boxes2)]，值越小越匹配
	// 距离 = 1 - IoU
	Compute(boxes1, boxes2 []tracker.BoundingBox) [][]float32
}

// StandardIoU 标准 IoU 实现
type StandardIoU struct{}

// NewStandardIoU 创建标准 IoU 计算器
func NewStandardIoU() *StandardIoU {
	return &StandardIoU{}
}

// Compute 计算标准 IoU 距离矩阵
func (s *StandardIoU) Compute(boxes1, boxes2 []tracker.BoundingBox) [][]float32 {
	if len(boxes1) == 0 || len(boxes2) == 0 {
		return nil
	}

	dist := make([][]float32, len(boxes1))
	for i := range dist {
		dist[i] = make([]float32, len(boxes2))
	}

	for i, a := range boxes1 {
		for j, b := range boxes2 {
			dist[i][j] = 1.0 - computeIoU(a, b)
		}
	}

	return dist
}

// computeIoU 计算两个边界框的 IoU
func computeIoU(a, b tracker.BoundingBox) float32 {
	iw := min(a.X2(), b.X2()) - max(a.X1(), b.X1())
	if iw <= 0 {
		return 0
	}
	ih := min(a.Y2(), b.Y2()) - max(a.Y1(), b.Y1())
	if ih <= 0 {
		return 0
	}
	inter := iw * ih
	area1 := a.Area()
	area2 := b.Area()
	union := area1 + area2 - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func min(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func max(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
