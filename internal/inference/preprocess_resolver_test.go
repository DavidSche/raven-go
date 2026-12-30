package inference

import (
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
)

// ──────────────────────────────────────────────────────────────────────────
// parseInterpolation
// ──────────────────────────────────────────────────────────────────────────

func TestParseInterpolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  vision.InterpolationType
		ok    bool
	}{
		{"bilinear", "bilinear", vision.InterpolationBilinear, true},
		{"nearest", "nearest", vision.InterpolationNearestNeighbor, true},
		{"area", "area", vision.InterpolationArea, true},
		{"bicubic", "bicubic", vision.InterpolationBicubic, true},
		{"lanczos4", "lanczos4", vision.InterpolationLanczos4, true},
		{"case insensitive", "BILINEAR", vision.InterpolationBilinear, true},
		{"case insensitive mixed", "Nearest", vision.InterpolationNearestNeighbor, true},
		{"empty string", "", 0, false},
		{"unknown value", "unknown", 0, false},
		{"misspelled", "bilinearr", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseInterpolation(tt.input)
			if ok != tt.ok {
				t.Errorf("parseInterpolation(%q) ok = %v, want %v", tt.input, ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("parseInterpolation(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// parseLetterboxAlign
// ──────────────────────────────────────────────────────────────────────────

func TestParseLetterboxAlign(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  vision.LetterBoxAlign
		ok    bool
	}{
		{"center", "center", vision.LetterBoxCenter, true},
		{"top_left", "top_left", vision.LetterBoxTopLeft, true},
		{"case insensitive", "CENTER", vision.LetterBoxCenter, true},
		{"case insensitive top left", "Top_Left", vision.LetterBoxTopLeft, true},
		{"empty", "", 0, false},
		{"unknown", "bottom_right", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseLetterboxAlign(tt.input)
			if ok != tt.ok {
				t.Errorf("parseLetterboxAlign(%q) ok = %v, want %v", tt.input, ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("parseLetterboxAlign(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// parseNormalizeMethod
// ──────────────────────────────────────────────────────────────────────────

func TestParseNormalizeMethod(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  vision.NormalizeMethod
		ok    bool
	}{
		{"divide_255", "divide_255", vision.NormalizeDivideBy255, true},
		{"imagenet", "imagenet", vision.NormalizeImageNet, true},
		{"custom", "custom", vision.NormalizeCustom, true},
		{"case insensitive", "DIVIDE_255", vision.NormalizeDivideBy255, true},
		{"empty", "", 0, false},
		{"unknown", "unknown", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseNormalizeMethod(tt.input)
			if ok != tt.ok {
				t.Errorf("parseNormalizeMethod(%q) ok = %v, want %v", tt.input, ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("parseNormalizeMethod(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// ResolvePreprocessConfig
// ──────────────────────────────────────────────────────────────────────────

var defaultFallback = vision.PreprocessConfig{
	Interpolation:   vision.InterpolationBilinear,
	LetterBoxColor:  [3]uint8{114, 114, 114},
	LetterBoxAlign:  vision.LetterBoxCenter,
	NormalizeMethod: vision.NormalizeDivideBy255,
	NormalizeMean:   [3]float32{0, 0, 0},
	NormalizeStd:    [3]float32{1, 1, 1},
}

func TestResolvePreprocessConfig_AllDefaults(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{}
	result := ResolvePreprocessConfig(cfg, defaultFallback)

	if result.Interpolation != vision.InterpolationBilinear {
		t.Errorf("Interpolation = %v, want Bilinear", result.Interpolation)
	}
	if result.LetterBoxColor != [3]uint8{114, 114, 114} {
		t.Errorf("LetterBoxColor = %v", result.LetterBoxColor)
	}
	if result.LetterBoxAlign != vision.LetterBoxCenter {
		t.Errorf("LetterBoxAlign = %v", result.LetterBoxAlign)
	}
	if result.NormalizeMethod != vision.NormalizeDivideBy255 {
		t.Errorf("NormalizeMethod = %v", result.NormalizeMethod)
	}
	if result.NormalizeMean != [3]float32{0, 0, 0} {
		t.Errorf("NormalizeMean = %v", result.NormalizeMean)
	}
	if result.NormalizeStd != [3]float32{1, 1, 1} {
		t.Errorf("NormalizeStd = %v", result.NormalizeStd)
	}
}

func TestResolvePreprocessConfig_OverridesAll(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		Interpolation:   "bicubic",
		LetterboxColor:  [3]uint8{128, 128, 128},
		LetterboxAlign:  "top_left",
		NormalizeMethod: "imagenet",
		NormalizeMean:   [3]float32{0.485, 0.456, 0.406},
		NormalizeStd:    [3]float32{0.229, 0.224, 0.225},
	}
	result := ResolvePreprocessConfig(cfg, defaultFallback)

	if result.Interpolation != vision.InterpolationBicubic {
		t.Errorf("Interpolation = %v, want Bicubic", result.Interpolation)
	}
	if result.LetterBoxColor != [3]uint8{128, 128, 128} {
		t.Errorf("LetterBoxColor = %v", result.LetterBoxColor)
	}
	if result.LetterBoxAlign != vision.LetterBoxTopLeft {
		t.Errorf("LetterBoxAlign = %v", result.LetterBoxAlign)
	}
	if result.NormalizeMethod != vision.NormalizeImageNet {
		t.Errorf("NormalizeMethod = %v", result.NormalizeMethod)
	}
	if result.NormalizeMean != [3]float32{0.485, 0.456, 0.406} {
		t.Errorf("NormalizeMean = %v", result.NormalizeMean)
	}
	if result.NormalizeStd != [3]float32{0.229, 0.224, 0.225} {
		t.Errorf("NormalizeStd = %v", result.NormalizeStd)
	}
}

func TestResolvePreprocessConfig_InvalidParseFallsBack(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		Interpolation:   "not-a-real-method",
		LetterboxAlign:  "nowhere",
		NormalizeMethod: "magic",
	}
	result := ResolvePreprocessConfig(cfg, defaultFallback)

	// All should fall back to the default fallback values
	if result.Interpolation != vision.InterpolationBilinear {
		t.Errorf("Interpolation should fallback to Bilinear, got %v", result.Interpolation)
	}
	if result.LetterBoxAlign != vision.LetterBoxCenter {
		t.Errorf("LetterBoxAlign should fallback to Center, got %v", result.LetterBoxAlign)
	}
	if result.NormalizeMethod != vision.NormalizeDivideBy255 {
		t.Errorf("NormalizeMethod should fallback to DivideBy255, got %v", result.NormalizeMethod)
	}
}

func TestResolvePreprocessConfig_PartialOverrides(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		Interpolation: "lanczos4",
		// LetterBoxColor, LetterBoxAlign, NormalizeMethod left default (zero values)
	}
	result := ResolvePreprocessConfig(cfg, defaultFallback)

	if result.Interpolation != vision.InterpolationLanczos4 {
		t.Errorf("Interpolation = %v, want Lanczos4", result.Interpolation)
	}
	// Others should stay at fallback
	if result.LetterBoxAlign != vision.LetterBoxCenter {
		t.Errorf("LetterBoxAlign should be fallback Center, got %v", result.LetterBoxAlign)
	}
}

func TestResolvePreprocessConfig_ZeroLetterboxColorIsSkipped(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		LetterboxColor: [3]uint8{0, 0, 0}, // zero value — should be skipped
	}
	fallback := defaultFallback
	fallback.LetterBoxColor = [3]uint8{114, 114, 114}

	result := ResolvePreprocessConfig(cfg, fallback)
	if result.LetterBoxColor != [3]uint8{114, 114, 114} {
		t.Errorf("LetterBoxColor should stay at fallback when zero, got %v", result.LetterBoxColor)
	}
}

func TestResolvePreprocessConfig_ZeroNormalizeMeanStdIsSkipped(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		NormalizeMean: [3]float32{0, 0, 0}, // zero value
		NormalizeStd:  [3]float32{0, 0, 0}, // zero value
	}
	fallback := defaultFallback
	fallback.NormalizeMean = [3]float32{0.485, 0.456, 0.406}
	fallback.NormalizeStd = [3]float32{0.229, 0.224, 0.225}

	result := ResolvePreprocessConfig(cfg, fallback)
	if result.NormalizeMean != [3]float32{0.485, 0.456, 0.406} {
		t.Errorf("NormalizeMean should stay at fallback when zero, got %v", result.NormalizeMean)
	}
	if result.NormalizeStd != [3]float32{0.229, 0.224, 0.225} {
		t.Errorf("NormalizeStd should stay at fallback when zero, got %v", result.NormalizeStd)
	}
}
