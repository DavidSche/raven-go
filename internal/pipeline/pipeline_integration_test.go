package pipeline

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/tracker"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 集成测试：多 Stage 组合执行 ────────────────────────────────────────────

// inlineMockTracker — 最小 mock，用于集成测试
type inlineMockTracker struct {
	updateFn func(ctx *tracker.FrameContext, detections []*types.Detection) []*types.Detection
}

func (m *inlineMockTracker) Update(ctx *tracker.FrameContext, detections []*types.Detection) []*types.Detection {
	if m.updateFn != nil {
		return m.updateFn(ctx, detections)
	}
	return detections
}
func (m *inlineMockTracker) Reset()                          {}
func (m *inlineMockTracker) Metrics() tracker.TrackerMetrics { return tracker.TrackerMetrics{} }
func (m *inlineMockTracker) FrameID() int                    { return 0 }

// TestPipelineIntegration_FilterTrackerOverlay 模拟完整的 Pipeline 执行流程：
//
//	FilterStage → TrackerStage → OverlayStage
//
// 验证：
//   - FilterStage 过滤掉低置信度检测
//   - TrackerStage 为剩余检测分配 TrackID
//   - OverlayStage 将最终结果写入 OverlayCache
//   - 每个 stage 的 ShouldProcess/Process 按序正确执行
func TestPipelineIntegration_FilterTrackerOverlay(t *testing.T) {
	// ── 准备 Stage ──────────────────────────────────────────────────────

	filterStage := stages.NewFilterStageV2(
		0,   // MinBoxSize: no minimum
		0.5, // MinConf: 只有 >= 0.5 的保留
		100, // MaxObjects: high limit
		nil, // FilterClasses: no class filter
		0,   // MinFrames: 无时序过滤
		0,   // CooldownMs: 无冷却
	)

	mockTrk := &inlineMockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			// Tracker 为每个检测分配 TrackID (按顺序 1,2,3...)
			for i, det := range dets {
				det.TrackID = i + 1
			}
			return dets
		},
	}
	trackerStage := stages.NewTrackerStageV3(mockTrk, "test_channel")

	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	// ── 准备 PipelineContext ────────────────────────────────────────────

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "test_channel"
	ctx.FrameID = 1
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.FPS = 30
	ctx.Timestamp = time.Now()
	ctx.StreamPTS = 33 * time.Millisecond
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  types.NewOverlayCache(),
		MaxAge: 500 * time.Millisecond,
	}
	ctx.Detections = []*types.Detection{
		{ClassID: 0, ClassName: "person", Score: 0.92, Box: image.Rect(100, 100, 200, 300)},
		{ClassID: 0, ClassName: "person", Score: 0.35, Box: image.Rect(300, 200, 400, 450)}, // 低置信度 → 被过滤
		{ClassID: 1, ClassName: "car", Score: 0.88, Box: image.Rect(500, 400, 800, 600)},
		{ClassID: 1, ClassName: "car", Score: 0.12, Box: image.Rect(900, 500, 1100, 700)}, // 低置信度 → 被过滤
		{ClassID: 2, ClassName: "bicycle", Score: 0.76, Box: image.Rect(200, 500, 350, 650)},
	}
	inputCount := len(ctx.Detections)

	// ── 按序执行 Stage（模拟 HandleInferenceResult 循环）───────────────

	stages := []core.PipelineStage{filterStage, trackerStage, overlayStage}

	for _, stage := range stages {
		if !stage.ShouldProcess(ctx) {
			t.Fatalf("stage %s: ShouldProcess returned false", stage.Name())
		}
		if err := stage.Process(ctx); err != nil {
			t.Fatalf("stage %s: Process failed: %v", stage.Name(), err)
		}
	}

	// ── 验证结果 ────────────────────────────────────────────────────────

	// 1. FilterStage: 应过滤掉 Score < 0.5 的检测
	if len(ctx.Detections) != 3 {
		t.Fatalf("FilterStage: expected 3 detections (filtered from %d), got %d",
			inputCount, len(ctx.Detections))
	}
	for _, det := range ctx.Detections {
		if det.Score < 0.5 {
			t.Errorf("FilterStage: detection with Score=%f should have been filtered", det.Score)
		}
	}

	// 2. TrackerStage: 应分配 TrackID
	trackIDs := make(map[int]bool)
	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			t.Errorf("TrackerStage: detection (Class=%s) has no TrackID", det.ClassName)
		}
		trackIDs[det.TrackID] = true
	}
	if len(trackIDs) != 3 {
		t.Errorf("TrackerStage: expected 3 unique TrackIDs, got %d", len(trackIDs))
	}

	// 3. OverlayStage: 应将数据写入 OverlayCache
	overlayData := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if overlayData == nil {
		t.Fatal("OverlayStage: overlay cache should contain data for channel 'test_channel'")
	}
	if overlayData.FrameID != 1 {
		t.Errorf("OverlayStage: cache FrameID = %d, want 1", overlayData.FrameID)
	}
	if len(overlayData.Detections) != 3 {
		t.Errorf("OverlayStage: cache has %d detections, want 3", len(overlayData.Detections))
	}

	// 4. 验证 PipelineContext 无错误
	if ctx.HasErrors() {
		t.Error("Pipeline should have no errors")
	}
}

