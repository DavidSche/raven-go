package mask_analyzer

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 辅助 ─────────────────────────────────────────────────────────────────

func newMADet(classID int, score float32, x1, y1, x2, y2 int) *types.Detection {
	return &types.Detection{
		ClassID:   classID,
		ClassName: "",
		Score:     score,
		Box:       image.Rect(x1, y1, x2, y2),
	}
}

func newMACtx(dets []*types.Detection, fw, fh int) *core.PipelineContext {
	ctx := core.NewPipelineContext()
	ctx.Detections = dets
	ctx.FrameID = 1
	ctx.FrameWidth = fw
	ctx.FrameHeight = fh
	ctx.Timestamp = time.Now()
	return ctx
}

// ─── 创建与名称 ────────────────────────────────────────────────────────────

func TestMaskAnalyzerStage_New(t *testing.T) {
	s := NewMaskAnalyzerStage(nil)
	if s == nil {
		t.Fatal("NewMaskAnalyzerStage(nil) returned nil")
	}
	if s.Name() != core.StageMaskAnalyzer {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageMaskAnalyzer)
	}
	// Default config should have expected values
	if s.Cfg == nil {
		t.Fatal("default config should not be nil")
	}
	if s.Cfg.ConfThreshold != 0.7 {
		t.Errorf("default ConfThreshold = %f, want 0.7", s.Cfg.ConfThreshold)
	}
	if s.Cfg.FrameCountThreshold != 3 {
		t.Errorf("default FrameCountThreshold = %d, want 3", s.Cfg.FrameCountThreshold)
	}
	if s.Cfg.AreaRatioThreshold != 0.05 {
		t.Errorf("default AreaRatioThreshold = %f, want 0.05", s.Cfg.AreaRatioThreshold)
	}
	if s.Metrics == nil {
		t.Error("Metrics map should be initialized")
	}
}

func TestMaskAnalyzerStage_New_CustomConfig(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0.5,
		FrameCountThreshold: 5,
		AreaRatioThreshold:  0.1,
		TargetClassIDs:      []int{0, 2},
	}
	s := NewMaskAnalyzerStage(cfg)
	if s.Cfg.ConfThreshold != 0.5 {
		t.Errorf("ConfThreshold = %f, want 0.5", s.Cfg.ConfThreshold)
	}
	if s.Cfg.FrameCountThreshold != 5 {
		t.Errorf("FrameCountThreshold = %d, want 5", s.Cfg.FrameCountThreshold)
	}
	if s.Cfg.AreaRatioThreshold != 0.1 {
		t.Errorf("AreaRatioThreshold = %f, want 0.1", s.Cfg.AreaRatioThreshold)
	}
	if len(s.Cfg.TargetClassIDs) != 2 {
		t.Errorf("TargetClassIDs length = %d, want 2", len(s.Cfg.TargetClassIDs))
	}
}

// ─── ShouldProcess ────────────────────────────────────────────────────────

func TestMaskAnalyzerStage_ShouldProcess(t *testing.T) {
	s := NewMaskAnalyzerStage(nil)

	// Empty detections → false
	if s.ShouldProcess(newMACtx(nil, 1920, 1080)) {
		t.Error("ShouldProcess should be false with nil detections")
	}
	if s.ShouldProcess(newMACtx([]*types.Detection{}, 1920, 1080)) {
		t.Error("ShouldProcess should be false with empty detections")
	}

	// With detections → true
	if !s.ShouldProcess(newMACtx([]*types.Detection{newMADet(0, 0.9, 0, 0, 50, 50)}, 1920, 1080)) {
		t.Error("ShouldProcess should be true with detections")
	}
}

// ─── Process: zero frame area (no-op) ─────────────────────────────────────

func TestMaskAnalyzerStage_Process_ZeroFrameArea(t *testing.T) {
	s := NewMaskAnalyzerStage(nil)
	ctx := newMACtx([]*types.Detection{newMADet(0, 0.9, 0, 0, 50, 50)}, 0, 0)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process with zero frame area failed: %v", err)
	}
	// No metrics should be created
	if len(s.Metrics) != 0 {
		t.Errorf("zero frame area: metrics created = %d, want 0", len(s.Metrics))
	}
}

