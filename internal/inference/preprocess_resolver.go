package inference

import (
	"strings"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
)

// ResolvePreprocessConfig 将 ModelConfig 中的预处理字段解析为 vision.PreprocessConfig。
// 空值字段使用 fallback（模型默认配置），实现向后兼容。
func ResolvePreprocessConfig(cfg *config.ModelConfig, fallback vision.PreprocessConfig) vision.PreprocessConfig {
	result := fallback
	if cfg.Interpolation != "" {
		if v, ok := parseInterpolation(cfg.Interpolation); ok {
			result.Interpolation = v
		}
	}
	if cfg.LetterboxColor != [3]uint8{0, 0, 0} {
		result.LetterBoxColor = cfg.LetterboxColor
	}
	if cfg.LetterboxAlign != "" {
		if v, ok := parseLetterboxAlign(cfg.LetterboxAlign); ok {
			result.LetterBoxAlign = v
		}
	}
	if cfg.NormalizeMethod != "" {
		if v, ok := parseNormalizeMethod(cfg.NormalizeMethod); ok {
			result.NormalizeMethod = v
		}
	}
	if cfg.NormalizeMean != [3]float32{0, 0, 0} {
		result.NormalizeMean = cfg.NormalizeMean
	}
	if cfg.NormalizeStd != [3]float32{0, 0, 0} {
		result.NormalizeStd = cfg.NormalizeStd
	}
	return result
}

func parseInterpolation(s string) (vision.InterpolationType, bool) {
	switch strings.ToLower(s) {
	case "bilinear":
		return vision.InterpolationBilinear, true
	case "nearest":
		return vision.InterpolationNearestNeighbor, true
	case "area":
		return vision.InterpolationArea, true
	case "bicubic":
		return vision.InterpolationBicubic, true
	case "lanczos4":
		return vision.InterpolationLanczos4, true
	default:
		return 0, false
	}
}

func parseLetterboxAlign(s string) (vision.LetterBoxAlign, bool) {
	switch strings.ToLower(s) {
	case "center":
		return vision.LetterBoxCenter, true
	case "top_left":
		return vision.LetterBoxTopLeft, true
	default:
		return 0, false
	}
}

func parseNormalizeMethod(s string) (vision.NormalizeMethod, bool) {
	switch strings.ToLower(s) {
	case "divide_255":
		return vision.NormalizeDivideBy255, true
	case "imagenet":
		return vision.NormalizeImageNet, true
	case "custom":
		return vision.NormalizeCustom, true
	default:
		return 0, false
	}
}
