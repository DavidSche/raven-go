package overlay

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestOverlayConfig_DefaultZeroValue(t *testing.T) {
	cfg := OverlayConfig{}
	if cfg.MaxAgeMs != 0 {
		t.Errorf("Default MaxAgeMs = %d, want 0", cfg.MaxAgeMs)
	}
	if cfg.DrawBbox != false {
		t.Errorf("Default DrawBbox = %v, want false", cfg.DrawBbox)
	}
	if cfg.LineThickness != 0 {
		t.Errorf("Default LineThickness = %d, want 0", cfg.LineThickness)
	}
	if cfg.FontScale != 0 {
		t.Errorf("Default FontScale = %f, want 0", cfg.FontScale)
	}
	if cfg.EmaAlpha != 0 {
		t.Errorf("Default EmaAlpha = %f, want 0", cfg.EmaAlpha)
	}
}

func TestOverlayConfig_JSONUnmarshal(t *testing.T) {
	jsonStr := `{
		"max_age_ms": 2000,
		"draw_bbox": true,
		"draw_label": true,
		"draw_conf": false,
		"draw_mask": false,
		"draw_keypoints": true,
		"draw_skeleton": true,
		"line_thickness": 3,
		"font_scale": 0.6,
		"keypoint_radius": 5,
		"keypoint_thresh": 0.6,
		"ema_alpha": 0.8,
		"ema_max_age": 60,
		"draw_proximity": true,
		"draw_proximity_hud": false,
		"draw_depth_pip": false,
		"depth_pip_scale": 0.18,
		"proximity_safe_ratio": 0.2,
		"proximity_danger_ratio": 0.65
	}`

	var cfg OverlayConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	// Cache
	if cfg.MaxAgeMs != 2000 {
		t.Errorf("MaxAgeMs = %d, want 2000", cfg.MaxAgeMs)
	}
	// Drawing toggles
	if cfg.DrawBbox != true {
		t.Errorf("DrawBbox = %v, want true", cfg.DrawBbox)
	}
	if cfg.DrawLabel != true {
		t.Errorf("DrawLabel = %v, want true", cfg.DrawLabel)
	}
	if cfg.DrawConf != false {
		t.Errorf("DrawConf = %v, want false", cfg.DrawConf)
	}
	if cfg.DrawKeypoints != true {
		t.Errorf("DrawKeypoints = %v, want true", cfg.DrawKeypoints)
	}
	if cfg.DrawSkeleton != true {
		t.Errorf("DrawSkeleton = %v, want true", cfg.DrawSkeleton)
	}
	// Drawing style
	if cfg.LineThickness != 3 {
		t.Errorf("LineThickness = %d, want 3", cfg.LineThickness)
	}
	if math.Abs(cfg.FontScale-0.6) > 1e-9 {
		t.Errorf("FontScale = %f, want 0.6", cfg.FontScale)
	}
	if cfg.KeyPointRadius != 5 {
		t.Errorf("KeyPointRadius = %d, want 5", cfg.KeyPointRadius)
	}
	if math.Abs(cfg.KeyPointThresh-0.6) > 1e-9 {
		t.Errorf("KeyPointThresh = %f, want 0.6", cfg.KeyPointThresh)
	}
	// EMA
	if math.Abs(cfg.EmaAlpha-0.8) > 1e-9 {
		t.Errorf("EmaAlpha = %f, want 0.8", cfg.EmaAlpha)
	}
	if cfg.EmaMaxAge != 60 {
		t.Errorf("EmaMaxAge = %d, want 60", cfg.EmaMaxAge)
	}
	// Proximity
	if cfg.DrawProximity != true {
		t.Errorf("DrawProximity = %v, want true", cfg.DrawProximity)
	}
	if math.Abs(cfg.DepthPiPScale-0.18) > 1e-9 {
		t.Errorf("DepthPiPScale = %f, want 0.18", cfg.DepthPiPScale)
	}
	if math.Abs(cfg.ProximitySafeRatio-0.2) > 1e-9 {
		t.Errorf("ProximitySafeRatio = %f, want 0.2", cfg.ProximitySafeRatio)
	}
	if math.Abs(cfg.ProximityDangerRatio-0.65) > 1e-9 {
		t.Errorf("ProximityDangerRatio = %f, want 0.65", cfg.ProximityDangerRatio)
	}
}

func TestOverlayConfig_JSONRoundTrip(t *testing.T) {
	original := OverlayConfig{
		MaxAgeMs:             1500,
		DrawBbox:             true,
		DrawLabel:            true,
		DrawConf:             true,
		DrawMask:             false,
		DrawKeypoints:        true,
		DrawSkeleton:         false,
		LineThickness:        2,
		FontScale:            0.5,
		KeyPointRadius:       4,
		KeyPointThresh:       0.5,
		EmaAlpha:             0.75,
		EmaMaxAge:            45,
		DrawProximity:        true,
		DrawProximityHUD:     false,
		DrawDepthPiP:         false,
		DepthPiPScale:        0.22,
		ProximitySafeRatio:   0.15,
		ProximityDangerRatio: 0.7,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded OverlayConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch:\n  original: %+v\n  decoded:  %+v", original, decoded)
	}
}