// ─── Process: confidence threshold ────────────────────────────────────────

func TestMaskAnalyzerStage_Process_ConfThreshold(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0.5,
		FrameCountThreshold: 1,
		AreaRatioThreshold:  0,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)
	dets := []*types.Detection{
		newMADet(0, 0.9, 0, 0, 50, 50),     // above threshold
		newMADet(0, 0.3, 50, 50, 100, 100), // below threshold, should be skipped
	}
	// Frame 1000x1000, box areas: 2500 and 2500
	// area ratio = 2500/1e6 = 0.0025, but area ratio threshold = 0, so no filtering
	ctx := newMACtx(dets, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	// Only the high-confidence detection should be considered
	if len(s.Metrics) != 1 {
		t.Fatalf("after conf filter: metrics = %d, want 1", len(s.Metrics))
	}
	if _, ok := s.Metrics[0]; !ok {
		t.Error("class 0 metric should exist")
	}
}

// ─── Process: target class filtering ──────────────────────────────────────

func TestMaskAnalyzerStage_Process_TargetClasses(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 1,
		AreaRatioThreshold:  0,
		TargetClassIDs:      []int{1, 3},
	}
	s := NewMaskAnalyzerStage(cfg)
	dets := []*types.Detection{
		newMADet(0, 0.9, 0, 0, 50, 50),       // not in target → skip
		newMADet(1, 0.9, 50, 50, 100, 100),   // in target → analyze
		newMADet(2, 0.9, 100, 100, 150, 150), // not in target → skip
		newMADet(3, 0.9, 150, 150, 200, 200), // in target → analyze
	}
	ctx := newMACtx(dets, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(s.Metrics) != 2 {
		t.Fatalf("target class filter: metrics = %d, want 2", len(s.Metrics))
	}
	if _, ok := s.Metrics[1]; !ok {
		t.Error("class 1 metric should exist")
	}
	if _, ok := s.Metrics[3]; !ok {
		t.Error("class 3 metric should exist")
	}
}

// ─── Process: area ratio calculation ──────────────────────────────────────

func TestMaskAnalyzerStage_Process_AreaRatio(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 1,
		AreaRatioThreshold:  0,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	// Box: 100x100 = 10000, Frame: 1000x1000 = 1e6
	// Area ratio = 10000/1e6 = 0.01
	dets := []*types.Detection{newMADet(0, 0.9, 50, 50, 150, 150)}
	ctx := newMACtx(dets, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	m, ok := s.Metrics[0]
	if !ok {
		t.Fatal("class 0 metric should exist")
	}
	if math.Abs(m.AreaRatio-0.01) > 1e-9 {
		t.Errorf("AreaRatio = %f, want 0.01", m.AreaRatio)
	}

	// Detection attributes should be set
	if dets[0].Attributes == nil {
		t.Fatal("detection attributes should not be nil")
	}
	ar, ok := dets[0].Attributes["mask_area_ratio"]
	if !ok {
		t.Fatal("mask_area_ratio attribute missing")
	}
	arVal, ok := ar.(float64)
	if !ok {
		t.Fatalf("mask_area_ratio type = %T, want float64", ar)
	}
	if math.Abs(arVal-1.0) > 0.01 {
		t.Errorf("mask_area_ratio value = %f, want 1.0 (0.01 * 100)", arVal)
	}
}

// ─── Process: consecutive frame counting ──────────────────────────────────

func TestMaskAnalyzerStage_Process_ConsecutiveFrames(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 3,
		AreaRatioThreshold:  0.005, // 0.5% → box 100x100 / 1000x1000 = 1% > 0.5% ✓
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	det := newMADet(0, 0.9, 50, 50, 150, 150)

	for frameID := int64(1); frameID <= 2; frameID++ {
		ctx := newMACtx([]*types.Detection{det}, 1000, 1000)
		ctx.FrameID = frameID
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Frame %d failed: %v", frameID, err)
		}
		if s.Metrics[0].ConsecFrames != int(frameID) {
			t.Errorf("Frame %d: ConsecFrames = %d, want %d", frameID, s.Metrics[0].ConsecFrames, frameID)
		}
		if s.Metrics[0].AlertTriggered {
			t.Errorf("Frame %d: AlertTriggered should be false (need %d frames)", frameID, cfg.FrameCountThreshold)
		}
	}

	// Frame 3 should trigger the alert
	ctx3 := newMACtx([]*types.Detection{det}, 1000, 1000)
	ctx3.FrameID = 3
	if err := s.Process(ctx3); err != nil {
		t.Fatalf("Frame 3 failed: %v", err)
	}
	if s.Metrics[0].ConsecFrames != 3 {
		t.Errorf("Frame 3: ConsecFrames = %d, want 3", s.Metrics[0].ConsecFrames)
	}
	if !s.Metrics[0].AlertTriggered {
		t.Error("Frame 3: AlertTriggered should be true")
	}
}

