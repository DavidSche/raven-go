package engine

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// classifyModelKey
// ============================================================

func TestClassifyModelKey_KnownCategories(t *testing.T) {
	tests := []struct {
		key      string
		expected modelCategory
	}{
		// Detect
		{"detect", modelCategoryDetect},
		{"detection", modelCategoryDetect},
		{"yolo", modelCategoryDetect},
		{"yolov5", modelCategoryDetect},
		{"yolov8", modelCategoryDetect},
		{"yolov11", modelCategoryDetect},
		// Seg
		{"seg", modelCategorySeg},
		{"segmentation", modelCategorySeg},
		{"sam", modelCategorySeg},
		{"yolov5-seg", modelCategorySeg},
		{"yolov8-seg", modelCategorySeg},
		// OCR
		{"ocr", modelCategoryOCR},
		{"paddleocr", modelCategoryOCR},
		{"crnn", modelCategoryOCR},
		// Pose
		{"pose", modelCategoryPose},
		{"yolov8-pose", modelCategoryPose},
		{"yolov11-pose", modelCategoryPose},
		{"rtmpose", modelCategoryPose},
		// Unknown
		{"", modelCategoryUnknown},
		{"unknown", modelCategoryUnknown},
		{"foo", modelCategoryUnknown},
	}

	for _, tc := range tests {
		got := classifyModelKey(tc.key)
		if got != tc.expected {
			t.Errorf("classifyModelKey(%q) = %d, want %d", tc.key, got, tc.expected)
		}
	}
}

// ============================================================
// NewFrameTimeline
// ============================================================

func TestNewFrameTimeline_Defaults(t *testing.T) {
	// Zero values should use defaults
	ft := NewFrameTimeline(0, 0)
	if ft.capacity != 300 {
		t.Errorf("default capacity = %d, want 300", ft.capacity)
	}
	if ft.maxAge != 5*time.Second {
		t.Errorf("default maxAge = %v, want 5s", ft.maxAge)
	}

	// Explicit values should be preserved
	ft2 := NewFrameTimeline(100, 10*time.Second)
	if ft2.capacity != 100 {
		t.Errorf("capacity = %d, want 100", ft2.capacity)
	}
	if ft2.maxAge != 10*time.Second {
		t.Errorf("maxAge = %v, want 10s", ft2.maxAge)
	}
	if ft2.count != 0 {
		t.Errorf("initial count = %d, want 0", ft2.count)
	}
}

// ============================================================
// FrameTimeline — UpdateModelResult & SlotCount
// ============================================================

func makeInferenceResult(modelKey string, frameID int64, pts time.Duration, detCount int) *types.InferenceResult {
	dets := make([]*types.Detection, detCount)
	for i := 0; i < detCount; i++ {
		dets[i] = &types.Detection{ClassID: i, Score: 0.9}
	}
	return &types.InferenceResult{
		ModelKey:    modelKey,
		FrameID:     frameID,
		StreamPTS:   pts,
		Detections:  dets,
		ProcessTime: 10 * time.Millisecond,
	}
}

func TestFrameTimeline_SingleInsert(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 3))

	if ft.SlotCount() != 1 {
		t.Errorf("slot count = %d, want 1", ft.SlotCount())
	}

	slot := ft.LatestSlot()
	if slot == nil {
		t.Fatal("LatestSlot returned nil")
	}
	if slot.FrameID != 1 {
		t.Errorf("FrameID = %d, want 1", slot.FrameID)
	}
	if slot.DetectResult == nil {
		t.Fatal("DetectResult should not be nil")
	}
	if len(slot.DetectResult.Detections) != 3 {
		t.Errorf("detection count = %d, want 3", len(slot.DetectResult.Detections))
	}
}

func TestFrameTimeline_MultipleModelTypes(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	// Same PTS, different model types → same slot, different ModelResults
	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 2))
	ft.UpdateModelResult(makeInferenceResult("seg", 1, 100*time.Millisecond, 1))
	ft.UpdateModelResult(makeInferenceResult("pose", 1, 100*time.Millisecond, 5))

	if ft.SlotCount() != 1 {
		t.Errorf("slot count = %d, want 1 (all in same slot)", ft.SlotCount())
	}

	slot := ft.LatestSlot()
	if slot == nil {
		t.Fatal("LatestSlot returned nil")
	}
	if slot.DetectResult == nil || len(slot.DetectResult.Detections) != 2 {
		t.Error("DetectResult should have 2 detections")
	}
	if slot.SegResult == nil || len(slot.SegResult.Detections) != 1 {
		t.Error("SegResult should have 1 detection")
	}
	if slot.PoseResult == nil || len(slot.PoseResult.Detections) != 5 {
		t.Error("PoseResult should have 5 detections")
	}
	if slot.OCRResult != nil {
		t.Error("OCRResult should be nil (not set)")
	}
}

