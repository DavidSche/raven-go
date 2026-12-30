// Package profile 提供场景预设配置，影响所有子系统（Tracker/Detector/Rules 等）
// Preset 属于产品配置层，不属于算法实现层（pkg/tracker）
package profile

import "github.com/DavidSche/raven-go/pkg/tracker"

// Profile 场景预设配置
type Profile struct {
	Name        string        `json:"name" yaml:"name"`
	DisplayName string        `json:"display_name" yaml:"display_name"`
	Description string        `json:"description" yaml:"description"`
	Tracker     TrackerConfig `json:"tracker" yaml:"tracker"`
}

// TrackerConfig tracker 相关配置
type TrackerConfig struct {
	Algorithm            string  `json:"algorithm" yaml:"algorithm"`
	TrackThresh          float32 `json:"track_thresh" yaml:"track_thresh"`
	HighThresh           float32 `json:"high_thresh" yaml:"high_thresh"`
	MatchThresh          float32 `json:"match_thresh" yaml:"match_thresh"`
	TrackBuffer          int     `json:"track_buffer" yaml:"track_buffer"`
	MinConsecutiveFrames int     `json:"min_consecutive_frames" yaml:"min_consecutive_frames"`
	FrameRate            int     `json:"frame_rate" yaml:"frame_rate"`
	// OC-SORT 专用
	DirectionWeight float32 `json:"direction_weight,omitempty" yaml:"direction_weight,omitempty"`
	DeltaT          int     `json:"delta_t,omitempty" yaml:"delta_t,omitempty"`
}

// ToTrackerConfig 转换为 tracker.Config
func (tc TrackerConfig) ToTrackerConfig() tracker.Config {
	return tracker.Config{
		Algorithm:            tc.Algorithm,
		FrameRate:            tc.FrameRate,
		TrackBuffer:          tc.TrackBuffer,
		TrackThresh:          tc.TrackThresh,
		HighThresh:           tc.HighThresh,
		MatchThresh:          tc.MatchThresh,
		MinConsecutiveFrames: tc.MinConsecutiveFrames,
	}
}

// Presets 内置场景预设
var Presets = map[string]Profile{
	"surveillance": {
		Name:        "surveillance",
		DisplayName: "监控场景",
		Description: "固定摄像头，中等人流，稳定性优先",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.5,
			HighThresh:           0.6,
			MatchThresh:          0.1,
			TrackBuffer:          30,
			MinConsecutiveFrames: 2,
			FrameRate:            25,
		},
	},
	"crowd": {
		Name:        "crowd",
		DisplayName: "密集人群",
		Description: "高密度场景，低阈值 + 长缓冲",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.4,
			HighThresh:           0.5,
			MatchThresh:          0.2,
			TrackBuffer:          45,
			MinConsecutiveFrames: 3,
			FrameRate:            25,
		},
	},
	"vehicle": {
		Name:        "vehicle",
		DisplayName: "车辆跟踪",
		Description: "交通场景，高置信度阈值，短缓冲",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.6,
			HighThresh:           0.7,
			MatchThresh:          0.15,
			TrackBuffer:          20,
			MinConsecutiveFrames: 2,
			FrameRate:            25,
		},
	},
	"fast_motion": {
		Name:        "fast_motion",
		DisplayName: "快速运动",
		Description: "运动剧烈场景，低阈值 + 长缓冲",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.3,
			HighThresh:           0.5,
			MatchThresh:          0.1,
			TrackBuffer:          60,
			MinConsecutiveFrames: 2,
			FrameRate:            30,
		},
	},
	"warehouse": {
		Name:        "warehouse",
		DisplayName: "仓库场景",
		Description: "固定摄像头，人员+叉车混合，中等密度",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.5,
			HighThresh:           0.6,
			MatchThresh:          0.12,
			TrackBuffer:          40,
			MinConsecutiveFrames: 2,
			FrameRate:            25,
		},
	},
	"retail": {
		Name:        "retail",
		DisplayName: "零售场景",
		Description: "顾客跟踪，遮挡频繁，长缓冲",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.4,
			HighThresh:           0.55,
			MatchThresh:          0.15,
			TrackBuffer:          50,
			MinConsecutiveFrames: 3,
			FrameRate:            25,
		},
	},
	"factory": {
		Name:        "factory",
		DisplayName: "工厂场景",
		Description: "固定工位，少目标，高稳定性",
		Tracker: TrackerConfig{
			Algorithm:            "bytetrack",
			TrackThresh:          0.6,
			HighThresh:           0.7,
			MatchThresh:          0.1,
			TrackBuffer:          25,
			MinConsecutiveFrames: 2,
			FrameRate:            25,
		},
	},
}

// GetPreset 获取预设配置，不存在返回 nil
func GetPreset(name string) *Profile {
	if p, ok := Presets[name]; ok {
		return &p
	}
	return nil
}

// ListPresets 列出所有预设名称
func ListPresets() []string {
	names := make([]string, 0, len(Presets))
	for name := range Presets {
		names = append(names, name)
	}
	return names
}

// ResolveTrackerConfig 从预设+用户覆盖解析最终 tracker 配置
// 用户覆盖的值会覆盖预设中的对应字段
func ResolveTrackerConfig(presetName string, overrides *TrackerConfig) tracker.Config {
	base := TrackerConfig{
		Algorithm:            "bytetrack",
		TrackThresh:          0.5,
		HighThresh:           0.6,
		MatchThresh:          0.1,
		TrackBuffer:          30,
		MinConsecutiveFrames: 2,
		FrameRate:            25,
	}

	if p, ok := Presets[presetName]; ok {
		base = p.Tracker
	}

	if overrides != nil {
		if overrides.Algorithm != "" {
			base.Algorithm = overrides.Algorithm
		}
		if overrides.TrackThresh > 0 {
			base.TrackThresh = overrides.TrackThresh
		}
		if overrides.HighThresh > 0 {
			base.HighThresh = overrides.HighThresh
		}
		if overrides.MatchThresh > 0 {
			base.MatchThresh = overrides.MatchThresh
		}
		if overrides.TrackBuffer > 0 {
			base.TrackBuffer = overrides.TrackBuffer
		}
		if overrides.MinConsecutiveFrames > 0 {
			base.MinConsecutiveFrames = overrides.MinConsecutiveFrames
		}
		if overrides.FrameRate > 0 {
			base.FrameRate = overrides.FrameRate
		}
	}

	return base.ToTrackerConfig()
}