func TestOverlayConfig_PartialUpdate(t *testing.T) {
	// Only set font_scale, verify other fields are zero
	jsonStr := `{"font_scale": 0.8}`

	var cfg OverlayConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if math.Abs(cfg.FontScale-0.8) > 1e-9 {
		t.Errorf("FontScale = %f, want 0.8", cfg.FontScale)
	}
	if cfg.DrawBbox != false {
		t.Errorf("DrawBbox should remain false after partial update, got %v", cfg.DrawBbox)
	}
	if cfg.LineThickness != 0 {
		t.Errorf("LineThickness should remain 0 after partial update, got %d", cfg.LineThickness)
	}
}

func TestOverlayConfig_FieldBounds(t *testing.T) {
	tests := []struct {
		name string
		json string
		cfg  OverlayConfig
	}{
		{
			name: "max_age_ms at lower bound",
			json: `{"max_age_ms": 100}`,
			cfg:  OverlayConfig{MaxAgeMs: 100},
		},
		{
			name: "max_age_ms at upper bound",
			json: `{"max_age_ms": 10000}`,
			cfg:  OverlayConfig{MaxAgeMs: 10000},
		},
		{
			name: "line_thickness at lower bound",
			json: `{"line_thickness": 1}`,
			cfg:  OverlayConfig{LineThickness: 1},
		},
		{
			name: "line_thickness at upper bound",
			json: `{"line_thickness": 10}`,
			cfg:  OverlayConfig{LineThickness: 10},
		},
		{
			name: "font_scale at lower bound",
			json: `{"font_scale": 0.1}`,
			cfg:  OverlayConfig{FontScale: 0.1},
		},
		{
			name: "font_scale at upper bound",
			json: `{"font_scale": 2.0}`,
			cfg:  OverlayConfig{FontScale: 2.0},
		},
		{
			name: "ema_alpha at lower bound",
			json: `{"ema_alpha": 0}`,
			cfg:  OverlayConfig{EmaAlpha: 0},
		},
		{
			name: "ema_alpha at upper bound",
			json: `{"ema_alpha": 1}`,
			cfg:  OverlayConfig{EmaAlpha: 1},
		},
		{
			name: "depth_pip_scale at lower bound",
			json: `{"depth_pip_scale": 0.05}`,
			cfg:  OverlayConfig{DepthPiPScale: 0.05},
		},
		{
			name: "depth_pip_scale at upper bound",
			json: `{"depth_pip_scale": 0.5}`,
			cfg:  OverlayConfig{DepthPiPScale: 0.5},
		},
		{
			name: "all drawing toggles off",
			json: `{"draw_bbox": false, "draw_label": false, "draw_conf": false, "draw_mask": false, "draw_keypoints": false, "draw_skeleton": false}`,
			cfg: OverlayConfig{
				DrawBbox: false, DrawLabel: false, DrawConf: false,
				DrawMask: false, DrawKeypoints: false, DrawSkeleton: false,
			},
		},
		{
			name: "all drawing toggles on",
			json: `{"draw_bbox": true, "draw_label": true, "draw_conf": true, "draw_mask": true, "draw_keypoints": true, "draw_skeleton": true}`,
			cfg: OverlayConfig{
				DrawBbox: true, DrawLabel: true, DrawConf: true,
				DrawMask: true, DrawKeypoints: true, DrawSkeleton: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg OverlayConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.cfg) {
				t.Errorf("Got %+v, want %+v", cfg, tt.cfg)
			}
		})
	}
}

func TestOverlayConfig_AllStructTags(t *testing.T) {
	typ := reflect.TypeOf(OverlayConfig{})

	fields := map[string]string{
		"MaxAgeMs":             "max_age_ms",
		"DrawBbox":             "draw_bbox",
		"DrawLabel":            "draw_label",
		"DrawConf":             "draw_conf",
		"DrawMask":             "draw_mask",
		"DrawKeypoints":        "draw_keypoints",
		"DrawSkeleton":         "draw_skeleton",
		"LineThickness":        "line_thickness",
		"FontScale":            "font_scale",
		"KeyPointRadius":       "keypoint_radius",
		"KeyPointThresh":       "keypoint_thresh",
		"EmaAlpha":             "ema_alpha",
		"EmaMaxAge":            "ema_max_age",
		"DrawProximity":        "draw_proximity",
		"DrawProximityHUD":     "draw_proximity_hud",
		"DrawDepthPiP":         "draw_depth_pip",
		"DepthPiPScale":        "depth_pip_scale",
		"ProximitySafeRatio":   "proximity_safe_ratio",
		"ProximityDangerRatio": "proximity_danger_ratio",
	}

	for fieldName, expectedJSONTag := range fields {
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			t.Errorf("Field %s not found", fieldName)
			continue
		}
		if tag := field.Tag.Get("json"); tag != expectedJSONTag {
			t.Errorf("Field %s json tag = %q, want %q", fieldName, tag, expectedJSONTag)
		}
	}
}
