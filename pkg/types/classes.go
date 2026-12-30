// Package types 定义系统核心数据类型
// classes.go 定义 COCO 数据集类别和颜色映射
package types

import "image"

// COCOClasses COCO数据集类别列表
// 包含80个常见目标类别
var COCOClasses = []string{
	"person", "bicycle", "car", "motorcycle", "airplane",
	"bus", "train", "truck", "boat", "traffic light",
	"fire hydrant", "stop sign", "parking meter", "bench", "bird",
	"cat", "dog", "horse", "sheep", "cow",
	"elephant", "bear", "zebra", "giraffe", "backpack",
	"umbrella", "handbag", "tie", "suitcase", "frisbee",
	"skis", "snowboard", "sports ball", "kite", "baseball bat",
	"baseball glove", "skateboard", "surfboard", "tennis racket", "bottle",
	"wine glass", "cup", "fork", "knife", "spoon",
	"bowl", "banana", "apple", "sandwich", "orange",
	"broccoli", "carrot", "hot dog", "pizza", "donut",
	"cake", "chair", "couch", "potted plant", "bed",
	"dining table", "toilet", "tv", "laptop", "mouse",
	"remote", "keyboard", "cell phone", "microwave", "oven",
	"toaster", "sink", "refrigerator", "book", "clock",
	"vase", "scissors", "teddy bear", "hair drier", "toothbrush",
}

// GetClassName 根据类别ID获取类别名称
// 参数:
//   - classID: 类别ID（0-79）
//
// 返回:
//   - string: 类别名称，无效ID返回"unknown"
func GetClassName(classID int) string {
	if classID >= 0 && classID < len(COCOClasses) {
		return COCOClasses[classID]
	}
	return "unknown"
}

// Color RGB颜色
// 用于绘制检测结果的颜色
type Color struct {
	R, G, B uint8
}

// ClassColors 类别颜色列表
// 为不同类别分配不同的显示颜色
var ClassColors = []Color{
	{255, 0, 0}, {0, 255, 0}, {0, 0, 255}, {255, 255, 0}, {255, 0, 255},
	{0, 255, 255}, {128, 0, 0}, {0, 128, 0}, {0, 0, 128}, {128, 128, 0},
	{128, 0, 128}, {0, 128, 128}, {64, 0, 0}, {0, 64, 0}, {0, 0, 64},
	{64, 64, 0}, {64, 0, 64}, {0, 64, 64}, {192, 0, 0}, {0, 192, 0},
}

// GetClassColor 根据类别ID获取颜色
// 参数:
//   - classID: 类别ID
//
// 返回:
//   - Color: 对应的颜色，无效ID返回白色
func GetClassColor(classID int) Color {
	if classID >= 0 && classID < len(ClassColors) {
		return ClassColors[classID]
	}
	return Color{255, 255, 255}
}

// Point 二维点
// 表示图像中的坐标点
type Point struct {
	X, Y int
}

// ToImagePoint 转换为标准图像点
func (p Point) ToImagePoint() image.Point {
	return image.Point{X: p.X, Y: p.Y}
}

// Polygon 多边形
// 表示由多个点组成的封闭区域
type Polygon []Point

// Contains 判断点是否在多边形内部
// 使用射线法判断点与多边形的位置关系
// 参数:
//   - point: 待判断的点
//
// 返回:
//   - bool: 点在多边形内部返回true
func (p Polygon) Contains(point Point) bool {
	n := len(p)
	if n < 3 {
		return false
	}

	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		if ((p[i].Y > point.Y) != (p[j].Y > point.Y)) &&
			(point.X < (p[j].X-p[i].X)*(point.Y-p[i].Y)/(p[j].Y-p[i].Y)+p[i].X) {
			inside = !inside
		}
		j = i
	}
	return inside
}
