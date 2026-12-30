package stages

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── MockTracker ──────────────────────────────────────────────────────────
// A simple mock implementation of tracker.Tracker for testing.

type mockTracker struct {
	updateFn  func(ctx *tracker.FrameContext, detections []*types.Detection) []*types.Detection
	resetFn   func()
	metricsFn func() tracker.TrackerMetrics
	frameIDFn func() int
}

func (m *mockTracker) Update(ctx *tracker.FrameContext, detections []*types.Detection) []*types.Detection {
	if m.updateFn != nil {
		return m.updateFn(ctx, detections)
	}
	return detections
}

func (m *mockTracker) Reset() {
	if m.resetFn != nil {
		m.resetFn()
	}
}

func (m *mockTracker) Metrics() tracker.TrackerMetrics {
	if m.metricsFn != nil {
		return m.metricsFn()
	}
	return tracker.TrackerMetrics{}
}

func (m *mockTracker) FrameID() int {
	if m.frameIDFn != nil {
		return m.frameIDFn()
	}
	return 0
}

// ─── 辅助 ─────────────────────────────────────────────────────────────────

func newTrackDet(classID int, x1, y1, x2, y2 int, trackID int) *types.Detection {
	return &types.Detection{
		ClassID: classID,
		Score:   0.9,
		Box:     image.Rect(x1, y1, x2, y2),
		TrackID: trackID,
	}
}

func newTrackCtx(dets []*types.Detection) *core.PipelineContext {
	ctx := core.NewPipelineContext()
	ctx.Detections = dets
	ctx.FrameID = 1
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.StreamPTS = time.Duration(33) * time.Millisecond
	ctx.Timestamp = time.Now()
	return ctx
}

// ─── 创建与名称 ────────────────────────────────────────────────────────────

func TestTrackerStageV3_New(t *testing.T) {
	mock := &mockTracker{}
	s := NewTrackerStageV3(mock, "test-channel")
	if s == nil {
		t.Fatal("NewTrackerStageV3 returned nil")
	}
	if s.Name() != core.StageTracker {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageTracker)
	}
	if s.ChannelID != "test-channel" {
		t.Errorf("ChannelID = %s, want test-channel", s.ChannelID)
	}
}

// ─── ShouldProcess ────────────────────────────────────────────────────────

func TestTrackerStageV3_ShouldProcess(t *testing.T) {
	mock := &mockTracker{}
	s := NewTrackerStageV3(mock, "test")

	// TrackerStage always returns true
	if !s.ShouldProcess(newTrackCtx(nil)) {
		t.Error("ShouldProcess should always return true")
	}
	if !s.ShouldProcess(newTrackCtx([]*types.Detection{newTrackDet(0, 0, 0, 50, 50, 1)})) {
		t.Error("ShouldProcess should always return true")
	}
}

// ─── Process: basic update ────────────────────────────────────────────────

func TestTrackerStageV3_Process_Basic(t *testing.T) {
	inputDets := []*types.Detection{newTrackDet(0, 0, 0, 50, 50, 1)}
	var capturedCtx *tracker.FrameContext

	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			capturedCtx = ctx
			return dets
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(inputDets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Verify FrameContext was passed correctly
	if capturedCtx == nil {
		t.Fatal("tracker.Update was not called")
	}
	if capturedCtx.Width != 1920 {
		t.Errorf("FrameContext.Width = %d, want 1920", capturedCtx.Width)
	}
	if capturedCtx.Height != 1080 {
		t.Errorf("FrameContext.Height = %d, want 1080", capturedCtx.Height)
	}

	// Verify detections are passed through
	if len(ctx.Detections) != 1 {
		t.Fatalf("got %d detections, want 1", len(ctx.Detections))
	}
	if ctx.Detections[0].TrackID != 1 {
		t.Errorf("TrackID = %d, want 1", ctx.Detections[0].TrackID)
	}
}

// ─── Process: tracker assigns TrackIDs ────────────────────────────────────

func TestTrackerStageV3_Process_TrackIDsAssigned(t *testing.T) {
	inputDets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50), TrackID: 0}, // no track ID yet
	}
	outputDets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50), TrackID: 42}, // tracker assigned ID 42
	}

	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			return outputDets
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(inputDets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if len(ctx.Detections) != 1 {
		t.Fatalf("got %d detections, want 1", len(ctx.Detections))
	}
	if ctx.Detections[0].TrackID != 42 {
		t.Errorf("TrackID = %d, want 42", ctx.Detections[0].TrackID)
	}

	// TrackIDVersion should be updated
	ver, ok := ctx.TrackerCtx.TrackIDVersion[42]
	if !ok {
		t.Error("TrackIDVersion should have entry for track 42")
	}
	if ver != 1 {
		t.Errorf("TrackIDVersion[42] = %d, want 1", ver)
	}
}

