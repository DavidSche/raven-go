package stages

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// fakeProvider 可控的轨迹快照提供器
type fakeProvider struct {
	tracks []*types.Track
}

func (f *fakeProvider) GetTrackSnapshots() []*types.Track { return f.tracks }

func liveTrack(id int, x1, y1, x2, y2 int, vx, vy float64, hits int) *types.Track {
	now := time.Now()
	return &types.Track{
		ID:          id,
		ClassID:     3,
		Box:         types.BoundingBox{X1: x1, Y1: y1, X2: x2, Y2: y2},
		Hits:        hits,
		LastSeen:    now,
		CaptureTime: now,
		IsLive:      true,
		VX:          vx,
		VY:          vy,
	}
}

func TestDefaultPredictionConfig(t *testing.T) {
	cfg := DefaultPredictionConfig()
	if !cfg.Enabled || cfg.MaxPredictionAge != 10*time.Second ||
		cfg.MaxFutureMs != time.Second || cfg.MaxBoxShiftPx != 72 || cfg.MinTrackHits != 2 {
		t.Errorf("DefaultPredictionConfig() = %+v", cfg)
	}
}

func TestOverlayPredictor_DisabledReturnsNil(t *testing.T) {
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{liveTrack(1, 100, 100, 200, 200, 10, 10, 5)}},
		PredictionConfig{Enabled: false})
	if got := p.Predict(time.Now().Add(500*time.Millisecond), image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("disabled Predict = %v, want nil", got)
	}
	if got := p.PredictByPTS(time.Second, image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("disabled PredictByPTS = %v, want nil", got)
	}
}

func TestOverlayPredictor_NilProviderReturnsNil(t *testing.T) {
	p := NewTrackerOverlayPredictor(nil, DefaultPredictionConfig())
	if got := p.Predict(time.Now(), image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("nil provider Predict = %v, want nil", got)
	}
	if got := p.PredictByPTS(time.Second, image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("nil provider PredictByPTS = %v, want nil", got)
	}
}

func TestOverlayPredictor_NoTracksReturnsNil(t *testing.T) {
	p := NewTrackerOverlayPredictor(&fakeProvider{}, DefaultPredictionConfig())
	if got := p.Predict(time.Now(), image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("no tracks Predict = %v, want nil", got)
	}
	if got := p.PredictByPTS(time.Second, image.Rect(0, 0, 1920, 1080)); got != nil {
		t.Errorf("no tracks PredictByPTS = %v, want nil", got)
	}
}

func TestOverlayPredictor_Predict_Gating(t *testing.T) {
	tr := liveTrack(1, 100, 100, 200, 200, 0, 0, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())
	capture := time.Now().Add(100 * time.Millisecond)
	bounds := image.Rect(0, 0, 1920, 1080)

	// IsLive=false → nil
	tr.IsLive = false
	if got := p.Predict(capture, bounds); got != nil {
		t.Errorf("dead track Predict = %v, want nil", got)
	}
	tr.IsLive = true

	// Hits < MinTrackHits → nil
	tr.Hits = 1
	if got := p.Predict(capture, bounds); got != nil {
		t.Errorf("low hits Predict = %v, want nil", got)
	}
	tr.Hits = 5

	// LastSeen 零值 → nil
	tr.LastSeen = time.Time{}
	if got := p.Predict(capture, bounds); got != nil {
		t.Errorf("zero LastSeen Predict = %v, want nil", got)
	}
	// LastSeen 太老（> MaxPredictionAge）→ nil
	tr.LastSeen = time.Now().Add(-20 * time.Second)
	if got := p.Predict(capture, bounds); got != nil {
		t.Errorf("stale track Predict = %v, want nil", got)
	}
	tr.LastSeen = time.Now()

	// dtMs <= 0（captureTime 早于 CaptureTime）→ nil
	if got := p.Predict(time.Now().Add(-time.Second), bounds); got != nil {
		t.Errorf("negative dt Predict = %v, want nil", got)
	}
	// dtMs > MaxFutureMs → nil
	if got := p.Predict(time.Now().Add(3*time.Second), bounds); got != nil {
		t.Errorf("too-far Predict = %v, want nil", got)
	}
}

