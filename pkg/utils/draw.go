// Package utils 提供通用工具函数
// draw.go 定义检测结果可视化绘制的接口与公共类型
//
// 拆分说明（符合规范 9.1 文件大小 < 1000 行 & 规范 9.3 单一职责）：
//   - draw_config.go — DrawConfig 参数解析（约 200 行）
//   - draw_shapes.go  — 基础图元绘制：矩形/虚线/直线/ROI/文字/FPS/掩码/轨迹（约 260 行）
//   - draw_pose.go    — 姿态关键点与骨架绘制（约 180 行）
//   - draw_overlay.go — 检测框渲染、HUD、PiP、Proximity、标签（约 330 行）
package utils

import (
	"image"
	"image/color"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ScenarioPalette 场景调色板，用于按场景着色检测框
var ScenarioPalette = []color.RGBA{
	{R: 0, G: 255, B: 128, A: 255},
	{R: 255, G: 128, B: 0, A: 255},
	{R: 0, G: 180, B: 255, A: 255},
	{R: 255, G: 64, B: 128, A: 255},
	{R: 180, G: 255, B: 0, A: 255},
	{R: 128, G: 64, B: 255, A: 255},
	{R: 255, G: 255, B: 0, A: 255},
	{R: 0, G: 255, B: 255, A: 255},
}

// Detection 检测结果接口
// 定义绘制所需的最小方法集
type Detection interface {
	GetBox() image.Rectangle
	GetClassID() int
	GetClassName() string
	GetScore() float32
	GetTrackID() int
	GetScenarioIDs() []string
}

// PoseDetection 姿态检测结果接口
type PoseDetection interface {
	Detection
	GetKeyPoints() []types.KeyPoint
}

// OBBDetection 旋转检测框结果接口（可选）
// 实现方额外提供 OBB 四顶点（像素坐标）；绘制时优先画旋转四边形，否则回退水平框。
type OBBDetection interface {
	Detection
	GetCorners() []types.Corner
}

// MaskDetection 掩码检测结果接口
type MaskDetection interface {
	Detection
	GetMask() *image.Gray
}

// TrailDetection 轨迹检测结果接口
type TrailDetection interface {
	Detection
	GetTrail() []image.Point
}

// ProximityDetection 距离检测结果接口（可选）
type ProximityDetection interface {
	Detection
	GetAttributes() map[string]any
}