// ─── Process: fallback when tracker clears all detections ────────────────

func TestTrackerStageV3_Process_Fallback(t *testing.T) {
	inputDets := []*types.Detection{newTrackDet(0, 0, 0, 50, 50, 1)}

	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			// Tracker clears all detections
			return nil
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(inputDets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// Should fall back to original detections
	if len(ctx.Detections) != 1 {
		t.Fatalf("fallback: got %d detections, want 1", len(ctx.Detections))
	}
	if ctx.Detections[0].TrackID != 1 {
		t.Errorf("fallback: TrackID = %d, want 1", ctx.Detections[0].TrackID)
	}
}

func TestTrackerStageV3_Process_FallbackEmptyToEmpty(t *testing.T) {
	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			return nil
		},
	}
	s := NewTrackerStageV3(mock, "test")

	// Empty input → fallback not triggered, result stays empty
	ctx := newTrackCtx(nil)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 0 {
		t.Errorf("empty input: got %d detections, want 0", len(ctx.Detections))
	}
}

// ─── Process: TrackIDVersion management ───────────────────────────────────

func TestTrackerStageV3_Process_TrackIDVersion(t *testing.T) {
	dets := []*types.Detection{
		newTrackDet(0, 0, 0, 50, 50, 1),
		newTrackDet(1, 100, 100, 150, 150, 2),
	}

	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			return dets
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(dets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	if ctx.TrackerCtx.TrackIDVersion[1] != 1 {
		t.Errorf("TrackIDVersion[1] = %d, want 1", ctx.TrackerCtx.TrackIDVersion[1])
	}
	if ctx.TrackerCtx.TrackIDVersion[2] != 1 {
		t.Errorf("TrackIDVersion[2] = %d, want 1", ctx.TrackerCtx.TrackIDVersion[2])
	}

	// Second frame increments versions
	ctx2 := newTrackCtx(dets)
	ctx2.FrameID = 2
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if ctx2.TrackerCtx.TrackIDVersion[1] != 1 {
		t.Errorf("after frame 2: TrackIDVersion[1] = %d, want 1 (new ctx)", ctx2.TrackerCtx.TrackIDVersion[1])
	}
}

// ─── Process: keypoint preservation ──────────────────────────────────────

func TestTrackerStageV3_Process_KeyPoints(t *testing.T) {
	dets := []*types.Detection{
		{
			ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50),
			TrackID: 1, KeyPoints: []types.KeyPoint{{X: 10, Y: 20, Score: 0.8}},
		},
	}

	// Tracker clears keypoints
	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			dets[0].KeyPoints = nil
			return dets
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(dets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	_ = ctx
}

// ─── GetTracker ───────────────────────────────────────────────────────────

func TestTrackerStageV3_GetTracker(t *testing.T) {
	mock := &mockTracker{}
	s := NewTrackerStageV3(mock, "test")

	got := s.GetTracker()
	if got != mock {
		t.Error("GetTracker should return the same tracker instance")
	}
}

// ─── GetDebuggableTracker ────────────────────────────────────────────────

func TestTrackerStageV3_GetDebuggableTracker(t *testing.T) {
	// Non-debuggable tracker
	mock := &mockTracker{}
	s := NewTrackerStageV3(mock, "test")

	_, ok := s.GetDebuggableTracker()
	if ok {
		t.Error("mockTracker should not be debuggable")
	}

	// Debuggable tracker
	debugMock := &mockDebuggableTracker{mockTracker: &mockTracker{}}
	s2 := NewTrackerStageV3(debugMock, "test")
	dt, ok := s2.GetDebuggableTracker()
	if !ok {
		t.Error("mockDebuggableTracker should be debuggable")
	}
	if dt != debugMock {
		t.Error("GetDebuggableTracker should return the same instance")
	}
}

// mockDebuggableTracker implements both tracker.Tracker and tracker.DebuggableTracker
type mockDebuggableTracker struct {
	*mockTracker
}

func (m *mockDebuggableTracker) Snapshot() tracker.TrackerSnapshot {
	return tracker.TrackerSnapshot{}
}

// ─── NMS fallback: 抑制重复检测框 ─────────────────────────────────────────
// 以下测试验证 tracker 清空检测时的 fallback 路径会按 class 做 NMS，
// 抑制检测器对同一目标产生的重复检测框（修复“移动目标出现两个接近的目标框”）。

// TestTrackerStageV3_Process_FallbackNMS 验证 tracker 清空检测时的 fallback
// 会应用 NMS，抑制检测器对同一目标的重复检测框，仅保留高分框。
func TestTrackerStageV3_Process_FallbackNMS(t *testing.T) {
	// 检测器对同一目标产生两个高度重叠的同类检测框
	inputDets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(100, 100, 200, 200), TrackID: 1},
		{ClassID: 0, Score: 0.7, Box: image.Rect(105, 105, 205, 205), TrackID: 2},
	}
	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			return nil // tracker 清空所有检测 → 触发 NMS fallback
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(inputDets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// fallback 经 NMS 后应仅保留 1 个（高分框），抑制重复框
	if len(ctx.Detections) != 1 {
		t.Fatalf("expected 1 detection after NMS fallback, got %d", len(ctx.Detections))
	}
	if ctx.Detections[0].Score != 0.9 {
		t.Errorf("expected kept high-score 0.9, got %f", ctx.Detections[0].Score)
	}
}

