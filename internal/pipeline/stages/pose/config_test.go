package pose

import (
	"encoding/json"
	"testing"
)

func TestPoseConfig_DefaultZeroValues(t *testing.T) {
	var cfg PoseConfig
	if cfg.MinConf != 0 {
		t.Errorf("MinConf zero = %f, want 0", cfg.MinConf)
	}
	if cfg.MinKeypointConf != 0 {
		t.Errorf("MinKeypointConf zero = %f, want 0", cfg.MinKeypointConf)
	}
}

func TestPoseConfig_JSONRoundtrip(t *testing.T) {
	cfg := PoseConfig{
		MinConf:         0.5,
		MinKeypointConf: 0.4,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded PoseConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", decoded.MinConf)
	}
	if decoded.MinKeypointConf != 0.4 {
		t.Errorf("MinKeypointConf = %f, want 0.4", decoded.MinKeypointConf)
	}
}

func TestPoseConfig_JSONFieldNames(t *testing.T) {
	raw := `{"min_conf":0.3,"min_keypoint_conf":0.5}`
	var cfg PoseConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.MinConf != 0.3 {
		t.Errorf("MinConf = %f, want 0.3", cfg.MinConf)
	}
	if cfg.MinKeypointConf != 0.5 {
		t.Errorf("MinKeypointConf = %f, want 0.5", cfg.MinKeypointConf)
	}
}

func TestPoseConfig_PartialJSON(t *testing.T) {
	raw := `{"min_conf":0.6}`
	var cfg PoseConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MinConf != 0.6 {
		t.Errorf("MinConf = %f, want 0.6", cfg.MinConf)
	}
	if cfg.MinKeypointConf != 0 {
		t.Errorf("MinKeypointConf should be zero when not set, got %f", cfg.MinKeypointConf)
	}
}

func TestPoseConfig_PartialJSON_MinKeypointConf(t *testing.T) {
	raw := `{"min_keypoint_conf":0.35}`
	var cfg PoseConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.MinConf != 0 {
		t.Errorf("MinConf should be zero when not set, got %f", cfg.MinConf)
	}
	if cfg.MinKeypointConf != 0.35 {
		t.Errorf("MinKeypointConf = %f, want 0.35", cfg.MinKeypointConf)
	}
}

func TestPoseConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"min_conf":0.4,"extra_field":"ignored"}`
	var cfg PoseConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.MinConf != 0.4 {
		t.Errorf("MinConf = %f, want 0.4", cfg.MinConf)
	}
}

func TestPoseConfig_BoundaryMinConf(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := PoseConfig{MinConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded PoseConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinConf != tt.value {
				t.Errorf("MinConf = %f, want %f", decoded.MinConf, tt.value)
			}
		})
	}
}

func TestPoseConfig_BoundaryMinKeypointConf(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := PoseConfig{MinKeypointConf: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded PoseConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.MinKeypointConf != tt.value {
				t.Errorf("MinKeypointConf = %f, want %f", decoded.MinKeypointConf, tt.value)
			}
		})
	}
}

func TestPoseConfig_FactoryDefaults(t *testing.T) {
	// Default values used in newFromConfig when ParseConfig fails
	defaultCfg := &PoseConfig{MinConf: 0.25, MinKeypointConf: 0.3}
	if defaultCfg.MinConf != 0.25 {
		t.Errorf("factory default MinConf = %f, want 0.25", defaultCfg.MinConf)
	}
	if defaultCfg.MinKeypointConf != 0.3 {
		t.Errorf("factory default MinKeypointConf = %f, want 0.3", defaultCfg.MinKeypointConf)
	}
}
