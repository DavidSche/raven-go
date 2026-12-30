package api

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline"
)

func TestConvertPoints(t *testing.T) {
	t.Run("converts 2D points correctly", func(t *testing.T) {
		input := [][]float64{{10.5, 20.3}, {30.1, 40.7}, {50.0, 60.0}}
		got := convertPoints(input)

		if len(got) != 3 {
			t.Fatalf("len = %d, want 3", len(got))
		}
		if got[0].X != 10.5 || got[0].Y != 20.3 {
			t.Errorf("point[0] = (%f, %f), want (10.5, 20.3)", got[0].X, got[0].Y)
		}
		if got[1].X != 30.1 || got[1].Y != 40.7 {
			t.Errorf("point[1] = (%f, %f), want (30.1, 40.7)", got[1].X, got[1].Y)
		}
		if got[2].X != 50.0 || got[2].Y != 60.0 {
			t.Errorf("point[2] = (%f, %f), want (50.0, 60.0)", got[2].X, got[2].Y)
		}
	})

	t.Run("handles empty input", func(t *testing.T) {
		got := convertPoints(nil)
		if len(got) != 0 {
			t.Errorf("len = %d, want 0", len(got))
		}
	})

	t.Run("handles single point", func(t *testing.T) {
		input := [][]float64{{1.0, 2.0}}
		got := convertPoints(input)
		if len(got) != 1 {
			t.Fatalf("len = %d, want 1", len(got))
		}
		if got[0].X != 1.0 || got[0].Y != 2.0 {
			t.Errorf("point[0] = (%f, %f), want (1.0, 2.0)", got[0].X, got[0].Y)
		}
	})

	t.Run("ignores points with insufficient coordinates", func(t *testing.T) {
		input := [][]float64{{1.0}, {2.0, 3.0}, {}}
		got := convertPoints(input)
		if len(got) != 3 {
			t.Fatalf("len = %d, want 3", len(got))
		}
		// First point only has 1 element - should be zero-initialized
		if got[0].X != 0 || got[0].Y != 0 {
			t.Errorf("point[0] = (%f, %f), want (0, 0)", got[0].X, got[0].Y)
		}
		// Second point has 2 elements
		if got[1].X != 2.0 || got[1].Y != 3.0 {
			t.Errorf("point[1] = (%f, %f), want (2.0, 3.0)", got[1].X, got[1].Y)
		}
		// Empty point - zero-initialized
		if got[2].X != 0 || got[2].Y != 0 {
			t.Errorf("point[2] = (%f, %f), want (0, 0)", got[2].X, got[2].Y)
		}
	})
}

func TestConvertROIPolygonsToAssets(t *testing.T) {
	t.Run("converts polygons to assets", func(t *testing.T) {
		polygons := []pipeline.ROIPolygonData{
			{
				Name: "zone-a",
				Type: "polygon",
				Points: [][]float64{
					{0.1, 0.2},
					{0.3, 0.4},
				},
			},
			{
				Name: "zone-b",
				Type: "line",
				Points: [][]float64{
					{0.5, 0.6},
					{0.7, 0.8},
				},
			},
		}

		assets := convertROIPolygonsToAssets(polygons)

		if len(assets) != 2 {
			t.Fatalf("len = %d, want 2", len(assets))
		}
		if assets[0].Name != "zone-a" {
			t.Errorf("assets[0].Name = %q, want %q", assets[0].Name, "zone-a")
		}
		if assets[0].Type != "polygon" {
			t.Errorf("assets[0].Type = %q, want %q", assets[0].Type, "polygon")
		}
		if len(assets[0].Points) != 2 {
			t.Errorf("assets[0].Points len = %d, want 2", len(assets[0].Points))
		}
	})

	t.Run("handles empty input", func(t *testing.T) {
		assets := convertROIPolygonsToAssets(nil)
		if len(assets) != 0 {
			t.Errorf("len = %d, want 0", len(assets))
		}
	})

	t.Run("handles polygon with no points", func(t *testing.T) {
		polygons := []pipeline.ROIPolygonData{
			{
				Name:   "empty-zone",
				Type:   "polygon",
				Points: [][]float64{},
			},
		}
		assets := convertROIPolygonsToAssets(polygons)
		if len(assets) != 1 {
			t.Fatalf("len = %d, want 1", len(assets))
		}
		if len(assets[0].Points) != 0 {
			t.Errorf("Points len = %d, want 0", len(assets[0].Points))
		}
	})
}

func TestGeneratePeerID(t *testing.T) {
	t.Run("generates non-empty peer ID", func(t *testing.T) {
		id := generatePeerID()
		if id == "" {
			t.Error("peer ID should not be empty")
		}
	})

	t.Run("generates unique IDs", func(t *testing.T) {
		id1 := generatePeerID()
		id2 := generatePeerID()
		if id1 == id2 {
			t.Error("peer IDs should be unique")
		}
	})

	t.Run("peer ID is formatted as UUID", func(t *testing.T) {
		id := generatePeerID()
		if len(id) != 36 {
			t.Errorf("UUID length = %d, want 36", len(id))
		}
		// UUID format: xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
		if id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			t.Errorf("UUID format mismatch: %q", id)
		}
	})
}
