// Package utils 提供通用工具函数
// draw_config.go 实现绘制配置 DrawConfig 与参数解析
package utils

import (
	"encoding/json"
	"image/color"
)

// DrawConfig 绘制配置
// 控制检测框的显示样式
type DrawConfig struct {
	DrawBbox       bool
	DrawLabel      bool
	DrawConfidence bool
	DrawMask       bool
	DrawKeyPoints  bool
	DrawSkeleton   bool
	LineThickness  int
	MinBoxSize     int
	KeyPointRadius int
	KeyPointThresh float32
	FontScale      float64
	EMAAlpha       float64
	EMAMaxAge      int

	// Proximity visualization
	DrawProximity        bool    // draw proximity-colored bounding boxes
	DrawProximityHUD     bool    // draw HUD panel in top-left corner
	DrawDepthPiP         bool    // draw PiP depth map in bottom-right corner
	DepthPiPScale        float64 // PiP scale ratio (default 0.22)
	ProximitySafeRatio   float64 // safe threshold (default 0.15)
	ProximityDangerRatio float64 // danger threshold (default 0.70)

	// Extra holds arbitrary key-value pairs for scenario-specific visualization.
	// New scenario overlays should read from this map instead of adding fields to DrawConfig.
	// Example: Extra["draw_fire_hud"], Extra["draw_perimeter_line"], etc.
	Extra map[string]any
}

// DrawStyle 绘制样式（用于区分确认框和预测框）
type DrawStyle struct {
	// ColorOverride 若非零值，覆盖默认颜色
	ColorOverride *color.RGBA
	// Alpha 透明度 0.0~1.0，1.0 为不透明
	Alpha float64
	// LabelSuffix 标签后缀，预测框可设为 " ~"
	LabelSuffix string
	// Dashed 是否画虚线（每隔 dashGap 像素跳过）
	Dashed bool
}

// PredictedDrawStyle 返回预测框的默认样式（虚线、半透明、标签加 ~）
func PredictedDrawStyle() DrawStyle {
	return DrawStyle{
		Alpha:       0.55,
		LabelSuffix: " ~",
		Dashed:      true,
	}
}

// DefaultDrawConfig 返回默认绘制配置
func DefaultDrawConfig() *DrawConfig {
	return &DrawConfig{
		DrawBbox:       true,
		DrawLabel:      true,
		DrawConfidence: true,
		DrawKeyPoints:  false,
		DrawSkeleton:   false,
		LineThickness:  2,
		MinBoxSize:     30,
		KeyPointRadius: 4,
		KeyPointThresh: 0.5,
	}
}

