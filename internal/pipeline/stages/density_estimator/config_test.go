package density_estimator

import (
	"encoding/json"
	"testing"
)

func TestDensityEstimatorConfig_DefaultZeroValues(t *testing.T) {
	var cfg DensityEstimatorConfig
	if cfg.GridSize != 0 {
		t.Errorf("GridSize zero = %d, want 0", cfg.GridSize)
	}
	if cfg.Threshold != 0 {
		t.Errorf("Threshold zero = %f, want 0", cfg.Threshold)
	}
	if cfg.TargetClass != "" {
		t.Errorf("TargetClass zero = %q, want empty", cfg.TargetClass)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
}

func TestDensityEstimatorConfig_JSONRoundtrip(t *testing.T) {
	cfg := DensityEstimatorConfig{
		GridSize:    16,
		Threshold:   0.7,
		TargetClass: "person",
		MinConf:     0.5,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded DensityEstimatorConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.GridSize != 16 {
		t.Errorf("GridSize = %d, want 16", decoded.GridSize)
	}
	if decoded.Threshold != 0.7 {
		t.Errorf("Threshold = %f, want 0.7", decoded.Threshold)
	}
	if decoded.TargetClass != "person" {
		t.Errorf("TargetClass = %q, want %q", decoded.TargetClass, "person")
	}
	if decoded.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", decoded.MinConf)
	}
}

func TestDensityEstimatorConfig_JSONFieldNames(t *testing.T) {
	raw := `{"grid_size":8,"threshold":0.5,"target_class":"car","min_conf":0.3}`
	var cfg DensityEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.GridSize != 8 {
		t.Errorf("GridSize = %d, want 8", cfg.GridSize)
	}
	if cfg.Threshold != 0.5 {
		t.Errorf("Threshold = %f, want 0.5", cfg.Threshold)
	}
	if cfg.TargetClass != "car" {
		t.Errorf("TargetClass = %q, want %q", cfg.TargetClass, "car")
	}
	if cfg.MinConf != 0.3 {
		t.Errorf("MinConf = %f, want 0.3", cfg.MinConf)
	}
}

func TestDensityEstimatorConfig_PartialJSON(t *testing.T) {
	raw := `{"grid_size":32}`
	var cfg DensityEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.GridSize != 32 {
		t.Errorf("GridSize = %d, want 32", cfg.GridSize)
	}
	if cfg.Threshold != 0 {
		t.Errorf("Threshold should be zero, got %f", cfg.Threshold)
	}
	if cfg.TargetClass != "" {
		t.Errorf("TargetClass should be empty, got %q", cfg.TargetClass)
	}
}

func TestDensityEstimatorConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"grid_size":10,"extra":"ignored"}`
	var cfg DensityEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.GridSize != 10 {
		t.Errorf("GridSize = %d, want 10", cfg.GridSize)
	}
}

func TestDensityEstimatorConfig_BoundaryGridSize(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"min boundary", 2},
		{"max boundary", 64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DensityEstimatorConfig{GridSize: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DensityEstimatorConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.GridSize != tt.value {
				t.Errorf("GridSize = %d, want %d", decoded.GridSize, tt.value)
			}
		})
	}
}

func TestDensityEstimatorConfig_BoundaryThreshold(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DensityEstimatorConfig{Threshold: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DensityEstimatorConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.Threshold != tt.value {
				t.Errorf("Threshold = %f, want %f", decoded.Threshold, tt.value)
			}
		})
	}
}

func TestDensityEstimatorConfig_BoundaryMinConf(t *testing.T) {
	tests := []struct {
		name  string
		value float32
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DensityEstimatorConfig{MinConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded DensityEstimatorConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinConf != tt.value {
				t.Errorf("MinConf = %f, want %f", decoded.MinConf, tt.value)
			}
		})
	}
}

func TestDensityEstimatorConfig_EmptyTargetClass(t *testing.T) {
	raw := `{"grid_size":8,"target_class":""}`
	var cfg DensityEstimatorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal empty target_class failed: %v", err)
	}
	if cfg.TargetClass != "" {
		t.Errorf("TargetClass = %q, want empty", cfg.TargetClass)
	}
}
