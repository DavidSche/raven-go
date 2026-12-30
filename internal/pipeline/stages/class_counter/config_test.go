package class_counter

import (
	"encoding/json"
	"testing"
)

func TestClassCounterConfig_DefaultZeroValues(t *testing.T) {
	var cfg ClassCounterConfig
	if cfg.ClassLabels != nil {
		t.Errorf("ClassLabels zero = %v, want nil", cfg.ClassLabels)
	}
	if cfg.WindowMs != 0 {
		t.Errorf("WindowMs zero = %d, want 0", cfg.WindowMs)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
}

func TestClassCounterConfig_JSONRoundtrip(t *testing.T) {
	cfg := ClassCounterConfig{
		ClassLabels: []string{"person", "car", "bicycle"},
		WindowMs:    5000,
		MinConf:     0.5,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded ClassCounterConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if len(decoded.ClassLabels) != 3 || decoded.ClassLabels[0] != "person" {
		t.Errorf("ClassLabels = %v, want [person car bicycle]", decoded.ClassLabels)
	}
	if decoded.WindowMs != 5000 {
		t.Errorf("WindowMs = %d, want 5000", decoded.WindowMs)
	}
	if decoded.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", decoded.MinConf)
	}
}

func TestClassCounterConfig_JSONFieldNames(t *testing.T) {
	raw := `{"class_labels":["person","car"],"window_ms":3000,"min_conf":0.6}`
	var cfg ClassCounterConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if len(cfg.ClassLabels) != 2 || cfg.ClassLabels[0] != "person" {
		t.Errorf("ClassLabels = %v, want [person car]", cfg.ClassLabels)
	}
	if cfg.WindowMs != 3000 {
		t.Errorf("WindowMs = %d, want 3000", cfg.WindowMs)
	}
	if cfg.MinConf != 0.6 {
		t.Errorf("MinConf = %f, want 0.6", cfg.MinConf)
	}
}

func TestClassCounterConfig_PartialJSON(t *testing.T) {
	raw := `{"class_labels":["person"]}`
	var cfg ClassCounterConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if len(cfg.ClassLabels) != 1 || cfg.ClassLabels[0] != "person" {
		t.Errorf("ClassLabels = %v, want [person]", cfg.ClassLabels)
	}
	if cfg.WindowMs != 0 {
		t.Errorf("WindowMs should be zero, got %d", cfg.WindowMs)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf should be zero, got %f", cfg.MinConf)
	}
}

func TestClassCounterConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"class_labels":["car"],"unknown":"ignored"}`
	var cfg ClassCounterConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if len(cfg.ClassLabels) != 1 || cfg.ClassLabels[0] != "car" {
		t.Errorf("ClassLabels = %v, want [car]", cfg.ClassLabels)
	}
}

func TestClassCounterConfig_NullClassLabels(t *testing.T) {
	raw := `{"class_labels":null}`
	var cfg ClassCounterConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with null labels failed: %v", err)
	}
	if cfg.ClassLabels != nil {
		t.Errorf("ClassLabels should be nil, got %v", cfg.ClassLabels)
	}
}

func TestClassCounterConfig_EmptyClassLabels(t *testing.T) {
	raw := `{"class_labels":[]}`
	var cfg ClassCounterConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal empty array failed: %v", err)
	}
	if len(cfg.ClassLabels) != 0 {
		t.Errorf("ClassLabels length = %d, want 0", len(cfg.ClassLabels))
	}
}

func TestClassCounterConfig_BoundaryWindowMs(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"min boundary", 0},
		{"max boundary", 60000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := ClassCounterConfig{WindowMs: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded ClassCounterConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.WindowMs != tt.value {
				t.Errorf("WindowMs = %d, want %d", decoded.WindowMs, tt.value)
			}
		})
	}
}

func TestClassCounterConfig_BoundaryMinConf(t *testing.T) {
	tests := []struct {
		name  string
		value float32
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := ClassCounterConfig{MinConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded ClassCounterConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinConf != tt.value {
				t.Errorf("MinConf = %f, want %f", decoded.MinConf, tt.value)
			}
		})
	}
}