// ─── Process: alert triggered ─────────────────────────────────────────────

func TestMaskAnalyzerStage_Process_AlertTriggered(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 2,
		AreaRatioThreshold:  0.001,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	det := newMADet(0, 0.9, 50, 50, 150, 150) // 10000 area / 1e6 frame = 0.01 > 0.001

	// Frame 1: area above threshold, consec=1
	ctx1 := newMACtx([]*types.Detection{det}, 1000, 1000)
	ctx1.FrameID = 1
	if err := s.Process(ctx1); err != nil {
		t.Fatal(err)
	}
	// No alert yet (need 2 frames)

	// Frame 2: area above threshold, consec=2 → alert triggered
	ctx2 := newMACtx([]*types.Detection{det}, 1000, 1000)
	ctx2.FrameID = 2
	if err := s.Process(ctx2); err != nil {
		t.Fatal(err)
	}

	// Check that alerts were added to StageData
	result := core.GetStageData[MaskAnalyzerResult](ctx2, string(core.DataMaskMetrics))
	if result == nil {
		t.Fatal("MaskAnalyzerResult should be in StageData")
	}
	if len(result.Alerts) != 1 {
		t.Fatalf("alerts = %d, want 1", len(result.Alerts))
	}
	if result.Alerts[0].ClassID != 0 {
		t.Errorf("alert ClassID = %d, want 0", result.Alerts[0].ClassID)
	}
	if result.Alerts[0].Frames != 2 {
		t.Errorf("alert Frames = %d, want 2", result.Alerts[0].Frames)
	}
}

// ─── Process: alert resets when area drops below threshold ────────────────

func TestMaskAnalyzerStage_Process_AlertReset(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 2,
		AreaRatioThreshold:  0.01,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	// Large box: area ratio = 0.02 > 0.01 ✓
	largeDet := newMADet(0, 0.9, 0, 0, 200, 100) // 20000/1e6 = 0.02
	// Small box: area ratio = 0.001 < 0.01 ✗
	smallDet := newMADet(0, 0.9, 0, 0, 20, 50) // 1000/1e6 = 0.001

	// Frame 1: large box → consec=1
	ctx1 := newMACtx([]*types.Detection{largeDet}, 1000, 1000)
	ctx1.FrameID = 1
	if err := s.Process(ctx1); err != nil {
		t.Fatal(err)
	}

	// Frame 2: large box → consec=2 → alert triggered
	ctx2 := newMACtx([]*types.Detection{largeDet}, 1000, 1000)
	ctx2.FrameID = 2
	if err := s.Process(ctx2); err != nil {
		t.Fatal(err)
	}

	result2 := core.GetStageData[MaskAnalyzerResult](ctx2, string(core.DataMaskMetrics))
	if len(result2.Alerts) != 1 {
		t.Fatalf("after frame 2: alerts = %d, want 1", len(result2.Alerts))
	}
	if !s.Metrics[0].AlertTriggered {
		t.Error("after frame 2: AlertTriggered should be true")
	}

	// Frame 3: small box → area ratio below threshold → consec=0 → alert reset
	ctx3 := newMACtx([]*types.Detection{smallDet}, 1000, 1000)
	ctx3.FrameID = 3
	if err := s.Process(ctx3); err != nil {
		t.Fatal(err)
	}
	if s.Metrics[0].ConsecFrames != 0 {
		t.Errorf("after frame 3: ConsecFrames = %d, want 0", s.Metrics[0].ConsecFrames)
	}
	if s.Metrics[0].AlertTriggered {
		t.Error("after frame 3: AlertTriggered should be false (area below threshold)")
	}
}