func TestOverlayPredictor_Predict_Extrapolation(t *testing.T) {
	// 速度 0.1 px/ms（=100px/s），dt=500ms → 偏移 (50, 0)，曼哈顿位移 50 ≤ MaxBoxShiftPx 72
	tr := liveTrack(7, 100, 100, 200, 200, 0.1, 0, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	dets := p.Predict(time.Now().Add(500*time.Millisecond), image.Rect(0, 0, 1920, 1080))
	if len(dets) != 1 {
		t.Fatalf("dets = %d, want 1", len(dets))
	}
	d := dets[0]
	if d.TrackID != 7 || d.ClassID != 3 {
		t.Errorf("det id/class = %d/%d, want 7/3", d.TrackID, d.ClassID)
	}
	if d.Box.Min.X != 150 || d.Box.Dx() != 100 {
		t.Errorf("box = %v, want Min.X=150 width=100 (whole box shifted +50 x)", d.Box)
	}
	if d.Attributes["predicted"] != true {
		t.Errorf("attr predicted = %v, want true", d.Attributes["predicted"])
	}
	if d.Score != 0 {
		t.Errorf("Score = %v, want 0", d.Score)
	}
}

func TestOverlayPredictor_Predict_ZeroDtFallbackToLastSeen(t *testing.T) {
	// CaptureTime 为零值 → 回退 LastSeen 计算 dt
	tr := liveTrack(1, 100, 100, 200, 200, 0, 0, 5)
	tr.CaptureTime = time.Time{}
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	// captureTime = LastSeen + 200ms → dt=200ms
	dets := p.Predict(time.Now().Add(200*time.Millisecond), image.Rect(0, 0, 1920, 1080))
	if len(dets) != 1 {
		t.Fatalf("dets = %d, want 1", len(dets))
	}
	if dets[0].Box.Dx() != 100 {
		t.Errorf("box dx = %d, want 100 (vx=0)", dets[0].Box.Dx())
	}
}

func TestOverlayPredictor_Predict_FrameClamp(t *testing.T) {
	// 右移越出画面右边界 → x2 被钳制到 1920（VX=0.1px/ms × 500ms = 50px）
	tr := liveTrack(1, 1800, 100, 1900, 200, 0.1, 0, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	dets := p.Predict(time.Now().Add(500*time.Millisecond), image.Rect(0, 0, 1920, 1080))
	if len(dets) != 1 {
		t.Fatalf("dets = %d, want 1", len(dets))
	}
	if got := dets[0].Box.Max.X; got != 1920 {
		t.Errorf("x2 = %d, want clamped 1920", got)
	}
	if got := dets[0].Box.Min.X; got < 1800 {
		t.Errorf("x1 = %d, want >= 1800", got)
	}
}

func TestOverlayPredictor_Predict_ShrunkBoxDropped(t *testing.T) {
	// 框本身宽高仅 3px（<4）→ 零速外推后仍被最小尺寸检查丢弃
	tr := liveTrack(1, 1, 1, 4, 4, 0, 0, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	dets := p.Predict(time.Now().Add(500*time.Millisecond), image.Rect(0, 0, 1920, 1080))
	if len(dets) != 0 {
		t.Errorf("dets = %d, want 0 (box shrunk below min size)", len(dets))
	}
}

func TestOverlayPredictor_Predict_ShiftTooLargeDropped(t *testing.T) {
	// 位移超过 MaxBoxShiftPx（VX=0.5px/ms × 500ms = 250px > 72）→ 丢弃
	tr := liveTrack(1, 100, 100, 200, 200, 0.5, 0.5, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	dets := p.Predict(time.Now().Add(500*time.Millisecond), image.Rect(0, 0, 1920, 1080))
	if len(dets) != 0 {
		t.Errorf("dets = %d, want 0 (shift > MaxBoxShiftPx)", len(dets))
	}
}

func TestOverlayPredictor_PredictByPTS(t *testing.T) {
	tr := liveTrack(2, 100, 100, 200, 200, 0.1, 0, 5)
	tr.CaptureTime = time.Time{} // 不走 CaptureTime 分支
	tr.LastPTS = 500 * time.Millisecond
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	// PTS 前进 500ms → dt=500ms → shift (50,50)
	dets := p.PredictByPTS(time.Second, image.Rect(0, 0, 1920, 1080))
	if len(dets) != 1 {
		t.Fatalf("dets = %d, want 1", len(dets))
	}
	if dets[0].TrackID != 2 {
		t.Errorf("TrackID = %d, want 2", dets[0].TrackID)
	}
}

func TestOverlayPredictor_PredictByPTS_Gating(t *testing.T) {
	tr := liveTrack(1, 100, 100, 200, 200, 0.1, 0.1, 5)
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())
	bounds := image.Rect(0, 0, 1920, 1080)

	// LastPTS=0 → nil
	if got := p.PredictByPTS(time.Second, bounds); got != nil {
		t.Errorf("zero LastPTS PredictByPTS = %v, want nil", got)
	}
	// streamPTS=0 → nil
	tr.LastPTS = 100 * time.Millisecond
	if got := p.PredictByPTS(0, bounds); got != nil {
		t.Errorf("zero streamPTS PredictByPTS = %v, want nil", got)
	}
	// dt<=0（streamPTS 早于 LastPTS）→ nil
	if got := p.PredictByPTS(50*time.Millisecond, bounds); got != nil {
		t.Errorf("negative dt PredictByPTS = %v, want nil", got)
	}
	// dt > MaxFutureMs → nil
	if got := p.PredictByPTS(5*time.Second, bounds); got != nil {
		t.Errorf("too-far PredictByPTS = %v, want nil", got)
	}
}

func TestOverlayPredictor_PredictByPTS_NoFrameBoundsNoClamp(t *testing.T) {
	// 空 bounds（宽高 0）→ 跳过钳制分支，原样外推
	// VX=0.05px/ms × dt=1000ms → dx=50，曼哈顿位移 50 ≤ 72
	tr := liveTrack(1, 100, 100, 200, 200, 0.05, 0, 5)
	tr.LastPTS = 500 * time.Millisecond
	p := NewTrackerOverlayPredictor(&fakeProvider{tracks: []*types.Track{tr}}, DefaultPredictionConfig())

	dets := p.PredictByPTS(1500*time.Millisecond, image.Rectangle{})
	if len(dets) != 1 {
		t.Fatalf("dets = %d, want 1", len(dets))
	}
	if dets[0].Box.Max.X != 250 {
		t.Errorf("x2 = %d, want 250 (no clamp)", dets[0].Box.Max.X)
	}
}