// TestPipelineIntegration_Trace 验证 Pipeline 执行跟踪记录
func TestPipelineIntegration_Trace(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)
	mockTrk := &inlineMockTracker{}
	trackerStage := stages.NewTrackerStageV3(mockTrk, "test")
	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	ctx := core.NewPipelineContext()
	ctx.FrameID = 1
	ctx.FrameWidth = 100
	ctx.FrameHeight = 100
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 100, 100))
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  types.NewOverlayCache(),
		MaxAge: 500 * time.Millisecond,
	}
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, TrackID: 1, Box: image.Rect(10, 10, 50, 50)},
	}

	pipeStages := []core.PipelineStage{filterStage, trackerStage, overlayStage}

	for _, stage := range pipeStages {
		start := time.Now()
		if !stage.ShouldProcess(ctx) {
			ctx.RecordTrace(stage.Name(), start, 0, nil, true)
			continue
		}
		err := stage.Process(ctx)
		ctx.RecordTrace(stage.Name(), start, time.Since(start), err, false)
	}

	// 验证 Trace 记录
	if len(ctx.Trace) != 3 {
		t.Fatalf("expected 3 trace entries, got %d", len(ctx.Trace))
	}
	if ctx.Trace[0].StageName != "filter" {
		t.Errorf("trace[0] stage = %s, want filter", ctx.Trace[0].StageName)
	}
	if ctx.Trace[1].StageName != "tracker" {
		t.Errorf("trace[1] stage = %s, want tracker", ctx.Trace[1].StageName)
	}
	if ctx.Trace[2].StageName != "overlay" {
		t.Errorf("trace[2] stage = %s, want overlay", ctx.Trace[2].StageName)
	}
	for i, tr := range ctx.Trace {
		if tr.Skipped {
			t.Errorf("trace[%d] (%s) should not be skipped", i, tr.StageName)
		}
		if tr.Error != nil {
			t.Errorf("trace[%d] (%s) has error: %v", i, tr.StageName, tr.Error)
		}
	}
}

// TestPipelineIntegration_ShouldProcess_Skip 验证 ShouldProcess=false 时 stage 被跳过
func TestPipelineIntegration_ShouldProcess_Skip(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)
	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	ctx := core.NewPipelineContext()
	ctx.FrameID = 1
	ctx.FrameWidth = 100
	ctx.FrameHeight = 100
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 100, 100))
	// 没有 OverlayCtx — OverlayStage.ShouldProcess 应返回 false
	// 没有 Detections — FilterStage.ShouldProcess 应返回 false

	pipeStages := []core.PipelineStage{filterStage, overlayStage}

	for _, stage := range pipeStages {
		start := time.Now()
		if !stage.ShouldProcess(ctx) {
			ctx.RecordTrace(stage.Name(), start, 0, nil, true)
			continue
		}
		if err := stage.Process(ctx); err != nil {
			ctx.RecordTrace(stage.Name(), start, time.Since(start), err, false)
			continue
		}
		ctx.RecordTrace(stage.Name(), start, time.Since(start), nil, false)
	}

	// 验证两个 stage 都被跳过
	if ctx.Trace[0].Skipped != true {
		t.Error("filter stage should be skipped (no detections)")
	}
	if ctx.Trace[1].Skipped != true {
		t.Error("overlay stage should be skipped (no OverlayCtx)")
	}
}

