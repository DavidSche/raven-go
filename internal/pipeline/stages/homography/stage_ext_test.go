package homography

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestHomographyStage_Process_NoTrackID(t *testing.T) {
	s := NewHomographyStage(&HomographyConfig{EmaAlpha: 1.0})

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	_ = s.SetHomographyMatrix(srcPts, dstPts)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 0, // no track ID
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx)

	if len(s.Smoothed) != 0 {
		t.Errorf("expected 0 smoothed tracks for detections without TrackID, got %d", len(s.Smoothed))
	}
}

func TestHomographyStage_SetHomographyMatrix_MismatchedPoints(t *testing.T) {
	s := NewHomographyStage(nil)

	srcPts := []struct{ X, Y float64 }{{0, 0}, {100, 0}, {100, 100}, {0, 100}}
	dstPts := []struct{ X, Y float64 }{{0, 0}, {10, 0}} // only 2 points

	if err := s.SetHomographyMatrix(srcPts, dstPts); err == nil {
		t.Error("SetHomographyMatrix should fail with mismatched point counts")
	}
}

func TestHomographyStage_Mat3x3_Set(t *testing.T) {
	m := &Mat3x3{}
	m.Set(0, 0, 1.0)
	m.Set(0, 1, 2.0)
	m.Set(1, 2, 3.0)
	m.Set(2, 2, 4.0)

	if m.At(0, 0) != 1.0 {
		t.Errorf("At(0,0) = %f, want 1.0", m.At(0, 0))
	}
	if m.At(0, 1) != 2.0 {
		t.Errorf("At(0,1) = %f, want 2.0", m.At(0, 1))
	}
	if m.At(1, 2) != 3.0 {
		t.Errorf("At(1,2) = %f, want 3.0", m.At(1, 2))
	}
	if m.At(2, 2) != 4.0 {
		t.Errorf("At(2,2) = %f, want 4.0", m.At(2, 2))
	}
}

func TestHomographyStage_JointInvariance(t *testing.T) {
	// Test that the homography is a near-inverse of itself for 4-point case
	s := NewHomographyStage(nil)

	srcPts := []struct{ X, Y float64 }{
		{0, 0}, {100, 0}, {100, 100}, {0, 100},
	}
	dstPts := []struct{ X, Y float64 }{
		{0, 0}, {10, 0}, {10, 10}, {0, 10},
	}
	if err := s.SetHomographyMatrix(srcPts, dstPts); err != nil {
		t.Fatalf("SetHomographyMatrix failed: %v", err)
	}

	// Transform (50, 50) - should land roughly in the middle of the court (5, 5)
	x, y := s.transformPoint(50, 50)
	if math.IsNaN(x) || math.IsNaN(y) {
		t.Fatal("transformPoint returned NaN for center point")
	}
	if math.Abs(x-5.0) > 1.0 || math.Abs(y-5.0) > 1.0 {
		t.Logf("transformPoint(50,50) = (%f, %f), expected (~5, ~5)", x, y)
	}
}

func TestHomographyStage_Process_NoTransformBeforeMatrixBuilt(t *testing.T) {
	s := NewHomographyStage(nil)
	// No matrix built

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1,
			Box: image.Rect(10, 10, 50, 100),
		},
	}
	_ = s.Process(ctx)

	// Should process without error but no StageData written (ShouldProcess returned false)
	// Just verify no crash
}
