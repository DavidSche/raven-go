package dwell_time

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func det(trackID int) *types.Detection {
	return &types.Detection{ClassID: 0, Score: 0.9, TrackID: trackID}
}

func TestDwellTimeStage_Name(t *testing.T) {
	if got := NewDwellTimeStage(nil).Name(); got != core.StageDwellTime {
		t.Errorf("Name() = %s, want %s", got, core.StageDwellTime)
	}
}

func TestDwellTimeStage_DefaultConfig(t *testing.T) {
	s := NewDwellTimeStage(nil)
	if s.cfg.ThresholdMs != 5000 {
		t.Errorf("default ThresholdMs = %d, want 5000", s.cfg.ThresholdMs)
	}
	if s.cfg.MaxTracks != 256 {
		t.Errorf("default MaxTracks = %d, want 256", s.cfg.MaxTracks)
	}
	if !s.cfg.ResetOnExit {
		t.Error("default ResetOnExit = false, want true")
	}
	if !s.allTracks {
		t.Error("nil cfg TrackIDs should track all tracks")
	}
}

func TestDwellTimeStage_ConfigClamp(t *testing.T) {
	s := NewDwellTimeStage(&DwellTimeConfig{ThresholdMs: -1, MaxTracks: -1})
	if s.cfg.ThresholdMs != 5000 {
		t.Errorf("clamped ThresholdMs = %d, want 5000", s.cfg.ThresholdMs)
	}
	if s.cfg.MaxTracks != 256 {
		t.Errorf("clamped MaxTracks = %d, want 256", s.cfg.MaxTracks)
	}
}

func TestDwellTimeStage_TrackIDFilter(t *testing.T) {
	s := NewDwellTimeStage(&DwellTimeConfig{TrackIDs: []int{7}})
	if s.allTracks {
		t.Error("TrackIDs=[7] should restrict track set")
	}
	if !s.trackSet[7] {
		t.Error("trackSet should contain 7")
	}

	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{det(1), det(7)}
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if _, ok := s.entries[1]; ok {
		t.Error("track 1 not in TrackIDs, should be ignored")
	}
	if _, ok := s.entries[7]; !ok {
		t.Error("track 7 should be tracked")
	}
}

func TestDwellTimeStage_ShouldProcess(t *testing.T) {
	s := NewDwellTimeStage(nil)
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("empty ctx should not process")
	}
	ctx.Detections = []*types.Detection{det(1)}
	if !s.ShouldProcess(ctx) {
		t.Error("detections should process")
	}
}

func TestDwellTimeStage_ShouldProcess_WithExistingEntries(t *testing.T) {
	s := NewDwellTimeStage(nil)
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if s.ShouldProcess(ctx) {
		t.Error("no detections and no entries should not process")
	}

	// 注入一条驻留记录后（无新检测）应继续处理
	s.entries[9] = &DwellEntry{TrackID: 9, State: "inside", EnterTime: ctx.Timestamp, LastSeen: ctx.Timestamp}
	if !s.ShouldProcess(ctx) {
		t.Error("existing entries should trigger ShouldProcess")
	}
}

func TestDwellTimeStage_Process_NewTrack(t *testing.T) {
	s := NewDwellTimeStage(nil)
	now := time.Now()
	ctx := core.NewPipelineContext()
	ctx.Timestamp = now
	ctx.Detections = []*types.Detection{det(1)}

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}

	entry, ok := s.entries[1]
	if !ok {
		t.Fatal("track 1 entry not created")
	}
	if entry.State != "inside" {
		t.Errorf("state = %s, want inside", entry.State)
	}
	if !entry.EnterTime.Equal(now) || !entry.LastSeen.Equal(now) {
		t.Error("EnterTime/LastSeen should be set to ctx.Timestamp")
	}
	if entry.DwellMs != 0 {
		t.Errorf("DwellMs = %d, want 0 on enter", entry.DwellMs)
	}

	res := core.GetStageData[DwellTimeResult](ctx, string(core.DataDwellTime))
	if res == nil {
		t.Fatal("DataDwellTime not written")
	}
	if res.Active != 1 || res.Threshold != 5000 {
		t.Errorf("result = active %d threshold %d, want 1/5000", res.Active, res.Threshold)
	}
}