// TestROIIntegration_CropROIBounds 验证 CropROI 在 Pipeline 上下文中的边界行为。
// 不包含完整的 ROIFetchStage（需要 inference.Manager），而是直接测试
// CropROI 与 DetectionsToRegions 的配合使用。
func TestROIIntegration_CropROIBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))

	// 正常的 ROI 裁剪
	cropped := CropROI(img, image.Rect(10, 10, 100, 100))
	if cropped == nil || cropped.Bounds().Dx() != 90 {
		t.Fatalf("CropROI(10,10,100,100) returned %v, want 90x90", cropped.Bounds())
	}

	// 完全在边界外的裁剪 → nil
	outside := CropROI(img, image.Rect(300, 300, 400, 400))
	if outside != nil {
		t.Error("CropROI outside bounds should return nil")
	}

	// 部分重叠的裁剪
	partial := CropROI(img, image.Rect(150, 150, 250, 250))
	if partial == nil || partial.Bounds().Dx() != 50 {
		t.Fatalf("CropROI partial overlap returned %v, want 50x50", partial.Bounds())
	}

	// DetectionsToRegions 过滤 TrackID=0
	dets := []*types.Detection{
		{ClassID: 0, ClassName: "person", Score: 0.9, TrackID: 1, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, ClassName: "car", Score: 0.8, TrackID: 0, Box: image.Rect(60, 60, 100, 100)}, // 无 TrackID → 被过滤
	}

	regions := DetectionsToRegions(dets, "detect")
	if len(regions) != 1 {
		t.Fatalf("DetectionsToRegions: got %d, want 1 (TrackID=0 filtered)", len(regions))
	}
	if regions[0].Label != "person" || regions[0].SourceTask != "detect" {
		t.Errorf("region mismatch: label=%s source=%s", regions[0].Label, regions[0].SourceTask)
	}
}

// ─── RuleEngine 流程集成测试 ─────────────────────────────────────────────

// TestRuleEngineIntegration_FullPipeline 测试完整的 Pipeline 流程（含规则引擎）：
//
//	FilterStage → TrackerStage → RuleEngineStageV2 → OverlayStage
//
// 验证：
//   - FilterStage 过滤低置信度检测
//   - TrackerStage 分配 TrackID（RuleEngine 需要 TrackID>0）
//   - RuleEngineStageV2 根据规则生成事件并设置 ScenarioID
//   - OverlayStage 写入 Cache 时包含最终检测结果
func TestRuleEngineIntegration_FullPipeline(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)

	mockTrk := &inlineMockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			for i, det := range dets {
				det.TrackID = i + 10
			}
			return dets
		},
	}
	trackerStage := stages.NewTrackerStageV3(mockTrk, "ch1")

	ruleEng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			// 为第一个检测生成 intrusion 事件
			return dets, []*core.RuleEvent{
				{EventType: "intrusion", TrackID: 10, ScenarioID: "scenario_enter", Detection: dets[0]},
			}
		},
		hasROIRules: true,
	}
	ruleTypes := map[string]config.RuleTypeConfig{
		"intrusion": {Event: "alarm", Priority: "high"},
	}
	ruleStage := NewRuleEngineStageV2(ruleEng, ruleTypes)

	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 1
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.FPS = 30
	ctx.Timestamp = time.Now()
	ctx.StreamPTS = 33 * time.Millisecond
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  types.NewOverlayCache(),
		MaxAge: 500 * time.Millisecond,
	}
	ctx.Detections = []*types.Detection{
		{ClassID: 0, ClassName: "person", Score: 0.92, Box: image.Rect(100, 100, 200, 300)},
		{ClassID: 1, ClassName: "car", Score: 0.35, Box: image.Rect(500, 400, 800, 600)}, // 低置信度 → 过滤
		{ClassID: 2, ClassName: "bicycle", Score: 0.88, Box: image.Rect(200, 500, 350, 650)},
	}

	pipeStages := []core.PipelineStage{filterStage, trackerStage, ruleStage, overlayStage}

	for _, stage := range pipeStages {
		if !stage.ShouldProcess(ctx) {
			t.Fatalf("stage %s: ShouldProcess returned false", stage.Name())
		}
		if err := stage.Process(ctx); err != nil {
			t.Fatalf("stage %s: Process failed: %v", stage.Name(), err)
		}
	}

	// 1. FilterStage: 过滤掉 Score < 0.5 → 剩 2 个
	if len(ctx.Detections) != 2 {
		t.Fatalf("expected 2 detections (filtered from 3), got %d", len(ctx.Detections))
	}

	// 2. TrackerStage: 分配了 TrackID
	if ctx.Detections[0].TrackID != 10 || ctx.Detections[1].TrackID != 11 {
		t.Errorf("TrackIDs = %d, %d, want 10, 11", ctx.Detections[0].TrackID, ctx.Detections[1].TrackID)
	}

	// 3. RuleEngine: 生成了事件
	if len(ctx.Events) != 1 {
		t.Fatalf("expected 1 event from rule engine, got %d", len(ctx.Events))
	}
	evt := ctx.Events[0]
	if evt.Type != "alarm" {
		t.Errorf("event type = %s, want alarm", evt.Type)
	}
	if evt.TrackID != 10 {
		t.Errorf("event TrackID = %d, want 10", evt.TrackID)
	}
	if evt.ScenarioID != "scenario_enter" {
		t.Errorf("event ScenarioID = %s, want scenario_enter", evt.ScenarioID)
	}
	if evt.ChannelID != "ch1" {
		t.Errorf("event ChannelID = %s, want ch1", evt.ChannelID)
	}

	// 4. RuleEngine: ScenarioID 被设置到对应检测
	if len(ctx.Detections[0].ScenarioIDs) != 1 || ctx.Detections[0].ScenarioIDs[0] != "scenario_enter" {
		t.Errorf("detection[0] ScenarioIDs = %v, want [scenario_enter]", ctx.Detections[0].ScenarioIDs)
	}

	// 5. OverlayStage: Cache 中有 2 个检测
	overlayData := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if overlayData == nil {
		t.Fatal("overlay cache should have data")
	}
	if len(overlayData.Detections) != 2 {
		t.Errorf("overlay cache has %d detections, want 2", len(overlayData.Detections))
	}
}

