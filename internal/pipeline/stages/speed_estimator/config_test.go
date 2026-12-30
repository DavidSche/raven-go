package speed_estimator

import (
	"encoding/json"
	"testing"
)

func TestSpeedEstimatorConfig_DefaultZeroValues(t *testing.T) {
	var cfg SpeedEstimatorConfig
	if cfg.MetersPerPixel != 0 {
		t.Errorf("MetersPerPixel zero = %f, want 0", cfg.MetersPerPixel)
	}
	if cfg.FPS != 0 {
		t.Errorf("FPS zero = %f, want 0", cfg.FPS)
	}
	if cfg.SpeedLimitKmh != 0 {
		t.Errorf("SpeedLimitKmh zero = %f, want 0", cfg.SpeedLimitKmh)
	}
	if cfg.SmoothAlpha != 0 {
		t.Errorf("SmoothAlpha zero = %f, want 0", cfg.SmoothAlpha)
	}
}

func TestSpeedEstimatorConfig_JSONRoundtrip(t *testing.T) {
	cfg := SpeedEstimatorConfig{
		MetersPerPixel: 0.05,
		FPS:            25,
		SpeedLimitKmh:  80,
		SmoothAlpha:    0.4,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded SpeedEstimatorConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.MetersPerPixel != 0.05 {
		t.Errorf("MetersPerPixel = %f, want 0.05", decoded.MetersPerPixel)
	}
	if decoded.FPS != 25 {
		t.Errorf("FPS = %f, want 25", decoded.FPS)
	}
	if decoded.SpeedLimitKmh != 80 {
		t.Errorf("SpeedLimitKmh = %f, want 80", decoded.SpeedLimitKmh)
	}
	if decoded.SmoothAlpha != 0.4 {
		t.Errorf("SmoothAlpha = %f, want 0.4", decoded.SmoothAlpha)
	}
}

func TestSpeedEstimatorConfig_JSONFieldNames(t *testing.T) {
	raw := `{"meters_per_pixel":0.065,"fps":30,"speed_limit_kmh":60,"smooth_alpha":0.3}`
	var cfg SpeedEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.MetersPerPixel != 0.065 {
		t.Errorf("MetersPerPixel = %f, want 0.065", cfg.MetersPerPixel)
	}
	if cfg.FPS != 30 {
		t.Errorf("FPS = %f, want 30", cfg.FPS)
	}
	if cfg.SpeedLimitKmh != 60 {
		t.Errorf("SpeedLimitKmh = %f, want 60", cfg.SpeedLimitKmh)
	}
	if cfg.SmoothAlpha != 0.3 {
		t.Errorf("SmoothAlpha = %f, want 0.3", cfg.SmoothAlpha)
	}
}

func TestSpeedEstimatorConfig_PartialJSON(t *testing.T) {
	raw := `{"meters_per_pixel":0.08}`
	var cfg SpeedEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MetersPerPixel != 0.08 {
		t.Errorf("MetersPerPixel = %f, want 0.08", cfg.MetersPerPixel)
	}
	if cfg.FPS != 0 {
		t.Errorf("FPS should be zero when not set, got %f", cfg.FPS)
	}
	if cfg.SpeedLimitKmh != 0 {
		t.Errorf("SpeedLimitKmh should be zero when not set, got %f", cfg.SpeedLimitKmh)
	}
}

func TestSpeedEstimatorConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"meters_per_pixel":0.07,"unknown":"ignored"}`
	var cfg SpeedEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.MetersPerPixel != 0.07 {
		t.Errorf("MetersPerPixel = %f, want 0.07", cfg.MetersPerPixel)
	}
}

func TestSpeedEstimatorConfig_BoundaryValues(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value any
	}{
		{"MetersPerPixel min", "meters_per_pixel", 0.001},
		{"MetersPerPixel max", "meters_per_pixel", 1.0},
		{"FPS min", "fps", 1},
		{"FPS max", "fps", 120},
		{"SpeedLimitKmh min", "speed_limit_kmh", 0.0},
		{"SpeedLimitKmh max", "speed_limit_kmh", 300.0},
		{"SmoothAlpha min", "smooth_alpha", 0.01},
		{"SmoothAlpha max", "smooth_alpha", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{tt.field: tt.value})
			var cfg SpeedEstimatorConfig
			if err := json.Unmarshal(raw, &cfg); err != nil {
				t.Fatalf("Unmarshal boundary failed: %v", err)
			}
		})
	}
}

func TestDefaultSpeedEstimatorConfig(t *testing.T) {
	cfg := DefaultSpeedEstimatorConfig()
	if cfg == nil {
		t.Fatal("DefaultSpeedEstimatorConfig returned nil")
	}
	if cfg.MetersPerPixel != 0.065 {
		t.Errorf("MetersPerPixel = %f, want 0.065", cfg.MetersPerPixel)
	}
	if cfg.FPS != 30 {
		t.Errorf("FPS = %f, want 30", cfg.FPS)
	}
	if cfg.SpeedLimitKmh != 60 {
		t.Errorf("SpeedLimitKmh = %f, want 60", cfg.SpeedLimitKmh)
	}
	if cfg.SmoothAlpha != 0.3 {
		t.Errorf("SmoothAlpha = %f, want 0.3", cfg.SmoothAlpha)
	}
}

func TestSpeedEstimatorConfig_MarshalUnmarshalWithDefaults(t *testing.T) {
	cfg := DefaultSpeedEstimatorConfig()
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal default config failed: %v", err)
	}
	var decoded SpeedEstimatorConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal default config failed: %v", err)
	}
	if decoded.MetersPerPixel != cfg.MetersPerPixel {
		t.Errorf("roundtrip MPP = %f, want %f", decoded.MetersPerPixel, cfg.MetersPerPixel)
	}
	if decoded.FPS != cfg.FPS {
		t.Errorf("roundtrip FPS = %f, want %f", decoded.FPS, cfg.FPS)
	}
}
