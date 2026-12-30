package stages

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/stages/overlay"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestOverlayStageV2_Name(t *testing.T) {
	s := NewOverlayStageV2(0)
	if s.Name() != core.StageOverlay {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageOverlay)
	}
}

func TestOverlayStageV2_ShouldProcess(t *testing.T) {
	s := NewOverlayStageV2(0)

	// No OverlayCtx → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false without OverlayCtx")
	}

	// With OverlayCtx but no cache → false
	ctx.OverlayCtx = &core.OverlayContext{}
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false without OverlayCtx.Cache")
	}

	// With OverlayCtx and cache → true
	ctx.OverlayCtx.Cache = types.NewOverlayCache()
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with valid OverlayCtx")
	}
}

func TestOverlayStageV2_Process_SetsOverlayData(t *testing.T) {
	s := NewOverlayStageFromConfig(DefaultOverlayConfig())
	s.OverlayMaxAge = 500 * time.Millisecond

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "test_channel"
	ctx.FrameID = 1
	ctx.FPS = 30
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.OverlayCtx = &core.OverlayContext{
		Cache: types.NewOverlayCache(),
	}
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Verify DrawConfig was set on context
	if ctx.DrawConfig == nil {
		t.Error("DrawConfig should be set on context after Process")
	}

	// Verify OverlayCtx.Cache has the item
	data := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if data == nil {
		t.Fatal("overlay cache should have data for the channel")
	}
	if data.FrameID != 1 {
		t.Errorf("overlay frameID = %d, want 1", data.FrameID)
	}
	if len(data.Detections) != 1 {
		t.Errorf("overlay detections = %d, want 1", len(data.Detections))
	}
}

func TestOverlayStageV2_NewOverlayStageFromConfig(t *testing.T) {
	cfg := &overlay.OverlayConfig{
		MaxAgeMs:             2000,
		DrawBbox:             true,
		DrawLabel:            true,
		DrawConf:             true,
		DrawMask:             false,
		LineThickness:        3,
		FontScale:            0.5,
		ProximitySafeRatio:   0.2,
		ProximityDangerRatio: 0.8,
	}
	s := NewOverlayStageFromConfig(cfg)

	if s.Name() != core.StageOverlay {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageOverlay)
	}
	if s.OverlayMaxAge != 2*time.Second {
		t.Errorf("OverlayMaxAge = %v, want 2s", s.OverlayMaxAge)
	}

	// Verify draw config was populated
	if s.DrawConfig["draw_bbox"] != true {
		t.Errorf("draw_bbox = %v, want true", s.DrawConfig["draw_bbox"])
	}
	if s.DrawConfig["line_thickness"] != 3 {
		t.Errorf("line_thickness = %v, want 3", s.DrawConfig["line_thickness"])
	}
	if s.DrawConfig["draw_mask"] != false {
		t.Errorf("draw_mask = %v, want false", s.DrawConfig["draw_mask"])
	}
}

func TestOverlayStageV2_NewOverlayStageFromParams(t *testing.T) {
	params := map[string]any{
		"draw_bbox":      false,
		"draw_label":     false,
		"font_scale":     0.6,
		"draw_proximity": true,
	}
	s := NewOverlayStageFromParams(params)

	if s.Name() != core.StageOverlay {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageOverlay)
	}

	// Custom params override defaults
	if s.DrawConfig["draw_bbox"] != false {
		t.Errorf("draw_bbox = %v, want false (overridden)", s.DrawConfig["draw_bbox"])
	}
	if s.DrawConfig["font_scale"] != 0.6 {
		t.Errorf("font_scale = %v, want 0.6", s.DrawConfig["font_scale"])
	}

	// Unspecified params should keep defaults
	if s.DrawConfig["draw_conf"] != true {
		t.Errorf("draw_conf = %v, want true (default)", s.DrawConfig["draw_conf"])
	}
	if s.DrawConfig["line_thickness"] != 2 {
		t.Errorf("line_thickness = %v, want 2 (default)", s.DrawConfig["line_thickness"])
	}
}

func TestDefaultOverlayConfig(t *testing.T) {
	cfg := DefaultOverlayConfig()
	if cfg.MaxAgeMs != 1000 {
		t.Errorf("default MaxAgeMs = %d, want 1000", cfg.MaxAgeMs)
	}
	if cfg.DrawBbox != true {
		t.Error("default DrawBbox should be true")
	}
	if cfg.DrawMask != false {
		t.Error("default DrawMask should be false")
	}
	if cfg.EmaAlpha != 0.75 {
		t.Errorf("default EmaAlpha = %f, want 0.75", cfg.EmaAlpha)
	}
}
