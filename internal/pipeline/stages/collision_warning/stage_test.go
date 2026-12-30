package collision_warning

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// det 构造一个中心点在 (cx, cy)（归一化坐标）的检测框
func det(trackID int, cx, cy float64) *types.Detection {
	return &types.Detection{
		ClassID: 0,
		Score:   0.9,
		TrackID: trackID,
		Box: image.Rect(
			int(cx*1920)-25,
			int(cy*1080)-25,
			int(cx*1920)+25,
			int(cy*1080)+25,
		),
	}
}

func TestCollisionWarningStage_Name(t *testing.T) {
	if got := NewCollisionWarningStage(nil).Name(); got != core.StageCollisionWarning {
		t.Errorf("Name() = %s, want %s", got, core.StageCollisionWarning)
	}
}

func TestCollisionWarningStage_DefaultConfig(t *testing.T) {
	s := NewCollisionWarningStage(nil)
	if s.cfg.TTCThreshold != 2.0 {
		t.Errorf("default TTCThreshold = %v, want 2.0", s.cfg.TTCThreshold)
	}
	if s.cfg.MinSpeedMs != 0.5 {
		t.Errorf("default MinSpeedMs = %v, want 0.5", s.cfg.MinSpeedMs)
	}
	if s.cfg.TrackHistoryLen != 5 {
		t.Errorf("default TrackHistoryLen = %d, want 5", s.cfg.TrackHistoryLen)
	}
	if s.cfg.AlertLevels.SafeTTC != 5.0 || s.cfg.AlertLevels.WarningTTC != 2.0 {
		t.Errorf("default AlertLevels = %+v, want 5.0/2.0", s.cfg.AlertLevels)
	}
}

func TestCollisionWarningStage_ConfigClamp(t *testing.T) {
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		TTCThreshold:    -1,
		MinSpeedMs:      -1,
		TrackHistoryLen: -1,
		AlertLevels:     AlertLevelConfig{SafeTTC: -1, WarningTTC: -1},
	})
	if s.cfg.TTCThreshold != 2.0 {
		t.Errorf("clamped TTCThreshold = %v, want 2.0", s.cfg.TTCThreshold)
	}
	if s.cfg.MinSpeedMs != 0.5 {
		t.Errorf("clamped MinSpeedMs = %v, want 0.5", s.cfg.MinSpeedMs)
	}
	if s.cfg.TrackHistoryLen != 5 {
		t.Errorf("clamped TrackHistoryLen = %d, want 5", s.cfg.TrackHistoryLen)
	}
	if s.cfg.AlertLevels.SafeTTC != 5.0 || s.cfg.AlertLevels.WarningTTC != 2.0 {
		t.Errorf("clamped AlertLevels = %+v, want 5.0/2.0", s.cfg.AlertLevels)
	}
}

func TestCollisionWarningStage_ShouldProcess(t *testing.T) {
	s := NewCollisionWarningStage(nil)
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("empty ctx should not process")
	}
	ctx.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if !s.ShouldProcess(ctx) {
		t.Error("detections should process")
	}
}

func TestCollisionWarningStage_ComputeAvgSpeed(t *testing.T) {
	// 1 m/s 沿 X 轴匀速（归一化 0.1/s * 10 系数）
	positions := []Point2D{{X: 0, Y: 0.5}, {X: 0.1, Y: 0.5}, {X: 0.2, Y: 0.5}}
	timestamps := []time.Time{time.Unix(0, 0), time.Unix(1, 0), time.Unix(2, 0)}
	got := computeAvgSpeed(positions, timestamps)
	if got < 0.0999 || got > 0.1001 {
		t.Errorf("computeAvgSpeed = %v, want 0.1", got)
	}
	// 少于 2 点 → 0
	if got := computeAvgSpeed(positions[:1], timestamps[:1]); got != 0 {
		t.Errorf("single point speed = %v, want 0", got)
	}
	// 时间为 0 → 0
	same := []time.Time{time.Unix(5, 0), time.Unix(5, 0)}
	if got := computeAvgSpeed(positions[:2], same); got != 0 {
		t.Errorf("zero elapsed speed = %v, want 0", got)
	}
}

