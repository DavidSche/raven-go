package homography

import (
	"encoding/json"
	"testing"
)

func TestHomographyConfig_DefaultZeroValues(t *testing.T) {
	var cfg HomographyConfig
	if cfg.SrcPointsRef != "" {
		t.Errorf("SrcPointsRef zero = %q, want empty", cfg.SrcPointsRef)
	}
	if cfg.EmaAlpha != 0 {
		t.Errorf("EmaAlpha zero = %f, want 0", cfg.EmaAlpha)
	}
	if cfg.Scale != 0 {
		t.Errorf("Scale zero = %d, want 0", cfg.Scale)
	}
	if cfg.CourtWidthM != 0 {
		t.Errorf("CourtWidthM zero = %f, want 0", cfg.CourtWidthM)
	}
	if cfg.CourtHeightM != 0 {
		t.Errorf("CourtHeightM zero = %f, want 0", cfg.CourtHeightM)
	}
}

func TestHomographyConfig_JSONRoundtrip(t *testing.T) {
	cfg := HomographyConfig{
		SrcPointsRef: "calib_1",
		EmaAlpha:     0.15,
		Scale:        50,
		CourtWidthM:  15.0,
		CourtHeightM: 28.0,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded HomographyConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.SrcPointsRef != "calib_1" {
		t.Errorf("SrcPointsRef = %q, want %q", decoded.SrcPointsRef, "calib_1")
	}
	if decoded.EmaAlpha != 0.15 {
		t.Errorf("EmaAlpha = %f, want 0.15", decoded.EmaAlpha)
	}
	if decoded.Scale != 50 {
		t.Errorf("Scale = %d, want 50", decoded.Scale)
	}
	if decoded.CourtWidthM != 15.0 {
		t.Errorf("CourtWidthM = %f, want 15.0", decoded.CourtWidthM)
	}
	if decoded.CourtHeightM != 28.0 {
		t.Errorf("CourtHeightM = %f, want 28.0", decoded.CourtHeightM)
	}
}

func TestHomographyConfig_JSONFieldNames(t *testing.T) {
	raw := `{"src_points_ref":"calib_field","ema_alpha":0.2,"scale":40,"court_width_m":10.97,"court_height_m":23.77}`
	var cfg HomographyConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.SrcPointsRef != "calib_field" {
		t.Errorf("SrcPointsRef = %q, want %q", cfg.SrcPointsRef, "calib_field")
	}
	if cfg.EmaAlpha != 0.2 {
		t.Errorf("EmaAlpha = %f, want 0.2", cfg.EmaAlpha)
	}
	if cfg.Scale != 40 {
		t.Errorf("Scale = %d, want 40", cfg.Scale)
	}
	if cfg.CourtWidthM != 10.97 {
		t.Errorf("CourtWidthM = %f, want 10.97", cfg.CourtWidthM)
	}
	if cfg.CourtHeightM != 23.77 {
		t.Errorf("CourtHeightM = %f, want 23.77", cfg.CourtHeightM)
	}
}

func TestHomographyConfig_PartialJSON(t *testing.T) {
	raw := `{"src_points_ref":"calib_2"}`
	var cfg HomographyConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.SrcPointsRef != "calib_2" {
		t.Errorf("SrcPointsRef = %q, want %q", cfg.SrcPointsRef, "calib_2")
	}
	if cfg.EmaAlpha != 0 {
		t.Errorf("EmaAlpha should be zero, got %f", cfg.EmaAlpha)
	}
	if cfg.Scale != 0 {
		t.Errorf("Scale should be zero, got %d", cfg.Scale)
	}
}

func TestHomographyConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"src_points_ref":"calib_3","extra":"ignored"}`
	var cfg HomographyConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.SrcPointsRef != "calib_3" {
		t.Errorf("SrcPointsRef = %q, want %q", cfg.SrcPointsRef, "calib_3")
	}
}

func TestHomographyConfig_BoundaryEmaAlpha(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.01},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HomographyConfig{EmaAlpha: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HomographyConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.EmaAlpha != tt.value {
				t.Errorf("EmaAlpha = %f, want %f", decoded.EmaAlpha, tt.value)
			}
		})
	}
}

func TestHomographyConfig_BoundaryScale(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"min boundary", 10},
		{"max boundary", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HomographyConfig{Scale: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HomographyConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.Scale != tt.value {
				t.Errorf("Scale = %d, want %d", decoded.Scale, tt.value)
			}
		})
	}
}

func TestDefaultHomographyConfig(t *testing.T) {
	cfg := DefaultHomographyConfig()
	if cfg == nil {
		t.Fatal("DefaultHomographyConfig returned nil")
	}
	if cfg.EmaAlpha != 0.2 {
		t.Errorf("EmaAlpha = %f, want 0.2", cfg.EmaAlpha)
	}
	if cfg.Scale != 40 {
		t.Errorf("Scale = %d, want 40", cfg.Scale)
	}
	if cfg.CourtWidthM != 10.97 {
		t.Errorf("CourtWidthM = %f, want 10.97", cfg.CourtWidthM)
	}
	if cfg.CourtHeightM != 23.77 {
		t.Errorf("CourtHeightM = %f, want 23.77", cfg.CourtHeightM)
	}
}
