package heatmap

import (
	"encoding/json"
	"testing"
)

func TestHeatmapConfig_DefaultZeroValues(t *testing.T) {
	var cfg HeatmapConfig
	if cfg.Resolution != 0 {
		t.Errorf("Resolution zero = %d, want 0", cfg.Resolution)
	}
	if cfg.DecayAlpha != 0 {
		t.Errorf("DecayAlpha zero = %f, want 0", cfg.DecayAlpha)
	}
	if cfg.Sigma != 0 {
		t.Errorf("Sigma zero = %f, want 0", cfg.Sigma)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
	if cfg.UseTracks != false {
		t.Errorf("UseTracks zero = %v, want false", cfg.UseTracks)
	}
}

func TestHeatmapConfig_JSONRoundtrip(t *testing.T) {
	cfg := HeatmapConfig{
		Resolution: 128,
		DecayAlpha: 0.9,
		Sigma:      3.0,
		MinConf:    0.5,
		UseTracks:  true,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded HeatmapConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.Resolution != 128 {
		t.Errorf("Resolution = %d, want 128", decoded.Resolution)
	}
	if decoded.DecayAlpha != 0.9 {
		t.Errorf("DecayAlpha = %f, want 0.9", decoded.DecayAlpha)
	}
	if decoded.Sigma != 3.0 {
		t.Errorf("Sigma = %f, want 3.0", decoded.Sigma)
	}
	if decoded.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", decoded.MinConf)
	}
	if decoded.UseTracks != true {
		t.Errorf("UseTracks = %v, want true", decoded.UseTracks)
	}
}

func TestHeatmapConfig_JSONFieldNames(t *testing.T) {
	raw := `{"resolution":64,"decay_alpha":0.95,"sigma":2.0,"min_conf":0.25,"use_tracks":true}`
	var cfg HeatmapConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.Resolution != 64 {
		t.Errorf("Resolution = %d, want 64", cfg.Resolution)
	}
	if cfg.DecayAlpha != 0.95 {
		t.Errorf("DecayAlpha = %f, want 0.95", cfg.DecayAlpha)
	}
	if cfg.Sigma != 2.0 {
		t.Errorf("Sigma = %f, want 2.0", cfg.Sigma)
	}
	if cfg.MinConf != 0.25 {
		t.Errorf("MinConf = %f, want 0.25", cfg.MinConf)
	}
	if cfg.UseTracks != true {
		t.Errorf("UseTracks = %v, want true", cfg.UseTracks)
	}
}

func TestHeatmapConfig_PartialJSON(t *testing.T) {
	raw := `{"resolution":32}`
	var cfg HeatmapConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.Resolution != 32 {
		t.Errorf("Resolution = %d, want 32", cfg.Resolution)
	}
	if cfg.DecayAlpha != 0 {
		t.Errorf("DecayAlpha should be zero, got %f", cfg.DecayAlpha)
	}
	if cfg.Sigma != 0 {
		t.Errorf("Sigma should be zero, got %f", cfg.Sigma)
	}
	if cfg.UseTracks != false {
		t.Errorf("UseTracks should be false, got %v", cfg.UseTracks)
	}
}

func TestHeatmapConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"resolution":48,"unknown":"ignored"}`
	var cfg HeatmapConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.Resolution != 48 {
		t.Errorf("Resolution = %d, want 48", cfg.Resolution)
	}
}

func TestHeatmapConfig_BoolFieldUseTracks(t *testing.T) {
	tests := []struct {
		name  string
		value bool
	}{
		{"true", true},
		{"false", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HeatmapConfig{UseTracks: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HeatmapConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.UseTracks != tt.value {
				t.Errorf("UseTracks = %v, want %v", decoded.UseTracks, tt.value)
			}
		})
	}
}

func TestHeatmapConfig_BoundaryResolution(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"min boundary", 16},
		{"max boundary", 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HeatmapConfig{Resolution: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HeatmapConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.Resolution != tt.value {
				t.Errorf("Resolution = %d, want %d", decoded.Resolution, tt.value)
			}
		})
	}
}

func TestHeatmapConfig_BoundaryDecayAlpha(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.5},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HeatmapConfig{DecayAlpha: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HeatmapConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.DecayAlpha != tt.value {
				t.Errorf("DecayAlpha = %f, want %f", decoded.DecayAlpha, tt.value)
			}
		})
	}
}

func TestHeatmapConfig_BoundarySigma(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.5},
		{"max boundary", 10.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := HeatmapConfig{Sigma: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded HeatmapConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.Sigma != tt.value {
				t.Errorf("Sigma = %f, want %f", decoded.Sigma, tt.value)
			}
		})
	}
}
