package distance_estimate

import (
	"encoding/json"
	"testing"
)

func TestDistanceEstimateConfig_DefaultZeroValues(t *testing.T) {
	var cfg DistanceEstimateConfig
	if cfg.Method != "" {
		t.Errorf("Method zero = %q, want empty", cfg.Method)
	}
	if cfg.ScaleFactor != 0 {
		t.Errorf("ScaleFactor zero = %f, want 0", cfg.ScaleFactor)
	}
	if cfg.RefHeightPx != 0 {
		t.Errorf("RefHeightPx zero = %f, want 0", cfg.RefHeightPx)
	}
	if cfg.RefDistanceM != 0 {
		t.Errorf("RefDistanceM zero = %f, want 0", cfg.RefDistanceM)
	}
	if cfg.MaxDistanceM != 0 {
		t.Errorf("MaxDistanceM zero = %f, want 0", cfg.MaxDistanceM)
	}
	if cfg.DepthSampleMethod != "" {
		t.Errorf("DepthSampleMethod zero = %q, want empty", cfg.DepthSampleMethod)
	}
	if cfg.SmoothAlpha != 0 {
		t.Errorf("SmoothAlpha zero = %f, want 0", cfg.SmoothAlpha)
	}
}

func TestDistanceEstimateConfig_JSONRoundtrip(t *testing.T) {
	cfg := DistanceEstimateConfig{
		Method:            "depth",
		ScaleFactor:       1.5,
		RefHeightPx:       150,
		RefDistanceM:      8.0,
		MaxDistanceM:      100,
		DepthSampleMethod: "mean",
		SmoothAlpha:       0.4,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded DistanceEstimateConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.Method != "depth" {
		t.Errorf("Method = %q, want %q", decoded.Method, "depth")
	}
	if decoded.ScaleFactor != 1.5 {
		t.Errorf("ScaleFactor = %f, want 1.5", decoded.ScaleFactor)
	}
	if decoded.RefHeightPx != 150 {
		t.Errorf("RefHeightPx = %f, want 150", decoded.RefHeightPx)
	}
	if decoded.RefDistanceM != 8.0 {
		t.Errorf("RefDistanceM = %f, want 8.0", decoded.RefDistanceM)
	}
	if decoded.MaxDistanceM != 100 {
		t.Errorf("MaxDistanceM = %f, want 100", decoded.MaxDistanceM)
	}
	if decoded.DepthSampleMethod != "mean" {
		t.Errorf("DepthSampleMethod = %q, want %q", decoded.DepthSampleMethod, "mean")
	}
	if decoded.SmoothAlpha != 0.4 {
		t.Errorf("SmoothAlpha = %f, want 0.4", decoded.SmoothAlpha)
	}
}

func TestDistanceEstimateConfig_JSONFieldNames(t *testing.T) {
	raw := `{"method":"bbox","scale_factor":1.0,"ref_height_px":200,"ref_distance_m":10,"max_distance_m":200,"depth_sample_method":"median","smooth_alpha":0.3}`
	var cfg DistanceEstimateConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.Method != "bbox" {
		t.Errorf("Method = %q, want %q", cfg.Method, "bbox")
	}
	if cfg.ScaleFactor != 1.0 {
		t.Errorf("ScaleFactor = %f, want 1.0", cfg.ScaleFactor)
	}
	if cfg.RefHeightPx != 200 {
		t.Errorf("RefHeightPx = %f, want 200", cfg.RefHeightPx)
	}
	if cfg.RefDistanceM != 10 {
		t.Errorf("RefDistanceM = %f, want 10", cfg.RefDistanceM)
	}
	if cfg.MaxDistanceM != 200 {
		t.Errorf("MaxDistanceM = %f, want 200", cfg.MaxDistanceM)
	}
	if cfg.DepthSampleMethod != "median" {
		t.Errorf("DepthSampleMethod = %q, want %q", cfg.DepthSampleMethod, "median")
	}
	if cfg.SmoothAlpha != 0.3 {
		t.Errorf("SmoothAlpha = %f, want 0.3", cfg.SmoothAlpha)
	}
}

func TestDistanceEstimateConfig_PartialJSON(t *testing.T) {
	raw := `{"method":"depth"}`
	var cfg DistanceEstimateConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.Method != "depth" {
		t.Errorf("Method = %q, want %q", cfg.Method, "depth")
	}
	if cfg.ScaleFactor != 0 {
		t.Errorf("ScaleFactor should be zero, got %f", cfg.ScaleFactor)
	}
	if cfg.RefHeightPx != 0 {
		t.Errorf("RefHeightPx should be zero, got %f", cfg.RefHeightPx)
	}
	if cfg.MaxDistanceM != 0 {
		t.Errorf("MaxDistanceM should be zero, got %f", cfg.MaxDistanceM)
	}
}

func TestDistanceEstimateConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"method":"bbox","extra":"ignored"}`
	var cfg DistanceEstimateConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.Method != "bbox" {
		t.Errorf("Method = %q, want %q", cfg.Method, "bbox")
	}
}

func TestDistanceEstimateConfig_BoundaryScaleFactor(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.1},
		{"max boundary", 5.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DistanceEstimateConfig{ScaleFactor: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DistanceEstimateConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.ScaleFactor != tt.value {
				t.Errorf("ScaleFactor = %f, want %f", decoded.ScaleFactor, tt.value)
			}
		})
	}
}

func TestDistanceEstimateConfig_BoundaryRefHeightPx(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 10},
		{"max boundary", 2000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DistanceEstimateConfig{RefHeightPx: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DistanceEstimateConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.RefHeightPx != tt.value {
				t.Errorf("RefHeightPx = %f, want %f", decoded.RefHeightPx, tt.value)
			}
		})
	}
}

func TestDistanceEstimateConfig_BoundarySmoothAlpha(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.01},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DistanceEstimateConfig{SmoothAlpha: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DistanceEstimateConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.SmoothAlpha != tt.value {
				t.Errorf("SmoothAlpha = %f, want %f", decoded.SmoothAlpha, tt.value)
			}
		})
	}
}

func TestDefaultDistanceEstimateConfig(t *testing.T) {
	cfg := DefaultDistanceEstimateConfig()
	if cfg == nil {
		t.Fatal("DefaultDistanceEstimateConfig returned nil")
	}
	if cfg.Method != "depth" {
		t.Errorf("Method = %q, want %q", cfg.Method, "depth")
	}
	if cfg.ScaleFactor != 1.0 {
		t.Errorf("ScaleFactor = %f, want 1.0", cfg.ScaleFactor)
	}
	if cfg.RefHeightPx != 200 {
		t.Errorf("RefHeightPx = %f, want 200", cfg.RefHeightPx)
	}
	if cfg.RefDistanceM != 10 {
		t.Errorf("RefDistanceM = %f, want 10", cfg.RefDistanceM)
	}
	if cfg.MaxDistanceM != 200 {
		t.Errorf("MaxDistanceM = %f, want 200", cfg.MaxDistanceM)
	}
	if cfg.DepthSampleMethod != "median" {
		t.Errorf("DepthSampleMethod = %q, want %q", cfg.DepthSampleMethod, "median")
	}
	if cfg.SmoothAlpha != 0.3 {
		t.Errorf("SmoothAlpha = %f, want 0.3", cfg.SmoothAlpha)
	}
}