func TestDwellTimeStage_Process_DwellMsAccumulates(t *testing.T) {
	s := NewDwellTimeStage(nil)
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(3 * time.Second)
	ctx2.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	entry := s.entries[1]
	if entry.DwellMs != 3000 {
		t.Errorf("DwellMs = %d, want 3000", entry.DwellMs)
	}
	if got := ctx2.Detections[0].Attributes["dwell_ms"].(int64); got != 3000 {
		t.Errorf("attr dwell_ms = %d, want 3000", got)
	}
	if got := ctx2.Detections[0].Attributes["dwell_state"].(string); got != "inside" {
		t.Errorf("attr dwell_state = %s, want inside", got)
	}
}

func TestDwellTimeStage_Process_SkipsInvalidTrackID(t *testing.T) {
	s := NewDwellTimeStage(nil)
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{det(0), det(-3)}
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if len(s.entries) != 0 {
		t.Errorf("entries = %d, want 0 (TrackID<=0 skipped)", len(s.entries))
	}
}

func TestDwellTimeStage_Process_ExitAfterMaxMissFrames(t *testing.T) {
	s := NewDwellTimeStage(nil)
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	// 连续 maxMissFrames 帧未出现 → exited
	for i := 0; i < maxMissFrames; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = t0.Add(time.Duration(i+1) * time.Second)
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process miss %d: %v", i, err)
		}
	}

	entry := s.entries[1]
	if entry.State != "exited" {
		t.Fatalf("state = %s, want exited", entry.State)
	}
	if !entry.ExitTime.Equal(t0.Add(maxMissFrames * time.Second)) {
		t.Errorf("ExitTime = %v, want %v", entry.ExitTime, t0.Add(maxMissFrames*time.Second))
	}
	if entry.DwellMs != 0 {
		t.Errorf("DwellMs = %d, want 0 (1s seen → exit at frame boundary)", entry.DwellMs)
	}
	if entry.CumulativeMs != 0 {
		t.Errorf("CumulativeMs = %d, want 0", entry.CumulativeMs)
	}
	if _, ok := s.missCount[1]; ok {
		t.Error("missCount should be cleared after exit")
	}
}

func TestDwellTimeStage_Process_ExitAccumulatesDwell(t *testing.T) {
	s := NewDwellTimeStage(nil)
	t0 := time.Now()

	// 出现 2 秒后消失
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(2 * time.Second)
	ctx2.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}
	for i := 0; i < maxMissFrames; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = ctx2.Timestamp.Add(time.Duration(i+1) * time.Second)
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process miss %d: %v", i, err)
		}
	}
	if got := s.entries[1].CumulativeMs; got != 2000 {
		t.Errorf("CumulativeMs = %d, want 2000", got)
	}
	if got := s.entries[1].DwellMs; got != 2000 {
		t.Errorf("DwellMs = %d, want 2000", got)
	}
}

func TestDwellTimeStage_Process_ReenterResetOnExit(t *testing.T) {
	// ResetOnExit=true：重进后重新计时
	s := NewDwellTimeStage(&DwellTimeConfig{ResetOnExit: true})
	t0 := time.Now()

	enter := func(ts time.Time) {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = ts
		ctx.Detections = []*types.Detection{det(1)}
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process: %v", err)
		}
	}
	miss := func(start time.Time, n int) {
		for i := 0; i < n; i++ {
			ctx := core.NewPipelineContext()
			ctx.Timestamp = start.Add(time.Duration(i+1) * time.Second)
			if err := s.Process(ctx); err != nil {
				t.Fatalf("Process miss: %v", err)
			}
		}
	}

	enter(t0)
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(4 * time.Second)
	ctx2.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}
	miss(ctx2.Timestamp, maxMissFrames)

	// 重进：ResetOnExit=true → EnterTime 重置，DwellMs 归零
	enter(ctx2.Timestamp.Add(maxMissFrames * time.Second))
	entry := s.entries[1]
	if entry.State != "inside" {
		t.Fatalf("state = %s, want inside after re-enter", entry.State)
	}
	if !entry.EnterTime.Equal(ctx2.Timestamp.Add(maxMissFrames * time.Second)) {
		t.Errorf("EnterTime = %v, want reset to re-enter time", entry.EnterTime)
	}
	if entry.DwellMs != 0 {
		t.Errorf("DwellMs = %d, want 0 after reset re-enter", entry.DwellMs)
	}
	if !entry.ExitTime.IsZero() {
		t.Errorf("ExitTime = %v, want zero (cleared on re-enter)", entry.ExitTime)
	}
}

