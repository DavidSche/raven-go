package stages

import (
	"testing"
)

func TestAnomalyOverlayStage_RejectsOversizedConfigLimit(t *testing.T) {
	if _, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{
		Alpha:         0.4,
		Colormap:      "jet",
		OnlyAnomalous: true,
		MaxMapPixels:  maxOverlayMapPixels + 1,
	}); err == nil {
		t.Fatal("config max_map_pixels above the overlay upper bound must be rejected")
	}
	if _, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{
		Alpha:         0.4,
		Colormap:      "jet",
		OnlyAnomalous: true,
		MaxMapPixels:  maxOverlayMapPixels,
	}); err != nil {
		t.Fatalf("config at the overlay upper bound must be accepted: %v", err)
	}
}