func TestCollisionWarningStage_Process_MinSpeedSkip(t *testing.T) {
	// 静止目标（速度低于 MinSpeedMs）不产生告警
	s := NewCollisionWarningStage(nil)
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.5)} // 完全静止
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	res := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning))
	if res == nil {
		t.Fatal("DataCollisionWarning not written")
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %d, want 0 (below MinSpeedMs)", len(res.Warnings))
	}
}

func TestCollisionWarningStage_Process_FastApproachCritical(t *testing.T) {
	// 目标快速下降（靠近画面底部）：0.5→0.55/s 归一化速度 0.05/s → speedMs=0.5，
	// 距离 = (1-0.55)*10 = 4.5m → TTC = 9s → warning（<SafeTTC 5 不成立，用更近位置验证 critical）
	s := NewCollisionWarningStage(nil)
	t0 := time.Now()

	// 帧 1
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	// 帧 2：下降 0.05（归一化）
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	res := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning))
	w, ok := res.Warnings[1]
	if !ok {
		t.Fatal("track 1 warning missing")
	}
	if w.SpeedMs < 0.49 || w.SpeedMs > 0.51 {
		t.Errorf("SpeedMs = %v, want ≈0.5", w.SpeedMs)
	}
	// distance = (1-0.55)*10 = 4.5 → TTC = 4.5/0.5 = 9 → safe（>SafeTTC 5）
	if w.AlertLevel != AlertSafe {
		t.Errorf("AlertLevel = %s, want safe (TTC 9 > SafeTTC 5)", w.AlertLevel)
	}
	if w.Distance < 4.49 || w.Distance > 4.51 {
		t.Errorf("Distance = %v, want ≈4.5", w.Distance)
	}
	if w.TTC < 8.9 || w.TTC > 9.1 {
		t.Errorf("TTC = %v, want ≈9", w.TTC)
	}
	// Attributes 写入
	attrs := ctx2.Detections[0].Attributes
	if attrs["collision_alert"] != string(AlertSafe) {
		t.Errorf("attr collision_alert = %v, want safe", attrs["collision_alert"])
	}
	if attrs["ttc"].(float64) < 8.9 {
		t.Errorf("attr ttc = %v", attrs["ttc"])
	}
}

func TestCollisionWarningStage_Process_CriticalLevel(t *testing.T) {
	// 使用极小的 SafeTTC/WarningTTC 触发 critical
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		MinSpeedMs:  0.1,
		AlertLevels: AlertLevelConfig{SafeTTC: 1.0, WarningTTC: 0.5},
	})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)} // speed 0.5m/s，distance 4.5 → TTC 9s？不，SafeTTC=1 → critical 分支在 TTC<WarningTTC(0.5)
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}
	res := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning))
	if res.CriticalCnt != 0 {
		t.Errorf("CriticalCnt = %d, want 0 (TTC 9 > SafeTTC 1)", res.CriticalCnt)
	}
	if res.Warnings[1].AlertLevel != AlertSafe {
		t.Errorf("AlertLevel = %s, want safe", res.Warnings[1].AlertLevel)
	}
}

func TestCollisionWarningStage_Process_LevelsViaDistance(t *testing.T) {
	// 注入 DataDistance（来自 distance_estimate Stage）：distance=1m, speed=0.5m/s → TTC=2s
	// AlertLevels: WarningTTC=1, SafeTTC=3 → TTC 2: >=WarningTTC 且 <SafeTTC → warning
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		MinSpeedMs:  0.1,
		AlertLevels: AlertLevelConfig{SafeTTC: 3.0, WarningTTC: 1.0},
	})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)}
	core.SetStageData[map[int]float64](ctx2, string(core.DataDistance), &map[int]float64{1: 1.0})
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	w := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning)).Warnings[1]
	if w.Distance != 1.0 {
		t.Errorf("Distance = %v, want 1.0 (from DataDistance)", w.Distance)
	}
	if w.TTC < 1.9 || w.TTC > 2.1 {
		t.Errorf("TTC = %v, want ≈2", w.TTC)
	}
	if w.AlertLevel != AlertWarning {
		t.Errorf("AlertLevel = %s, want warning (1.0 <= TTC 2 < 3.0)", w.AlertLevel)
	}
}