func TestDwellTimeStage_Process_ReenterCumulative(t *testing.T) {
	// ResetOnExit=false：重进后保留 EnterTime 累计
	s := NewDwellTimeStage(&DwellTimeConfig{ResetOnExit: false})
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	for i := 0; i < maxMissFrames; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = t0.Add(time.Duration(i+1) * time.Second)
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process miss %d: %v", i, err)
		}
	}
	exited := s.entries[1]

	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(maxMissFrames * time.Second)
	ctx2.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process re-enter: %v", err)
	}
	entry := s.entries[1]
	if !entry.EnterTime.Equal(exited.EnterTime) {
		t.Error("ResetOnExit=false should keep original EnterTime")
	}
	// ResetOnExit=false 不重置 EnterTime：DwellMs 按原始 EnterTime 重算（重进点距 t0 = maxMissFrames 秒）
	if entry.DwellMs != int64(maxMissFrames*1000) {
		t.Errorf("DwellMs = %d, want %d (recomputed from original EnterTime)", entry.DwellMs, int64(maxMissFrames*1000))
	}
}

func TestDwellTimeStage_Process_EvictOldest(t *testing.T) {
	s := NewDwellTimeStage(&DwellTimeConfig{MaxTracks: 2})
	t0 := time.Now()

	// track 1 最先出现（最久未活跃）
	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}

	// track 2 稍后出现并保持活跃
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(10 * time.Second)
	ctx2.Detections = []*types.Detection{det(2)}
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process 2: %v", err)
	}

	// track 3 进入触发淘汰 → 最久未活跃的 track 1 被淘汰
	ctx3 := core.NewPipelineContext()
	ctx3.Timestamp = t0.Add(20 * time.Second)
	ctx3.Detections = []*types.Detection{det(3)}
	if err := s.Process(ctx3); err != nil {
		t.Fatalf("Process 3: %v", err)
	}

	if _, ok := s.entries[1]; ok {
		t.Error("track 1 (oldest) should have been evicted")
	}
	if _, ok := s.entries[2]; !ok {
		t.Error("track 2 should remain")
	}
	if _, ok := s.entries[3]; !ok {
		t.Error("track 3 should be added")
	}
	if len(s.entries) != 2 {
		t.Errorf("entries = %d, want 2 (MaxTracks)", len(s.entries))
	}
}

func TestDwellTimeStage_Process_ExpireExitedEntries(t *testing.T) {
	s := NewDwellTimeStage(nil)
	t0 := time.Now()

	ctx1 := core.NewPipelineContext()
	ctx1.Timestamp = t0
	ctx1.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx1); err != nil {
		t.Fatalf("Process 1: %v", err)
	}
	for i := 0; i < maxMissFrames; i++ {
		ctx := core.NewPipelineContext()
		ctx.Timestamp = t0.Add(time.Duration(i+1) * time.Second)
		if err := s.Process(ctx); err != nil {
			t.Fatalf("Process miss %d: %v", i, err)
		}
	}
	if len(s.entries) != 1 {
		t.Fatalf("entries = %d, want 1 (exited but not expired)", len(s.entries))
	}

	// 6 分钟后（>5 分钟过期窗口）再处理 → exited 记录被清理
	ctx2 := core.NewPipelineContext()
	ctx2.Timestamp = t0.Add(6 * time.Minute)
	if err := s.Process(ctx2); err != nil {
		t.Fatalf("Process expire: %v", err)
	}
	if len(s.entries) != 0 {
		t.Errorf("entries = %d, want 0 (exited entry expired)", len(s.entries))
	}
}

func TestDwellTimeStage_Process_DebugLogPath(t *testing.T) {
	// FrameID%100==0 且有 entries → 覆盖 Debug 日志分支（不 panic 即可）
	s := NewDwellTimeStage(nil)
	ctx := core.NewPipelineContext()
	ctx.Timestamp = time.Now()
	ctx.FrameID = 200
	ctx.Detections = []*types.Detection{det(1)}
	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process: %v", err)
	}
}

func TestDwellTimeResult_String(t *testing.T) {
	r := &DwellTimeResult{Active: 2, Entries: map[int]*DwellEntry{1: {}, 2: {}}, Threshold: 5000}
	want := "DwellTimeResult{active=2, total=2, threshold=5000ms}"
	if got := r.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

var _ core.PipelineStage = (*DwellTimeStage)(nil)