// TestRuleEngineIntegration_FilterPropagation 验证 RuleEngine 过滤的检测能正确传递到下游：
//
//	FilterStage → TrackerStage → RuleEngineStageV2 (filters out 1 detection) → OverlayStage
func TestRuleEngineIntegration_FilterPropagation(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)

	mockTrk := &inlineMockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			for i, det := range dets {
				det.TrackID = i + 1
			}
			return dets
		},
	}
	trackerStage := stages.NewTrackerStageV3(mockTrk, "ch1")

	// RuleEngine 过滤掉 TrackID=2 的检测
	ruleEng := &mockRuleEvaluator{
		processFn: func(dets []*types.Detection, _, _ int, _ *core.RuleContext) ([]*types.Detection, []*core.RuleEvent) {
			filtered := make([]*types.Detection, 0, len(dets))
			for _, d := range dets {
				if d.TrackID != 2 {
					filtered = append(filtered, d)
				}
			}
			return filtered, nil
		},
		hasROIRules: true,
	}
	ruleStage := NewRuleEngineStageV2(ruleEng, nil)

	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 1
	ctx.FrameWidth = 100
	ctx.FrameHeight = 100
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 100, 100))
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  types.NewOverlayCache(),
		MaxAge: 500 * time.Millisecond,
	}
	// 3 个检测，全部通过 FilterStage
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, Box: image.Rect(60, 60, 100, 100)},
		{ClassID: 2, Score: 0.7, Box: image.Rect(200, 200, 300, 300)},
	}

	pipeStages := []core.PipelineStage{filterStage, trackerStage, ruleStage, overlayStage}

	for _, stage := range pipeStages {
		if !stage.ShouldProcess(ctx) {
			t.Fatalf("stage %s: ShouldProcess returned false", stage.Name())
		}
		if err := stage.Process(ctx); err != nil {
			t.Fatalf("stage %s: Process failed: %v", stage.Name(), err)
		}
	}

	// RuleEngine 过滤后剩 2 个
	if len(ctx.Detections) != 2 {
		t.Fatalf("RuleEngine: expected 2 detections after filter, got %d", len(ctx.Detections))
	}
	// 被过滤的是 TrackID=2 的
	for _, det := range ctx.Detections {
		if det.TrackID == 2 {
			t.Error("detection with TrackID=2 should have been filtered by rule engine")
		}
	}

	// Overlay 只包含过滤后的 2 个
	overlayData := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if overlayData == nil {
		t.Fatal("overlay cache should have data")
	}
	if len(overlayData.Detections) != 2 {
		t.Errorf("overlay cache has %d detections, want 2", len(overlayData.Detections))
	}
}