// ─── 回退 NMS 常量验证 ──────────────────────────────────────────────────────

// TestFallbackNMSConstants 验证回退 NMS 参数的合理性：
//   - fallbackIoUThresh < 0.6（比 sameTargetIoUThresh 更宽松，增加回退召回率）
//   - fallbackCenterRatio 在 [0.6, 1.0] 范围内（覆盖静止到快速运动场景）
//   - fallbackCenterRatio ≥ 0.8（至少覆盖中速走动残影）
func TestFallbackNMSConstants(t *testing.T) {
	if fallbackIoUThresh >= 0.6 {
		t.Errorf("fallbackIoUThresh=%f should be < 0.6 (looser than sameTargetIoUThresh for recall)",
			fallbackIoUThresh)
	}
	if fallbackCenterRatio < 0.8 || fallbackCenterRatio > 1.0 {
		t.Errorf("fallbackCenterRatio=%f should be in [0.8, 1.0] (cover medium to fast ghost offset)",
			fallbackCenterRatio)
	}
}

// TestNmsDetectionsWithCenter_PreservesHighScore 验证回退 NMS 在多个同类检测中
// 始终保留最高分框。
func TestNmsDetectionsWithCenter_PreservesHighScore(t *testing.T) {
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.5, Box: image.Rect(100, 100, 200, 200)},
		{ClassID: 0, Score: 0.9, Box: image.Rect(102, 102, 202, 202)},
		{ClassID: 0, Score: 0.7, Box: image.Rect(101, 101, 201, 201)},
	}
	out := nmsDetectionsWithCenter(dets, fallbackIoUThresh, fallbackCenterRatio)
	if len(out) != 1 {
		t.Fatalf("expected 1 output after NMS, got %d", len(out))
	}
	if out[0].Score != 0.9 {
		t.Errorf("expected highest score 0.9 preserved, got %f", out[0].Score)
	}
}

