package lane_detect

import (
	"encoding/json"
	"testing"
)

func TestLaneDetectConfig_DefaultZeroValues(t *testing.T) {
	var cfg LaneDetectConfig
	if cfg.ZoneRef != "" {
		t.Errorf("ZoneRef zero = %q, want empty", cfg.ZoneRef)
	}
	if cfg.LaneClassIDs != nil {
		t.Errorf("LaneClassIDs zero = %v, want nil", cfg.LaneClassIDs)
	}
	if cfg.ConfThreshold != 0 {
		t.Errorf("ConfThreshold zero = %f, want 0", cfg.ConfThreshold)
	}
	if cfg.ConfirmFrames != 0 {
		t.Errorf("ConfirmFrames zero = %d, want 0", cfg.ConfirmFrames)
	}
	if cfg.SmoothAlpha != 0 {
		t.Errorf("SmoothAlpha zero = %f, want 0", cfg.SmoothAlpha)
	}
}

func TestLaneDetectConfig_JSONRoundtrip(t *testing.T) {
	cfg := LaneDetectConfig{
		ZoneRef:       "zone_entry",
		LaneClassIDs:  []int{2, 4},
		ConfThreshold: 0.3,
		ConfirmFrames: 5,
		SmoothAlpha:   0.5,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded LaneDetectConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.ZoneRef != "zone_entry" {
		t.Errorf("ZoneRef = %q, want %q", decoded.ZoneRef, "zone_entry")
	}
	if len(decoded.LaneClassIDs) != 2 || decoded.LaneClassIDs[0] != 2 {
		t.Errorf("LaneClassIDs = %v, want [2 4]", decoded.LaneClassIDs)
	}
	if decoded.ConfThreshold != 0.3 {
		t.Errorf("ConfThreshold = %f, want 0.3", decoded.ConfThreshold)
	}
	if decoded.ConfirmFrames != 5 {
		t.Errorf("ConfirmFrames = %d, want 5", decoded.ConfirmFrames)
	}
	if decoded.SmoothAlpha != 0.5 {
		t.Errorf("SmoothAlpha = %f, want 0.5", decoded.SmoothAlpha)
	}
}

func TestLaneDetectConfig_JSONFieldNames(t *testing.T) {
	raw := `{"zone_ref":"sensor_1","lane_class_ids":[2,4,6],"conf_threshold":0.15,"confirm_frames":3,"smooth_alpha":0.4}`
	var cfg LaneDetectConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.ZoneRef != "sensor_1" {
		t.Errorf("ZoneRef = %q, want %q", cfg.ZoneRef, "sensor_1")
	}
	if len(cfg.LaneClassIDs) != 3 || cfg.LaneClassIDs[2] != 6 {
		t.Errorf("LaneClassIDs = %v, want [2 4 6]", cfg.LaneClassIDs)
	}
	if cfg.ConfThreshold != 0.15 {
		t.Errorf("ConfThreshold = %f, want 0.15", cfg.ConfThreshold)
	}
	if cfg.ConfirmFrames != 3 {
		t.Errorf("ConfirmFrames = %d, want 3", cfg.ConfirmFrames)
	}
	if cfg.SmoothAlpha != 0.4 {
		t.Errorf("SmoothAlpha = %f, want 0.4", cfg.SmoothAlpha)
	}
}

func TestLaneDetectConfig_PartialJSON(t *testing.T) {
	raw := `{"zone_ref":"zone_test"}`
	var cfg LaneDetectConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.ZoneRef != "zone_test" {
		t.Errorf("ZoneRef = %q, want %q", cfg.ZoneRef, "zone_test")
	}
	if cfg.LaneClassIDs != nil {
		t.Errorf("LaneClassIDs should be nil, got %v", cfg.LaneClassIDs)
	}
	if cfg.ConfThreshold != 0 {
		t.Errorf("ConfThreshold should be zero, got %f", cfg.ConfThreshold)
	}
}

func TestLaneDetectConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"zone_ref":"z","lane_class_ids":[1],"extra":"ignored"}`
	var cfg LaneDetectConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.ZoneRef != "z" {
		t.Errorf("ZoneRef = %q, want %q", cfg.ZoneRef, "z")
	}
	if len(cfg.LaneClassIDs) != 1 || cfg.LaneClassIDs[0] != 1 {
		t.Errorf("LaneClassIDs = %v, want [1]", cfg.LaneClassIDs)
	}
}

func TestLaneDetectConfig_NullLaneClassIDs(t *testing.T) {
	raw := `{"zone_ref":"z","lane_class_ids":null}`
	var cfg LaneDetectConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with null ids failed: %v", err)
	}
	if cfg.LaneClassIDs != nil {
		t.Errorf("LaneClassIDs should be nil, got %v", cfg.LaneClassIDs)
	}
}

func TestLaneDetectConfig_BoundaryConfThreshold(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.0},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := LaneDetectConfig{ConfThreshold: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded LaneDetectConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.ConfThreshold != tt.value {
				t.Errorf("ConfThreshold = %f, want %f", decoded.ConfThreshold, tt.value)
			}
		})
	}
}

func TestLaneDetectConfig_BoundaryConfirmFrames(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"min boundary", 1},
		{"max boundary", 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := LaneDetectConfig{ConfirmFrames: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded LaneDetectConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.ConfirmFrames != tt.value {
				t.Errorf("ConfirmFrames = %d, want %d", decoded.ConfirmFrames, tt.value)
			}
		})
	}
}

func TestLaneDetectConfig_BoundarySmoothAlpha(t *testing.T) {
	tests := []struct {
		name  string
		value float64
	}{
		{"min boundary", 0.01},
		{"max boundary", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := LaneDetectConfig{SmoothAlpha: tt.value}
			data, _ := json.Marshal(cfg)
			var decoded LaneDetectConfig
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if decoded.SmoothAlpha != tt.value {
				t.Errorf("SmoothAlpha = %f, want %f", decoded.SmoothAlpha, tt.value)
			}
		})
	}
}

func TestDefaultLaneDetectConfig(t *testing.T) {
	cfg := DefaultLaneDetectConfig()
	if cfg == nil {
		t.Fatal("DefaultLaneDetectConfig returned nil")
	}
	if len(cfg.LaneClassIDs) != 2 || cfg.LaneClassIDs[0] != 2 || cfg.LaneClassIDs[1] != 4 {
		t.Errorf("LaneClassIDs = %v, want [2 4]", cfg.LaneClassIDs)
	}
	if cfg.ConfThreshold != 0.15 {
		t.Errorf("ConfThreshold = %f, want 0.15", cfg.ConfThreshold)
	}
	if cfg.ConfirmFrames != 3 {
		t.Errorf("ConfirmFrames = %d, want 3", cfg.ConfirmFrames)
	}
	if cfg.SmoothAlpha != 0.4 {
		t.Errorf("SmoothAlpha = %f, want 0.4", cfg.SmoothAlpha)
	}
}