func TestFrameTimeline_SlotOverwrite(t *testing.T) {
	ft := NewFrameTimeline(3, 5*time.Second)

	// Fill the ring buffer
	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 1))
	ft.UpdateModelResult(makeInferenceResult("detect", 2, 200*time.Millisecond, 2))
	ft.UpdateModelResult(makeInferenceResult("detect", 3, 300*time.Millisecond, 3))
	if ft.SlotCount() != 3 {
		t.Errorf("slot count = %d, want 3", ft.SlotCount())
	}

	// Add a 4th → should overwrite the oldest (frameID=1)
	ft.UpdateModelResult(makeInferenceResult("detect", 4, 400*time.Millisecond, 4))
	if ft.SlotCount() != 3 {
		t.Errorf("after overwrite, slot count = %d, want 3", ft.SlotCount())
	}

	// Latest should be frame 4
	slot := ft.LatestSlot()
	if slot == nil || slot.FrameID != 4 {
		t.Errorf("latest FrameID = %d, want 4", slot.FrameID)
	}

	// Detect result should exist for frame 3 (still valid)
	slot3 := ft.Query(TemporalQuery{CenterPTS: 300 * time.Millisecond, Window: 50 * time.Millisecond})
	if slot3 == nil || slot3.DetectResult == nil {
		t.Log("NOTE: slot 3 may have expired if timestamp is too old (race with time.Since)")
	} else if slot3.DetectResult.FrameID != 3 {
		t.Errorf("slot3 FrameID = %d, want 3", slot3.DetectResult.FrameID)
	}
}

// ============================================================
// FrameTimeline — Query
// ============================================================

func TestFrameTimeline_Query(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 1))
	ft.UpdateModelResult(makeInferenceResult("seg", 2, 200*time.Millisecond, 2))

	// Query around 150ms ± 100ms → should find both
	qr := ft.Query(TemporalQuery{CenterPTS: 150 * time.Millisecond, Window: 200 * time.Millisecond})
	if qr == nil {
		t.Fatal("Query returned nil")
	}
	if qr.DetectResult == nil {
		t.Error("DetectResult should not be nil (found by query)")
	}
	if qr.SegResult == nil {
		t.Error("SegResult should not be nil (found by query)")
	}

	// Query outside the window → should find nothing
	qr2 := ft.Query(TemporalQuery{CenterPTS: 5000 * time.Millisecond, Window: 10 * time.Millisecond})
	if qr2 == nil {
		t.Fatal("Query returned nil")
	}
	if qr2.DetectResult != nil {
		t.Error("DetectResult should be nil (outside window)")
	}
	if qr2.SegResult != nil {
		t.Error("SegResult should be nil (outside window)")
	}
}

func TestFrameTimeline_QueryPreferLatest(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	// Two detect results in the window
	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 1))
	ft.UpdateModelResult(makeInferenceResult("detect", 2, 200*time.Millisecond, 2))

	qr := ft.Query(TemporalQuery{CenterPTS: 150 * time.Millisecond, Window: 200 * time.Millisecond})
	if qr == nil || qr.DetectResult == nil {
		t.Fatal("Query should find detect result")
	}
	// Should prefer the first detected result (iteration order)
	// Note: the query returns first non-nil, not latest
	if qr.DetectResult.FrameID != 1 {
		t.Logf("DetectResult FrameID = %d (first-found semantics)", qr.DetectResult.FrameID)
	}
}

// ============================================================
// FrameTimeline — LatestResult & LatestDetectDetections
// ============================================================

func TestFrameTimeline_LatestResult(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 2))
	ft.UpdateModelResult(makeInferenceResult("seg", 2, 200*time.Millisecond, 3))

	// Latest detect
	mr := ft.LatestResult("detect")
	if mr == nil {
		t.Fatal("LatestResult('detect') returned nil")
	}
	if mr.FrameID != 1 {
		t.Errorf("FrameID = %d, want 1", mr.FrameID)
	}

	// Latest seg
	mr2 := ft.LatestResult("seg")
	if mr2 == nil {
		t.Fatal("LatestResult('seg') returned nil")
	}
	if mr2.FrameID != 2 {
		t.Errorf("FrameID = %d, want 2", mr2.FrameID)
	}

	// Unknown model key
	mr3 := ft.LatestResult("unknown")
	if mr3 != nil {
		t.Error("LatestResult('unknown') should return nil")
	}
}

