// Package tracker 提供多目标跟踪的统一接口和实现
package tracker

import (
	"time"
	"unsafe"

	"github.com/DavidSche/raven-go/pkg/types"
)

// TrackState 轨迹状态
type TrackState int

const (
	TrackNew     TrackState = iota // 新建，尚未激活
	TrackTracked                   // 已激活，正在跟踪
	TrackLost                      // 丢失，等待重激活
	TrackRemoved                   // 已移除
)

func (s TrackState) String() string {
	switch s {
	case TrackNew:
		return "New"
	case TrackTracked:
		return "Tracked"
	case TrackLost:
		return "Lost"
	case TrackRemoved:
		return "Removed"
	default:
		return "Unknown"
	}
}

// BoundingBox 跟踪器内部使用的边界框（浮点精度）
type BoundingBox struct {
	X, Y, W, H float32
}

func (b BoundingBox) X1() float32   { return b.X }
func (b BoundingBox) Y1() float32   { return b.Y }
func (b BoundingBox) X2() float32   { return b.X + b.W }
func (b BoundingBox) Y2() float32   { return b.Y + b.H }
func (b BoundingBox) CX() float32   { return b.X + b.W/2 }
func (b BoundingBox) CY() float32   { return b.Y + b.H/2 }
func (b BoundingBox) Area() float32 { return b.W * b.H }

// ToImageRect 转换为 types.BoundingBox（整数像素坐标）
func (b BoundingBox) ToImageRect() types.BoundingBox {
	return types.BoundingBox{
		X1: int(b.X),
		Y1: int(b.Y),
		X2: int(b.X + b.W),
		Y2: int(b.Y + b.H),
	}
}

// AspectRatio 宽高比
func (b BoundingBox) AspectRatio() float32 {
	if b.H == 0 {
		return 0
	}
	return b.W / b.H
}

// ToTypesBox 转换为 types.BoundingBox
func (b BoundingBox) ToTypesBox() types.BoundingBox {
	return types.BoundingBox{
		X1: int(b.X1()),
		Y1: int(b.Y1()),
		X2: int(b.X2()),
		Y2: int(b.Y2()),
	}
}

// FromDetectionBox 从 image.Rectangle 创建 BoundingBox
func FromDetectionBox(minX, minY, maxX, maxY int) BoundingBox {
	return BoundingBox{
		X: float32(minX),
		Y: float32(minY),
		W: float32(maxX - minX),
		H: float32(maxY - minY),
	}
}

// FrameContext 帧上下文 — 封装帧相关信息
// 不直接持有 image.Image，避免 GC 压力
// 需要图像的算法（ReID/CMC）通过回调或接口获取
type FrameContext struct {
	PTS       time.Duration  // 帧时间戳
	Timestamp time.Time      // 帧绝对时间戳，用于轨迹 LastSeen 计算
	Width     int            // 帧宽度
	Height    int            // 帧高度
	FrameData unsafe.Pointer // 可选，由 Runtime 管理的帧数据
}

// Tracker 跟踪器接口 — 所有跟踪算法的统一抽象
type Tracker interface {
	// Update 使用帧上下文和检测结果更新跟踪状态
	Update(ctx *FrameContext, detections []*types.Detection) []*types.Detection

	// Reset 重置跟踪器状态
	Reset()

	// Metrics 获取运行时指标
	Metrics() TrackerMetrics

	// FrameID 获取当前帧ID
	FrameID() int
}

// Config 跟踪器通用配置
type Config struct {
	Algorithm            string  `json:"algorithm" yaml:"algorithm"`
	FrameRate            int     `json:"frame_rate" yaml:"frame_rate"`
	TrackBuffer          int     `json:"track_buffer" yaml:"track_buffer"`
	TrackThresh          float32 `json:"track_thresh" yaml:"track_thresh"`
	HighThresh           float32 `json:"high_thresh" yaml:"high_thresh"`
	MatchThresh          float32 `json:"match_thresh" yaml:"match_thresh"`
	MinConsecutiveFrames int     `json:"min_consecutive_frames" yaml:"min_consecutive_frames"`

	// Kalman 噪声参数
	StdWeightPosition float64 `json:"std_weight_position" yaml:"std_weight_position"`
	StdWeightVelocity float64 `json:"std_weight_velocity" yaml:"std_weight_velocity"`
}

// DefaultConfig 返回默认配置（ByteTrack 参数）
func DefaultConfig() Config {
	return Config{
		Algorithm:            "bytetrack",
		FrameRate:            30,
		TrackBuffer:          30,
		TrackThresh:          0.5,
		HighThresh:           0.6,
		MatchThresh:          0.8,
		MinConsecutiveFrames: 2,
		StdWeightPosition:    1.0 / 20,
		StdWeightVelocity:    1.0 / 160,
	}
}

// NewTracker 根据配置创建跟踪器实例
func NewTracker(cfg Config) Tracker {
	switch cfg.Algorithm {
	case "bytetrack", "":
		return NewByteTracker(cfg)
	default:
		return NewByteTracker(cfg)
	}
}
