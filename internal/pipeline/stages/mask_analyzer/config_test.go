package mask_analyzer

import (
	"encoding/json"
	"testing"
)

func TestMaskAnalyzerConfig_DefaultZeroValues(t *testing.T) {
	var cfg MaskAnalyzerConfig
	if cfg.ConfThreshold != 0 {
		t.Errorf("ConfThreshold zero = %f, want 0", cfg.ConfThreshold)
	}
	if cfg.FrameCountThreshold != 0 {
		t.Errorf("FrameCountThreshold zero = %d, want 0", cfg.FrameCountThreshold)
	}
	if cfg.AreaRatioThreshold != 0 {
		t.Errorf("AreaRatioThreshold zero = %f, want 0", cfg.AreaRatioThreshold)
	}
	if cfg.TargetClassIDs != nil {
		t.Errorf("TargetClassIDs zero = %v, want nil", cfg.TargetClassIDs)
	}
	if cfg.ZoneRef != "" {
		t.Errorf("ZoneRef zero = %q, want empty", cfg.ZoneRef)
	}
}

func TestMaskAnalyzerConfig_JSONRoundtrip(t *testing.T) {
	cfg := MaskAnalyzerConfig{
		ConfThreshold:       0.8,
		FrameCountThreshold: 5,
		AreaRatioThreshold:  0.1,
		TargetClassIDs:      []int{1, 2, 3},
		ZoneRef:             "zone_1",
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var decoded MaskAnalyzerConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if decoded.ConfThreshold != 0.8 {
		t.Errorf("ConfThreshold = %f, want 0.8", decoded.ConfThreshold)
	}
	if decoded.FrameCountThreshold != 5 {
		t.Errorf("FrameCountThreshold = %d, want 5", decoded.FrameCountThreshold)
	}
	if decoded.AreaRatioThreshold != 0.1 {
		t.Errorf("AreaRatioThreshold = %f, want 0.1", decoded.AreaRatioThreshold)
	}
	if len(decoded.TargetClassIDs) != 3 || decoded.TargetClassIDs[0] != 1 {
		t.Errorf("TargetClassIDs = %v, want [1 2 3]", decoded.TargetClassIDs)
	}
	if decoded.ZoneRef != "zone_1" {
		t.Errorf("ZoneRef = %q, want %q", decoded.ZoneRef, "zone_1")
	}
}

func TestMaskAnalyzerConfig_JSONFieldNames(t *testing.T) {
	raw := `{"conf_threshold":0.65,"frame_count_threshold":4,"area_ratio_threshold":0.08,"target_class_ids":[0,2],"zone_ref":"entry_zone"}`
	var cfg MaskAnalyzerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if cfg.ConfThreshold != 0.65 {
		t.Errorf("ConfThreshold = %f, want 0.65", cfg.ConfThreshold)
	}
	if cfg.FrameCountThreshold != 4 {
		t.Errorf("FrameCountThreshold = %d, want 4", cfg.FrameCountThreshold)
	}
	if cfg.AreaRatioThreshold != 0.08 {
		t.Errorf("AreaRatioThreshold = %f, want 0.08", cfg.AreaRatioThreshold)
	}
	if len(cfg.TargetClassIDs) != 2 || cfg.TargetClassIDs[0] != 0 {
		t.Errorf("TargetClassIDs = %v, want [0 2]", cfg.TargetClassIDs)
	}
	if cfg.ZoneRef != "entry_zone" {
		t.Errorf("ZoneRef = %q, want %q", cfg.ZoneRef, "entry_zone")
	}
}

func TestMaskAnalyzerConfig_PartialJSON(t *testing.T) {
	raw := `{"conf_threshold":0.9}`
	var cfg MaskAnalyzerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal partial failed: %v", err)
	}
	if cfg.ConfThreshold != 0.9 {
		t.Errorf("ConfThreshold = %f, want 0.9", cfg.ConfThreshold)
	}
	// Other fields should remain zero
	if cfg.FrameCountThreshold != 0 {
		t.Errorf("FrameCountThreshold = %d, want 0", cfg.FrameCountThreshold)
	}
	if cfg.AreaRatioThreshold != 0 {
		t.Errorf("AreaRatioThreshold = %f, want 0", cfg.AreaRatioThreshold)
	}
	if cfg.TargetClassIDs != nil {
		t.Errorf("TargetClassIDs = %v, want nil", cfg.TargetClassIDs)
	}
}

func TestMaskAnalyzerConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"conf_threshold":0.75,"unknown_field":"ignored","extra":123}`
	var cfg MaskAnalyzerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.ConfThreshold != 0.75 {
		t.Errorf("ConfThreshold = %f, want 0.75", cfg.ConfThreshold)
	}
}

func TestMaskAnalyzerConfig_NullTargetClassIDs(t *testing.T) {
	raw := `{"conf_threshold":0.5,"target_class_ids":null}`
	var cfg MaskAnalyzerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with null TargetClassIDs failed: %v", err)
	}
	if cfg.TargetClassIDs != nil {
		t.Errorf("TargetClassIDs should be nil for null input, got %v", cfg.TargetClassIDs)
	}
}

func TestMaskAnalyzerConfig_BoundaryValues(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value any
	}{
		{"ConfThreshold min", "conf_threshold", 0.0},
		{"ConfThreshold max", "conf_threshold", 1.0},
		{"FrameCountThreshold min", "frame_count_threshold", 1},
		{"FrameCountThreshold max", "frame_count_threshold", 30},
		{"AreaRatioThreshold min", "area_ratio_threshold", 0.0},
		{"AreaRatioThreshold max", "area_ratio_threshold", 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{tt.field: tt.value})
			var cfg MaskAnalyzerConfig
			if err := json.Unmarshal(raw, &cfg); err != nil {
				t.Fatalf("Unmarshal boundary failed: %v", err)
			}
		})
	}
}

func TestDefaultMaskAnalyzerConfig(t *testing.T) {
	cfg := DefaultMaskAnalyzerConfig()
	if cfg == nil {
		t.Fatal("DefaultMaskAnalyzerConfig returned nil")
	}
	if cfg.ConfThreshold != 0.7 {
		t.Errorf("ConfThreshold = %f, want 0.7", cfg.ConfThreshold)
	}
	if cfg.FrameCountThreshold != 3 {
		t.Errorf("FrameCountThreshold = %d, want 3", cfg.FrameCountThreshold)
	}
	if cfg.AreaRatioThreshold != 0.05 {
		t.Errorf("AreaRatioThreshold = %f, want 0.05", cfg.AreaRatioThreshold)
	}
	if len(cfg.TargetClassIDs) != 2 || cfg.TargetClassIDs[0] != 0 || cfg.TargetClassIDs[1] != 1 {
		t.Errorf("TargetClassIDs = %v, want [0 1]", cfg.TargetClassIDs)
	}
	if cfg.ZoneRef != "" {
		t.Errorf("ZoneRef = %q, want empty", cfg.ZoneRef)
	}
}