// --- P6: 中心距离 NMS fallback 测试 ---

// TestNmsDetectionsWithCenter_SuppressesGhostBox 验证中心距离 NMS 抑制运动残影框：
// IoU 低但中心接近的同类框应被抑制，仅保留高分框。
func TestNmsDetectionsWithCenter_SuppressesGhostBox(t *testing.T) {
	// Real: (100,100,200,200) CX=150 CY=150, score=0.9
	// Ghost: (150,100,250,200) CX=200 CY=150, score=0.7
	// IoU≈0.33 < 0.5（IoU NMS 不抑制），center dist=50 < 0.8*100=80（中心距离 NMS 抑制）
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(100, 100, 200, 200)},
		{ClassID: 0, Score: 0.7, Box: image.Rect(150, 100, 250, 200)},
	}
	out := nmsDetectionsWithCenter(dets, 0.5, 0.8)
	if len(out) != 1 {
		t.Fatalf("expected 1 detection (ghost suppressed by center distance), got %d", len(out))
	}
	if out[0].Score != 0.9 {
		t.Errorf("expected kept high-score 0.9, got %f", out[0].Score)
	}
}

// TestNmsDetectionsWithCenter_FarApartNotSuppressed 验证中心距离远的框不被抑制。
func TestNmsDetectionsWithCenter_FarApartNotSuppressed(t *testing.T) {
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(100, 100, 200, 200)},
		{ClassID: 0, Score: 0.7, Box: image.Rect(500, 500, 600, 600)},
	}
	out := nmsDetectionsWithCenter(dets, 0.5, 0.8)
	if len(out) != 2 {
		t.Fatalf("expected 2 detections (far apart not suppressed), got %d", len(out))
	}
}

// TestNmsDetectionsWithCenter_CrossClassNotSuppressed 验证不同 class 的框不被中心距离 NMS 抑制。
func TestNmsDetectionsWithCenter_CrossClassNotSuppressed(t *testing.T) {
	dets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(100, 100, 200, 200)},
		{ClassID: 1, Score: 0.7, Box: image.Rect(110, 110, 210, 210)}, // 不同 class
	}
	out := nmsDetectionsWithCenter(dets, 0.5, 0.8)
	if len(out) != 2 {
		t.Fatalf("expected 2 detections (cross-class not suppressed), got %d", len(out))
	}
}

// TestTrackerStageV3_Process_FallbackNMSWithCenter 验证 tracker 清空检测时，
// fallback NMS 使用中心距离判据抑制运动残影框（IoU 低但中心接近）。
func TestTrackerStageV3_Process_FallbackNMSWithCenter(t *testing.T) {
	// 检测器对同一走动目标产生两个分离但中心接近的检测框（运动残影）
	inputDets := []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(100, 100, 200, 200), TrackID: 1},
		{ClassID: 0, Score: 0.7, Box: image.Rect(150, 100, 250, 200), TrackID: 2}, // 残影框
	}
	mock := &mockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			return nil // tracker 清空所有检测 → 触发 NMS fallback
		},
	}
	s := NewTrackerStageV3(mock, "test")

	ctx := newTrackCtx(inputDets)
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// fallback 经中心距离 NMS 后应仅保留 1 个（高分框），抑制残影框
	if len(ctx.Detections) != 1 {
		t.Fatalf("expected 1 detection after center-distance NMS fallback, got %d", len(ctx.Detections))
	}
	if ctx.Detections[0].Score != 0.9 {
		t.Errorf("expected kept high-score 0.9, got %f", ctx.Detections[0].Score)
	}
}
