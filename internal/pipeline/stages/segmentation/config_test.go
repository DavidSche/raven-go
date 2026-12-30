package segmentation

import (
	"encoding/json"
	"testing"
)

func TestSegmentationConfig_DefaultZeroValues(t *testing.T) {
	var cfg SegmentationConfig
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
	if cfg.MinMaskArea != 0 {
		t.Errorf("MinMaskArea zero = %d, want 0", cfg.MinMaskArea)
	}
}

func TestSegmentationConfig_JSONRoundtrip(t *testing.T) {
	cfg := SegmentationConfig{
		MinConf:     0.5,
		MinMaskArea: 200,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded SegmentationConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", decoded.MinConf)
	}
	if decoded.MinMaskArea != 200 {
		t.Errorf("MinMaskArea = %d, want 200", decoded.MinMaskArea)
	}
}

func TestSegmentationConfig_JSONFieldNames(t *testing.T) {
	raw := `{"min_conf":0.3,"min_mask_area":150}`
	var cfg SegmentationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.MinConf != 0.3 {
		t.Errorf("MinConf = %f, want 0.3", cfg.MinConf)
	}
	if cfg.MinMaskArea != 150 {
		t.Errorf("MinMaskArea = %d, want 150", cfg.MinMaskArea)
	}
}

func TestSegmentationConfig_PartialJSON(t *testing.T) {
	raw := `{"min_conf":0.6}`
	var cfg SegmentationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MinConf != 0.6 {
		t.Errorf("MinConf = %f, want 0.6", cfg.MinConf)
	}
	if cfg.MinMaskArea != 0 {
		t.Errorf("MinMaskArea should be zero when not set, got %d", cfg.MinMaskArea)
	}
}

func TestSegmentationConfig_PartialJSON_MinMaskArea(t *testing.T) {
	raw := `{"min_mask_area":300}`
	var cfg SegmentationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf should be zero when not set, got %f", cfg.MinConf)
	}
	if cfg.MinMaskArea != 300 {
		t.Errorf("MinMaskArea = %d, want 300", cfg.MinMaskArea)
	}
}

func TestSegmentationConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"min_conf":0.45,"extra":"ignored"}`
	var cfg SegmentationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.MinConf != 0.45 {
		t.Errorf("MinConf = %f, want 0.45", cfg.MinConf)
	}
}

func TestSegmentationConfig_BoundaryMinConf(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := SegmentationConfig{MinConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded SegmentationConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinConf != tt.value {
				t.Errorf("MinConf = %f, want %f", decoded.MinConf, tt.value)
			}
		})
	}
}

func TestSegmentationConfig_BoundaryMinMaskArea(t *testing.T) {
	cfg := SegmentationConfig{MinMaskArea: 0}
	data, _ := json.Marshal(cfg)
	var decoded SegmentationConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal min boundary failed: %v", err)
	}
	if decoded.MinMaskArea != 0 {
		t.Errorf("MinMaskArea = %d, want 0", decoded.MinMaskArea)
	}
}

func TestSegmentationConfig_FactoryDefaults(t *testing.T) {
	defaultCfg := &SegmentationConfig{MinConf: 0.25, MinMaskArea: 100}
	if defaultCfg.MinConf != 0.25 {
		t.Errorf("factory default MinConf = %f, want 0.25", defaultCfg.MinConf)
	}
	if defaultCfg.MinMaskArea != 100 {
		t.Errorf("factory default MinMaskArea = %d, want 100", defaultCfg.MinMaskArea)
	}
}
