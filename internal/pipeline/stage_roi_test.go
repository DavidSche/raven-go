package pipeline

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── CropROI ─────────────────────────────────────────────────────────────

func TestCropROI(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	box := image.Rect(10, 10, 50, 50)

	cropped := CropROI(img, box)
	if cropped == nil {
		t.Fatal("CropROI returned nil")
	}
	bounds := cropped.Bounds()
	if bounds.Dx() != 40 || bounds.Dy() != 40 {
		t.Errorf("cropped size = %dx%d, want 40x40", bounds.Dx(), bounds.Dy())
	}
}

func TestCropROI_EmptyBox(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	box := image.Rect(0, 0, 0, 0) // empty

	cropped := CropROI(img, box)
	if cropped != nil {
		t.Error("CropROI should return nil for empty box")
	}
}

func TestCropROI_OutsideBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	box := image.Rect(200, 200, 250, 250) // completely outside

	cropped := CropROI(img, box)
	if cropped != nil {
		t.Error("CropROI should return nil for box outside image bounds")
	}
}

func TestCropROI_PartialOverlap(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	box := image.Rect(80, 80, 120, 120) // partially overlapping

	cropped := CropROI(img, box)
	if cropped == nil {
		t.Fatal("CropROI returned nil for partial overlap")
	}
	bounds := cropped.Bounds()
	if bounds.Dx() != 20 || bounds.Dy() != 20 {
		t.Errorf("cropped size = %dx%d, want 20x20", bounds.Dx(), bounds.Dy())
	}
}

// ─── DetectionsToRegions ──────────────────────────────────────────────────

func TestDetectionsToRegions(t *testing.T) {
	dets := []*types.Detection{
		{ClassID: 0, ClassName: "person", Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, ClassName: "car", Score: 0.8, TrackID: 2, Box: image.Rect(60, 60, 100, 100)},
	}
	regions := DetectionsToRegions(dets, "detect")
	if len(regions) != 2 {
		t.Fatalf("got %d regions, want 2", len(regions))
	}
	if regions[0].Label != "person" || regions[0].TrackID != 1 {
		t.Errorf("first region: label=%s trackID=%d, want person/1", regions[0].Label, regions[0].TrackID)
	}
	if regions[1].Label != "car" || regions[1].TrackID != 2 {
		t.Errorf("second region: label=%s trackID=%d, want car/2", regions[1].Label, regions[1].TrackID)
	}
}

func TestDetectionsToRegions_FiltersZeroTrackID(t *testing.T) {
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, TrackID: 0, Box: image.Rect(60, 60, 100, 100)}, // no track ID
		{ClassID: 2, Score: 0.7, TrackID: -1, Box: image.Rect(10, 10, 30, 30)},  // negative track ID
	}
	regions := DetectionsToRegions(dets, "detect")
	if len(regions) != 1 {
		t.Fatalf("got %d regions, want 1 (only trackID>0)", len(regions))
	}
	if regions[0].TrackID != 1 {
		t.Errorf("region TrackID = %d, want 1", regions[0].TrackID)
	}
}
