package ocr

import (
	"encoding/json"
	"testing"
)

func TestOCRConfig_DefaultZeroValues(t *testing.T) {
	var cfg OCRConfig
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
	if cfg.TargetClasses != nil {
		t.Errorf("TargetClasses zero = %v, want nil", cfg.TargetClasses)
	}
	if cfg.Language != "" {
		t.Errorf("Language zero = %q, want empty", cfg.Language)
	}
}

func TestOCRConfig_JSONRoundtrip(t *testing.T) {
	cfg := OCRConfig{
		MinConf:       0.75,
		TargetClasses: []int{1, 2, 3},
		Language:      "zh",
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded OCRConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.MinConf != 0.75 {
		t.Errorf("MinConf = %f, want 0.75", decoded.MinConf)
	}
	if len(decoded.TargetClasses) != 3 || decoded.TargetClasses[0] != 1 {
		t.Errorf("TargetClasses = %v, want [1 2 3]", decoded.TargetClasses)
	}
	if decoded.Language != "zh" {
		t.Errorf("Language = %q, want %q", decoded.Language, "zh")
	}
}

func TestOCRConfig_JSONFieldNames(t *testing.T) {
	raw := `{"min_conf":0.6,"target_classes":[0,2],"language":"en"}`
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.MinConf != 0.6 {
		t.Errorf("MinConf = %f, want 0.6", cfg.MinConf)
	}
	if len(cfg.TargetClasses) != 2 || cfg.TargetClasses[0] != 0 {
		t.Errorf("TargetClasses = %v, want [0 2]", cfg.TargetClasses)
	}
	if cfg.Language != "en" {
		t.Errorf("Language = %q, want %q", cfg.Language, "en")
	}
}

func TestOCRConfig_PartialJSON(t *testing.T) {
	raw := `{"min_conf":0.85}`
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MinConf != 0.85 {
		t.Errorf("MinConf = %f, want 0.85", cfg.MinConf)
	}
	if cfg.TargetClasses != nil {
		t.Errorf("TargetClasses = %v, want nil", cfg.TargetClasses)
	}
	if cfg.Language != "" {
		t.Errorf("Language = %q, want empty", cfg.Language)
	}
}

func TestOCRConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"min_conf":0.5,"unknown":"ignored"}`
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", cfg.MinConf)
	}
}

func TestOCRConfig_NullTargetClasses(t *testing.T) {
	raw := `{"min_conf":0.5,"target_classes":null}`
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with null TargetClasses failed: %v", err)
	}
	if cfg.TargetClasses != nil {
		t.Errorf("TargetClasses should be nil for null input, got %v", cfg.TargetClasses)
	}
}

func TestOCRConfig_EmptyTargetClasses(t *testing.T) {
	raw := `{"min_conf":0.5,"target_classes":[]}`
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal empty array failed: %v", err)
	}
	if len(cfg.TargetClasses) != 0 {
		t.Errorf("TargetClasses length = %d, want 0", len(cfg.TargetClasses))
	}
}

func TestOCRConfig_BoundaryMinConf(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := OCRConfig{MinConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded OCRConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinConf != tt.value {
				t.Errorf("MinConf = %f, want %f", decoded.MinConf, tt.value)
			}
		})
	}
}

func TestOCRConfig_EmptyJSON(t *testing.T) {
	var cfg OCRConfig
	if err := json.Unmarshal([]byte(`{}`), &cfg); err != nil {
		t.Fatalf("Unmarshal empty object failed: %v", err)
	}
}
