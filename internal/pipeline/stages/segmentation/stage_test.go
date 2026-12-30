package segmentation

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func makeMask(area int) *image.Gray {
	// Create a 100x100 gray image with a rectangular white region
	img := image.NewGray(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100 && y*100 < area; y++ {
		for x := 0; x < 100 && y*100+x < area; x++ {
			img.Pix[y*img.Stride+x] = 255
		}
	}
	return img
}

func TestSegmentationStage_Name(t *testing.T) {
	s := NewSegmentationStage(nil)
	if s.Name() != core.StageSegmentation {
		t.Errorf("expected %s, got %s", core.StageSegmentation, s.Name())
	}
}

func TestSegmentationStage_DefaultConfig(t *testing.T) {
	s := NewSegmentationStage(nil)
	if s.Cfg.MinConf != 0.25 {
		t.Errorf("default MinConf = %f, want 0.25", s.Cfg.MinConf)
	}
	if s.Cfg.MinMaskArea != 100 {
		t.Errorf("default MinMaskArea = %d, want 100", s.Cfg.MinMaskArea)
	}
}

func TestSegmentationStage_ShouldProcess(t *testing.T) {
	s := NewSegmentationStage(nil)

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// Detection with mask → true
	ctx.Detections = []*types.Detection{
		{Mask: makeMask(100), Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with mask present")
	}

	// Detection without mask → still true (has detections)
	ctx2 := core.NewPipelineContext()
	ctx2.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx2) {
		t.Error("ShouldProcess should be true with detections even without masks")
	}
}

func TestSegmentationStage_Process_CalculatesArea(t *testing.T) {
	s := NewSegmentationStage(&SegmentationConfig{MinConf: 0.1, MinMaskArea: 0})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1, ClassName: "person",
			Box:  image.Rect(10, 10, 50, 100),
			Mask: makeMask(500),
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[SegmentationResult](ctx, string(core.DataMasks))
	if data == nil {
		t.Fatal("expected SegmentationResult in StageData")
	}
	if len(data.Masks) != 1 {
		t.Fatalf("got %d masks, want 1", len(data.Masks))
	}
	if data.Masks[0].Area <= 0 {
		t.Errorf("mask area should be > 0, got %d", data.Masks[0].Area)
	}
	if data.Masks[0].ClassName != "person" {
		t.Errorf("className = %s, want person", data.Masks[0].ClassName)
	}
	if data.Masks[0].TrackID != 1 {
		t.Errorf("trackID = %d, want 1", data.Masks[0].TrackID)
	}
	if data.TotalArea <= 0 {
		t.Errorf("totalArea should be > 0, got %d", data.TotalArea)
	}

	// Verify detection attribute was set
	if ctx.Detections[0].Attributes["mask_area"] == nil {
		t.Error("mask_area attribute should be set on detection")
	}
}

func TestSegmentationStage_Process_MinAreaFilter(t *testing.T) {
	s := NewSegmentationStage(&SegmentationConfig{MinConf: 0.1, MinMaskArea: 1000})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 100),
			Mask: makeMask(100), // 100 pixels, below 1000 threshold
		},
		{
			ClassID: 1, Score: 0.9, Box: image.Rect(60, 10, 100, 100),
			Mask: makeMask(5000), // above threshold
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[SegmentationResult](ctx, string(core.DataMasks))
	if len(data.Masks) != 1 {
		t.Fatalf("got %d masks, want 1 (small mask filtered)", len(data.Masks))
	}
	if data.Masks[0].ClassID != 1 {
		t.Errorf("mask classID = %d, want 1", data.Masks[0].ClassID)
	}
}

func TestSegmentationStage_Process_MinConfFilter(t *testing.T) {
	s := NewSegmentationStage(&SegmentationConfig{MinConf: 0.7, MinMaskArea: 0})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.5, Box: image.Rect(10, 10, 50, 100),
			Mask: makeMask(500),
		},
		{
			ClassID: 1, Score: 0.9, Box: image.Rect(60, 10, 100, 100),
			Mask: makeMask(500),
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[SegmentationResult](ctx, string(core.DataMasks))
	if len(data.Masks) != 1 {
		t.Fatalf("got %d masks, want 1 (low conf filtered)", len(data.Masks))
	}
	if data.Masks[0].ClassID != 1 {
		t.Errorf("mask classID = %d, want 1", data.Masks[0].ClassID)
	}
}

func TestSegmentationStage_Process_NoMask(t *testing.T) {
	s := NewSegmentationStage(&SegmentationConfig{MinConf: 0.1, MinMaskArea: 0})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 100),
			Mask: nil,
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[SegmentationResult](ctx, string(core.DataMasks))
	if len(data.Masks) != 0 {
		t.Errorf("expected 0 masks for detection without mask, got %d", len(data.Masks))
	}
}