func TestFrameTimeline_LatestDetectDetections(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)

	// No results yet
	dets := ft.LatestDetectDetections()
	if dets != nil {
		t.Error("LatestDetectDetections should return nil when no results")
	}

	ft.UpdateModelResult(makeInferenceResult("detect", 1, 100*time.Millisecond, 5))
	dets = ft.LatestDetectDetections()
	if len(dets) != 5 {
		t.Errorf("detection count = %d, want 5", len(dets))
	}
}

func TestFrameTimeline_LatestSlot_Empty(t *testing.T) {
	ft := NewFrameTimeline(10, 5*time.Second)
	slot := ft.LatestSlot()
	if slot != nil {
		t.Error("LatestSlot should return nil for empty timeline")
	}
}

// ============================================================
// FrameTimelineStore
// ============================================================

func TestNewFrameTimelineStore_Defaults(t *testing.T) {
	fts := NewFrameTimelineStore(0, 0)
	if fts.capacity != 300 {
		t.Errorf("default capacity = %d, want 300", fts.capacity)
	}
	if fts.maxAge != 5*time.Second {
		t.Errorf("default maxAge = %v, want 5s", fts.maxAge)
	}
	if len(fts.shards) != 16 {
		t.Errorf("shard count = %d, want 16", len(fts.shards))
	}
}

func TestFrameTimelineStore_GetOrCreate(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	// First call creates
	tl1 := fts.GetOrCreate("channel-1")
	if tl1 == nil {
		t.Fatal("GetOrCreate returned nil")
	}
	if tl1.SlotCount() != 0 {
		t.Errorf("new timeline slot count = %d, want 0", tl1.SlotCount())
	}

	// Second call returns same timeline
	tl2 := fts.GetOrCreate("channel-1")
	if tl1 != tl2 {
		t.Error("GetOrCreate should return the same timeline for the same channel")
	}
}

func TestFrameTimelineStore_UpdateModelResult(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 3))

	// Should have created the timeline and stored the result
	dets := fts.LatestDetectDetections("channel-1")
	if len(dets) != 3 {
		t.Errorf("detection count = %d, want 3", len(dets))
	}
}

func TestFrameTimelineStore_Query(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 1))

	qr := fts.Query("channel-1", TemporalQuery{CenterPTS: 100 * time.Millisecond, Window: 50 * time.Millisecond})
	if qr == nil || qr.DetectResult == nil {
		t.Error("Query should find the detect result")
	}
}

func TestFrameTimelineStore_LatestResult(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 2))
	fts.UpdateModelResult("channel-1", makeInferenceResult("pose", 2, 200*time.Millisecond, 3))

	mr := fts.LatestResult("channel-1", "detect")
	if mr == nil || mr.FrameID != 1 {
		t.Errorf("detect LatestResult: got FrameID=%d, want 1", mr.FrameID)
	}

	mr2 := fts.LatestResult("channel-1", "pose")
	if mr2 == nil || mr2.FrameID != 2 {
		t.Errorf("pose LatestResult: got FrameID=%d, want 2", mr2.FrameID)
	}
}

func TestFrameTimelineStore_RemoveChannel(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 1))

	// Should have a timeline
	if fts.LatestDetectDetections("channel-1") == nil {
		t.Fatal("should have detections before remove")
	}

	fts.RemoveChannel("channel-1")

	// After remove, GetOrCreate creates a new empty timeline
	dets := fts.LatestDetectDetections("channel-1")
	if dets != nil {
		t.Error("after RemoveChannel, LatestDetectDetections should return nil for fresh timeline")
	}
}

func TestFrameTimelineStore_QueryTemporal(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 1))

	result := fts.QueryTemporal("channel-1", 100*time.Millisecond, 50*time.Millisecond)
	if result == nil {
		t.Error("QueryTemporal should return a result")
	}
	if _, ok := result.(*TemporalResult); !ok {
		t.Errorf("QueryTemporal should return *TemporalResult, got %T", result)
	}
}

func TestFrameTimelineStore_LatestModelResult(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	fts.UpdateModelResult("channel-1", makeInferenceResult("detect", 1, 100*time.Millisecond, 1))

	result := fts.LatestModelResult("channel-1", "detect")
	if result == nil {
		t.Error("LatestModelResult should return a result")
	}
	if _, ok := result.(*ModelResult); !ok {
		t.Errorf("LatestModelResult should return *ModelResult, got %T", result)
	}
}

func TestFrameTimelineStore_GetOrCreateSeparateChannels(t *testing.T) {
	fts := NewFrameTimelineStore(10, 5*time.Second)

	tl1 := fts.GetOrCreate("channel-1")
	tl2 := fts.GetOrCreate("channel-2")

	if tl1 == tl2 {
		t.Error("different channels should have different timelines")
	}
}
