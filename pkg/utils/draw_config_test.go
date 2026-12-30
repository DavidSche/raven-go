package utils

import (
	"testing"
)

func TestDrawConfigFromMap_Nil(t *testing.T) {
	cfg := DrawConfigFromMap(nil)
	if !cfg.DrawBbox {
		t.Error("expected DrawBbox=true by default")
	}
	if cfg.Extra == nil {
		t.Error("expected Extra to be initialized")
	}
}

func TestDrawConfigFromMap_KnownFields(t *testing.T) {
	cfg := DrawConfigFromMap(map[string]any{
		"draw_bbox":       false,
		"draw_mask":       true,
		"draw_proximity":  true,
		"line_thickness":  4,
		"font_scale":      0.6,
		"depth_pip_scale": 0.3,
	})
	if cfg.DrawBbox {
		t.Error("expected DrawBbox=false")
	}
	if !cfg.DrawMask {
		t.Error("expected DrawMask=true")
	}
	if !cfg.DrawProximity {
		t.Error("expected DrawProximity=true")
	}
	if cfg.LineThickness != 4 {
		t.Errorf("expected LineThickness=4, got %d", cfg.LineThickness)
	}
	if cfg.FontScale != 0.6 {
		t.Errorf("expected FontScale=0.6, got %f", cfg.FontScale)
	}
	if cfg.DepthPiPScale != 0.3 {
		t.Errorf("expected DepthPiPScale=0.3, got %f", cfg.DepthPiPScale)
	}
}

func TestDrawConfigFromMap_UnknownFieldsGoToExtra(t *testing.T) {
	cfg := DrawConfigFromMap(map[string]any{
		"draw_fire_hud":     true,
		"draw_perimeter":    true,
		"fire_severity_pct": 0.85,
		"zone_label":        "perimeter_A",
	})
	if !cfg.GetBool("draw_fire_hud", false) {
		t.Error("expected draw_fire_hud=true in Extra")
	}
	if !cfg.GetBool("draw_perimeter", false) {
		t.Error("expected draw_perimeter=true in Extra")
	}
	if cfg.GetFloat64("fire_severity_pct", 0) != 0.85 {
		t.Error("expected fire_severity_pct=0.85 in Extra")
	}
	if cfg.GetString("zone_label", "") != "perimeter_A" {
		t.Error("expected zone_label=perimeter_A in Extra")
	}
}

func TestDrawConfig_ExtraDefaults(t *testing.T) {
	cfg := DrawConfigFromMap(nil)
	if cfg.GetBool("nonexistent", true) != true {
		t.Error("expected default bool true")
	}
	if cfg.GetFloat64("nonexistent", 1.5) != 1.5 {
		t.Error("expected default float64 1.5")
	}
	if cfg.GetInt("nonexistent", 42) != 42 {
		t.Error("expected default int 42")
	}
	if cfg.GetString("nonexistent", "abc") != "abc" {
		t.Error("expected default string abc")
	}
}
