package ocr

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestOCRStage_Name(t *testing.T) {
	s := NewOCRStage(nil)
	if s.Name() != core.StageOCR {
		t.Errorf("expected %s, got %s", core.StageOCR, s.Name())
	}
}

func TestOCRStage_DefaultConfig(t *testing.T) {
	s := NewOCRStage(nil)
	if s.Cfg.MinConf != 0.5 {
		t.Errorf("default MinConf = %f, want 0.5", s.Cfg.MinConf)
	}
	if s.Cfg.Language != "en" {
		t.Errorf("default Language = %s, want en", s.Cfg.Language)
	}
}

func TestOCRStage_ShouldProcess(t *testing.T) {
	s := NewOCRStage(nil)

	// No detections → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false with no detections")
	}

	// With detections → true
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
	}
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with detections")
	}
}

func TestOCRStage_Process_ExtractsText(t *testing.T) {
	s := NewOCRStage(&OCRConfig{MinConf: 0.3})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, TrackID: 1, ClassName: "text",
			Box: image.Rect(10, 10, 200, 50),
			Attributes: map[string]any{
				"ocr_text": "Hello World",
				"ocr_conf": 0.85,
			},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[OCRResult](ctx, string(core.DataOCRResult))
	if data == nil {
		t.Fatal("expected ocr_result in StageData")
	}
	if len(data.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(data.Items))
	}
	if data.Items[0].Text != "Hello World" {
		t.Errorf("text = %q, want %q", data.Items[0].Text, "Hello World")
	}
	if data.Items[0].Score != 0.85 {
		t.Errorf("score = %f, want 0.85", data.Items[0].Score)
	}
	if data.Items[0].TrackID != 1 {
		t.Errorf("trackID = %d, want 1", data.Items[0].TrackID)
	}
}

func TestOCRStage_Process_MinConfFilter(t *testing.T) {
	s := NewOCRStage(&OCRConfig{MinConf: 0.7})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.5, Box: image.Rect(10, 10, 50, 50),
			Attributes: map[string]any{"ocr_text": "low"},
		},
		{
			ClassID: 1, Score: 0.9, Box: image.Rect(60, 10, 100, 50),
			Attributes: map[string]any{"ocr_text": "high", "ocr_conf": 0.85},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[OCRResult](ctx, string(core.DataOCRResult))
	if data == nil {
		t.Fatal("expected ocr_result in StageData")
	}
	if len(data.Items) != 1 {
		t.Fatalf("got %d items, want 1 (low conf filtered)", len(data.Items))
	}
	if data.Items[0].Text != "high" {
		t.Errorf("text = %q, want %q", data.Items[0].Text, "high")
	}
}

func TestOCRStage_Process_TargetClasses(t *testing.T) {
	s := NewOCRStage(&OCRConfig{MinConf: 0.3, TargetClasses: []int{1}})

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 50),
			Attributes: map[string]any{"ocr_text": "skip"},
		},
		{
			ClassID: 1, Score: 0.9, Box: image.Rect(60, 10, 100, 50),
			Attributes: map[string]any{"ocr_text": "keep"},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[OCRResult](ctx, string(core.DataOCRResult))
	if len(data.Items) != 1 || data.Items[0].Text != "keep" {
		t.Errorf("expected only 'keep', got %d items", len(data.Items))
	}
}

func TestOCRStage_Process_NoOcrAttr(t *testing.T) {
	s := NewOCRStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 50),
			Attributes: nil, // no ocr_text
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[OCRResult](ctx, string(core.DataOCRResult))
	if data == nil {
		t.Fatal("expected ocr_result in StageData")
	}
	if len(data.Items) != 0 {
		t.Errorf("expected 0 items when no ocr_text attr, got %d", len(data.Items))
	}
}

func TestOCRStage_Process_EmptyText(t *testing.T) {
	s := NewOCRStage(nil)

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(10, 10, 50, 50),
			Attributes: map[string]any{"ocr_text": ""},
		},
	}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	data := core.GetStageData[OCRResult](ctx, string(core.DataOCRResult))
	if len(data.Items) != 0 {
		t.Errorf("expected 0 items for empty text, got %d", len(data.Items))
	}
}