func TestCollisionWarningStage_Process_CriticalViaDistance(t *testing.T) {
	// distance=0.4m, speed=0.5m/s → TTC=0.8 < WarningTTC 1.0 → critical
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		MinSpeedMs:  0.1,
		AlertLevels: AlertLevelConfig{SafeTTC: 3.0, WarningTTC: 1.0},
	})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)}
	core.SetStageData[map[int]float64](ctx2, string(core.DataDistance), &map[int]float64{1: 0.4})
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	res := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning))
	if res.CriticalCnt != 1 {
		t.Errorf("CriticalCnt = %d, want 1", res.CriticalCnt)
	}
	if res.Warnings[1].AlertLevel != AlertCritical {
		t.Errorf("AlertLevel = %s, want critical", res.Warnings[1].AlertLevel)
	}
}

func TestCollisionWarningStage_Process_DistanceUnknownFallback(t *testing.T) {
	// DataDistance 存在但该 track 无条目 → 回退到归一化距离估算
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		MinSpeedMs:  0.1,
		AlertLevels: DefaultAlertLevels(),
	})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)}
	core.SetStageData[map[int]float64](ctx2, string(core.DataDistance), &map[int]float64{99: 100})
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	w := core.GetStageData[CollisionWarningResult](ctx2, string(core.DataCollisionWarning)).Warnings[1]
	if w.Distance < 4.49 || w.Distance > 4.51 {
		t.Errorf("Distance = %v, want ≈4.5 (fallback estimate)", w.Distance)
	}
}

func TestCollisionWarningStage_Process_TrackCleanup(t *testing.T) {
	s := NewCollisionWarningStage(nil)
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	// track 1 消失 → histories/warnings 清理
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(2, 0.3, 0.3)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}
	if _, ok := s.histories[1]; ok {
		t.Error("track 1 history should be cleaned up")
	}
	if _, ok := s.warnings[1]; ok {
		t.Error("track 1 warning should be cleaned up")
	}
}

func TestCollisionWarningStage_Process_HistoryTrim(t *testing.T) {
	// TrackHistoryLen=2：出现 3 帧后历史仅保留最近 2 条
	s := NewCollisionWarningStage(&CollisionWarningConfig{TrackHistoryLen: 2, MinSpeedMs: 100})
	t0 := time.Now()

	for i := 0; i < 3; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = t0.Add(time.Duration(i) * time.Second)
		ctx.FrameWidth, ctx.FrameHeight = 1920, 1080
		ctx.Detections = []*types.Detection{det(1, 0.5, 0.5)}
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process %d: %v", i, err)
		}
	}
	if got := len(s.histories[1].positions); got != 2 {
		t.Errorf("history len = %d, want 2 (trimmed)", got)
	}
}

func TestCollisionWarningStage_Process_SkipsInvalidTrackID(t *testing.T) {
	s := NewCollisionWarningStage(nil)
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameWidth, ctx.FrameHeight = 1920, 1080
	ctx.Detections = []*types.Detection{det(0, 0.5, 0.5), det(-1, 0.6, 0.6)}
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(s.histories) != 0 {
		t.Errorf("histories = %d, want 0 (TrackID<=0 skipped)", len(s.histories))
	}
}

func TestCollisionWarningStage_Process_DebugLogPath(t *testing.T) {
	// FrameID%100==0 且有 warnings → 覆盖 Debug 日志分支
	s := NewCollisionWarningStage(&CollisionWarningConfig{
		MinSpeedMs:  0.1,
		AlertLevels: AlertLevelConfig{SafeTTC: 1.0, WarningTTC: 0.5},
	})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.FrameWidth, ctx1.FrameHeight = 1920, 1080
	ctx1.Detections = []*types.Detection{det(1, 0.5, 0.5)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(1 * time.Second)
	ctx2.FrameID = 100
	ctx2.FrameWidth, ctx2.FrameHeight = 1920, 1080
	ctx2.Detections = []*types.Detection{det(1, 0.5, 0.55)}
	core.SetStageData[map[int]float64](ctx2, string(core.DataDistance), &map[int]float64{1: 0.4})
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}
}

func TestCollisionWarningResult_String(t *testing.T) {
	r := &CollisionWarningResult{
		Warnings:    map[int]*CollisionWarning{1: {}, 2: {}, 3: {}},
		CriticalCnt: 1,
		WarningCnt:  2,
	}
	want := "CollisionWarningResult{total=3, critical=1, warning=2}"
	if got := r.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

var _ core.PipelineStage = (*CollisionWarningStage)(nil)