// ─── Process: multiple classes ────────────────────────────────────────────

func TestMaskAnalyzerStage_Process_MultipleClasses(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 1,
		AreaRatioThreshold:  0,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	dets := []*types.Detection{
		newMADet(0, 0.9, 0, 0, 100, 100),     // class 0
		newMADet(1, 0.9, 100, 100, 200, 200), // class 1
	}
	ctx := newMACtx(dets, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(s.Metrics) != 2 {
		t.Fatalf("metrics = %d, want 2", len(s.Metrics))
	}
	// Both classes should have area_ratio = 0.01
	for _, classID := range []int{0, 1} {
		m, ok := s.Metrics[classID]
		if !ok {
			t.Errorf("class %d metric missing", classID)
			continue
		}
		if math.Abs(m.AreaRatio-0.01) > 1e-9 {
			t.Errorf("class %d AreaRatio = %f, want 0.01", classID, m.AreaRatio)
		}
	}
}

// ─── Process: detection attributes ───────────────────────────────────────

func TestMaskAnalyzerStage_Process_DetectionAttributes(t *testing.T) {
	cfg := &MaskAnalyzerConfig{
		ConfThreshold:       0,
		FrameCountThreshold: 1,
		AreaRatioThreshold:  0,
		TargetClassIDs:      nil,
	}
	s := NewMaskAnalyzerStage(cfg)

	det := newMADet(0, 0.9, 50, 50, 150, 150)
	ctx := newMACtx([]*types.Detection{det}, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Detection should have mask_area_ratio and mask_consec_frames
	if det.Attributes == nil {
		t.Fatal("detection attributes should not be nil")
	}
	if _, ok := det.Attributes["mask_area_ratio"]; !ok {
		t.Error("mask_area_ratio missing")
	}
	cf, ok := det.Attributes["mask_consec_frames"]
	if !ok {
		t.Error("mask_consec_frames missing")
	}
	if cf != 1 {
		t.Errorf("mask_consec_frames = %d, want 1", cf)
	}
}

// ─── Process: StageData result ────────────────────────────────────────────

func TestMaskAnalyzerStage_Process_StageData(t *testing.T) {
	s := NewMaskAnalyzerStage(nil)

	det := newMADet(0, 0.9, 50, 50, 150, 150)
	ctx := newMACtx([]*types.Detection{det}, 1000, 1000)
	ctx.FrameID = 5
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	result := core.GetStageData[MaskAnalyzerResult](ctx, string(core.DataMaskMetrics))
	if result == nil {
		t.Fatal("MaskAnalyzerResult should be in StageData")
	}
	if result.Metrics == nil {
		t.Fatal("result.Metrics should not be nil")
	}
	m, ok := result.Metrics[0]
	if !ok {
		t.Fatal("class 0 should be in metrics")
	}
	if m.ClassID != 0 {
		t.Errorf("ClassID = %d, want 0", m.ClassID)
	}
}

// ─── Process: multiple boxes same class (area accumulates) ────────────────

func TestMaskAnalyzerStage_Process_AccumulatedArea(t *testing.T) {
	s := NewMaskAnalyzerStage(nil)

	// Two boxes of class 0, each 50x50 = 2500, total = 5000
	dets := []*types.Detection{
		newMADet(0, 0.9, 0, 0, 50, 50),
		newMADet(0, 0.9, 100, 100, 150, 150),
	}
	ctx := newMACtx(dets, 1000, 1000)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	m, ok := s.Metrics[0]
	if !ok {
		t.Fatal("class 0 metric should exist")
	}
	// Area ratio = (2500 + 2500) / 1e6 = 0.005
	if math.Abs(m.AreaRatio-0.005) > 1e-9 {
		t.Errorf("AreaRatio = %f, want 0.005", m.AreaRatio)
	}
}