// DrawConfigFromMap 从动态参数 map 创建 DrawConfig
// 未知键存入 Extra 供场景特定的 overlay 读取
func DrawConfigFromMap(m map[string]any) DrawConfig {
	cfg := DrawConfig{
		DrawBbox:             true,
		DrawLabel:            true,
		DrawConfidence:       true,
		LineThickness:        2,
		MinBoxSize:           10,
		KeyPointRadius:       4,
		KeyPointThresh:       0.5,
		FontScale:            0.45,
		EMAAlpha:             0.75,
		EMAMaxAge:            45,
		DrawProximity:        false,
		DrawProximityHUD:     false,
		DrawDepthPiP:         false,
		DepthPiPScale:        0.22,
		ProximitySafeRatio:   0.15,
		ProximityDangerRatio: 0.70,
		Extra:                make(map[string]any),
	}
	if m == nil {
		return cfg
	}

	// Known boolean fields
	boolFields := map[string]*bool{
		"draw_bbox":          &cfg.DrawBbox,
		"draw_label":         &cfg.DrawLabel,
		"draw_conf":          &cfg.DrawConfidence,
		"draw_mask":          &cfg.DrawMask,
		"draw_keypoints":     &cfg.DrawKeyPoints,
		"draw_skeleton":      &cfg.DrawSkeleton,
		"draw_proximity":     &cfg.DrawProximity,
		"draw_proximity_hud": &cfg.DrawProximityHUD,
		"draw_depth_pip":     &cfg.DrawDepthPiP,
	}
	for key, ptr := range boolFields {
		if v, ok := m[key].(bool); ok {
			*ptr = v
		}
	}

	// Known numeric fields
	if v, ok := toIntFromAny(m["keypoint_radius"]); ok {
		cfg.KeyPointRadius = v
	}
	if v, ok := toFloat32FromAny(m["keypoint_thresh"]); ok {
		cfg.KeyPointThresh = v
	}
	if v, ok := toIntFromAny(m["line_thickness"]); ok {
		cfg.LineThickness = v
	}
	if v, ok := toIntFromAny(m["min_box_size"]); ok {
		cfg.MinBoxSize = v
	}
	if v, ok := toFloat64FromAny(m["font_scale"]); ok {
		cfg.FontScale = v
	}
	if v, ok := toFloat64FromAny(m["ema_alpha"]); ok {
		cfg.EMAAlpha = v
	}
	if v, ok := toIntFromAny(m["ema_max_age"]); ok {
		cfg.EMAMaxAge = v
	}
	if v, ok := toFloat64FromAny(m["depth_pip_scale"]); ok {
		cfg.DepthPiPScale = v
	}
	if v, ok := toFloat64FromAny(m["proximity_safe_ratio"]); ok {
		cfg.ProximitySafeRatio = v
	}
	if v, ok := toFloat64FromAny(m["proximity_danger_ratio"]); ok {
		cfg.ProximityDangerRatio = v
	}

	// Unknown keys go to Extra for scenario-specific overlays
	knownKeys := map[string]bool{
		"draw_bbox": true, "draw_label": true, "draw_conf": true,
		"draw_mask": true, "draw_keypoints": true, "draw_skeleton": true,
		"keypoint_radius": true, "keypoint_thresh": true, "line_thickness": true,
		"min_box_size": true, "font_scale": true, "ema_alpha": true, "ema_max_age": true,
		"draw_proximity": true, "draw_proximity_hud": true, "draw_depth_pip": true,
		"depth_pip_scale": true, "proximity_safe_ratio": true, "proximity_danger_ratio": true,
	}
	for k, v := range m {
		if !knownKeys[k] {
			cfg.Extra[k] = v
		}
	}

	return cfg
}

// GetBool returns a boolean value from Extra, or the default.
func (c *DrawConfig) GetBool(key string, defaultVal bool) bool {
	if v, ok := c.Extra[key].(bool); ok {
		return v
	}
	return defaultVal
}

// GetFloat64 returns a float64 value from Extra, or the default.
func (c *DrawConfig) GetFloat64(key string, defaultVal float64) float64 {
	if v, ok := toFloat64FromAny(c.Extra[key]); ok {
		return v
	}
	return defaultVal
}

// GetInt returns an int value from Extra, or the default.
func (c *DrawConfig) GetInt(key string, defaultVal int) int {
	if v, ok := toIntFromAny(c.Extra[key]); ok {
		return v
	}
	return defaultVal
}

// GetString returns a string value from Extra, or the default.
func (c *DrawConfig) GetString(key string, defaultVal string) string {
	if v, ok := c.Extra[key].(string); ok {
		return v
	}
	return defaultVal
}

// toIntFromAny converts any numeric type to int.
func toIntFromAny(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

// toFloat32FromAny converts any numeric type to float32.
func toFloat32FromAny(v any) (float32, bool) {
	switch n := v.(type) {
	case float32:
		return n, true
	case float64:
		return float32(n), true
	case int:
		return float32(n), true
	}
	return 0, false
}

// toFloat64FromAny converts any numeric type to float64.
func toFloat64FromAny(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	}
	return 0, false
}

// Abs returns the absolute value of x.
func Abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