// TestRuleEngineIntegration_SkippedNoRules 验证 RuleEngine 在没有配置规则时被正确跳过：
//
//	FilterStage → TrackerStage → RuleEngineStageV2 (no rules → skip) → OverlayStage
func TestRuleEngineIntegration_SkippedNoRules(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)

	mockTrk := &inlineMockTracker{
		updateFn: func(ctx *tracker.FrameContext, dets []*types.Detection) []*types.Detection {
			for i, det := range dets {
				det.TrackID = i + 1
			}
			return dets
		},
	}
	trackerStage := stages.NewTrackerStageV3(mockTrk, "ch1")

	// 没有规则 → ShouldProcess 返回 false
	ruleEng := &mockRuleEvaluator{
		hasROIRules:    false,
		hasGlobalRules: false,
	}
	ruleStage := NewRuleEngineStageV2(ruleEng, nil)

	overlayStage := stages.NewOverlayStageV2(500 * time.Millisecond)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 1
	ctx.FrameWidth = 100
	ctx.FrameHeight = 100
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 100, 100))
	ctx.OverlayCtx = &core.OverlayContext{
		Cache:  types.NewOverlayCache(),
		MaxAge: 500 * time.Millisecond,
	}
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.8, Box: image.Rect(60, 60, 100, 100)},
	}

	pipeStages := []core.PipelineStage{filterStage, trackerStage, ruleStage, overlayStage}
	traceLog := make([]string, 0)

	for _, stage := range pipeStages {
		if !stage.ShouldProcess(ctx) {
			traceLog = append(traceLog, stage.Name()+":skip")
			continue
		}
		if err := stage.Process(ctx); err != nil {
			t.Fatalf("stage %s: Process failed: %v", stage.Name(), err)
		}
		traceLog = append(traceLog, stage.Name()+":exec")
	}

	// RuleEngine 应被跳过
	expected := []string{"filter:exec", "tracker:exec", "rule_engine:skip", "overlay:exec"}
	if len(traceLog) != len(expected) {
		t.Fatalf("expected %d trace entries, got %d: %v",
			len(expected), len(traceLog), traceLog)
	}
	for i, exp := range expected {
		if traceLog[i] != exp {
			t.Errorf("trace[%d] = %s, want %s", i, traceLog[i], exp)
		}
	}

	// 没有事件产生
	if len(ctx.Events) != 0 {
		t.Errorf("expected 0 events, got %d", len(ctx.Events))
	}

	// 检测数保持不变（RuleEngine 被跳过）
	if len(ctx.Detections) != 2 {
		t.Errorf("expected 2 detections, got %d", len(ctx.Detections))
	}

	// Overlay 正常写入
	overlayData := ctx.OverlayCtx.Cache.Get(ctx.ChannelID)
	if overlayData == nil || len(overlayData.Detections) != 2 {
		t.Errorf("overlay cache should have 2 detections")
	}
}

// TestPipelineIntegration_PipelineResult 验证 PipelineResult 包装器
func TestPipelineIntegration_PipelineResult(t *testing.T) {
	filterStage := stages.NewFilterStageV2(0, 0.5, 100, nil, 0, 0)

	ctx := core.NewPipelineContext()
	ctx.ChannelID = "ch1"
	ctx.FrameID = 42
	ctx.FrameWidth = 1920
	ctx.FrameHeight = 1080
	ctx.FPS = 30.0
	ctx.InferenceLagMs = 50.0
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	ctx.Timestamp = time.Now()
	ctx.Detections = []*types.Detection{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50)},
		{ClassID: 1, Score: 0.3, Box: image.Rect(60, 60, 100, 100)}, // 将被过滤
	}

	// 执行 FilterStage
	if !filterStage.ShouldProcess(ctx) {
		t.Fatal("FilterStage.ShouldProcess returned false")
	}
	if err := filterStage.Process(ctx); err != nil {
		t.Fatalf("FilterStage.Process failed: %v", err)
	}

	// 创建 PipelineResult
	result := core.NewPipelineResult(ctx)
	if result.ChannelID() != "ch1" {
		t.Errorf("ChannelID = %s, want ch1", result.ChannelID())
	}
	if result.FrameID() != 42 {
		t.Errorf("FrameID = %d, want 42", result.FrameID())
	}
	if result.FPS() != 30.0 {
		t.Errorf("FPS = %f, want 30", result.FPS())
	}
	if result.LagMs() != 50.0 {
		t.Errorf("LagMs = %f, want 50", result.LagMs())
	}
	if result.HasErrors() {
		t.Error("HasErrors should be false")
	}

	dets := result.Detections()
	if len(dets) != 1 {
		t.Fatalf("Detections() returned %d, want 1 (filtered)", len(dets))
	}
	if dets[0].Score != 0.9 {
		t.Errorf("detection Score = %f, want 0.9", dets[0].Score)
	}
}
