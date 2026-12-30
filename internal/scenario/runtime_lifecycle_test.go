package scenario

// ============================================================================
// Q6-T01 场景运行时生命周期契约测试（§5.6：runtime_health.go / runtime_stop.go /
// manager_query.go 部分入口 / channel_runtime.go 构造与暂停恢复）
//
// Oracle（用户可见/下游可见行为，非实现细节）：
//   - 状态查询只读：GetPipelineRuntimeStatus 结构（task_pipelines 字段、
//     RFC3339 last_used、mode 字符串化）、GetDisplayMode 缺省 always
//   - UpdatePipelineFromReload 仅在 running 态重指向共享 pipeline；
//     非 running 态 no-op（防止停止后残留新引用）
//   - Stop：幂等（stopped/init 直返）；Active → 清 TaskPipelines/退订帧/
//     注销推理回调（含 ROI 逐 modelKey）/停 dataBus/清 webrtc 缓冲与 bridge
//     计数/清 stateStore 条目，终态 stopped+idle+healthy
//   - Pause/Resume 状态机：非 running 拒绝；pause → maintenance（幂等成功）；
//     resume → prevMode（未知回退 preview）；非 maintenance resume 报错
//   - CleanupIdleTaskPipelines：detect 永不清理；超时 idle 释放并退订；
//     active 或新近 idle 保留；ROI 模式逐 modelKey 注销回调
//   - checkChannelFailed：channel failed 传播 running→failed；非 failed 不动
//   - checkPipelineCircuitBreaker：无熔断 pipeline 时零副作用（guard 路径；
//     disabled 字段无公开 setter，熔断主路径属 pipeline 包内部行为）
//   - attachedScenarioIDs / SetNotifier 同步到既有 TaskPipeline
// ============================================================================

import (
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// fakeInferenceService 记录注销调用，验证 Stop/Cleanup 的回调释放契约。
type fakeInferenceService struct {
	mu              sync.Mutex
	registrations   []string // "channelID|callbackID|modelKey"
	unregistered    []string // "channelID|callbackID|modelKey"
	schedulerUnreg  []string
	models          map[string]*config.ModelConfig
	anomalyRequests []*types.AnomalyTaskRequest
}

func (f *fakeInferenceService) SubmitTaskWithModel(string, int64, image.Image, string, string, time.Time, time.Duration) error {
	return nil
}
func (f *fakeInferenceService) SubmitROITask(string, int64, image.Image, string, string, time.Time, time.Duration, image.Point, int) error {
	return nil
}
func (f *fakeInferenceService) RegisterChannelCallbackWithID(channelID, callbackID string, _ func(*types.InferenceResult), modelKey string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registrations = append(f.registrations, modelKey)
}
func (f *fakeInferenceService) UnregisterChannelCallbackByID(channelID, callbackID, modelKey string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unregistered = append(f.unregistered, channelID+"|"+callbackID+"|"+modelKey)
}
func (f *fakeInferenceService) RegisterSchedulerChannel(string) {}
func (f *fakeInferenceService) UnregisterSchedulerChannel(channelID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.schedulerUnreg = append(f.schedulerUnreg, channelID)
}
func (f *fakeInferenceService) GetLoadController() *scheduler.LoadController { return nil }
func (f *fakeInferenceService) GetModelConfig(modelKey string) (*config.ModelConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if model, exists := f.models[modelKey]; exists {
		return model, nil
	}
	return nil, errors.New("not found")
}
func (f *fakeInferenceService) registeredModelKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.registrations))
	keys = append(keys, f.registrations...)
	return keys
}
func (f *fakeInferenceService) ListModels() []string { return nil }

func (f *fakeInferenceService) SubmitAnomalyTask(req *types.AnomalyTaskRequest) error {
	if req == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.anomalyRequests = append(f.anomalyRequests, req)
	return nil
}

func newLifecycleRuntime(t *testing.T, cfg *config.Config) (*ChannelRuntime, *fakeInferenceService) {
	t.Helper()
	if cfg == nil {
		cfg = &config.Config{}
	}
	svc := &fakeInferenceService{}
	rt := NewChannelRuntime(
		"ch-lc", nil, svc, nil, nil, nil, nil,
		NewChannelStateStore(),
		engine.NewFrameTimelineStore(300, 5*time.Second),
		cfg, config.ResolvedChannelConfig{ModelKey: "m1"},
	)
	rt.log = logger.With() // 静音测试输出
	return rt, svc
}

// seedRunningRuntime 将 runtime 置于 running 态并挂一个 detect 任务管线。
// minimalPipelineCfg 返回 pipeline.NewChannelPipeline 可接受的最小配置：
// cfg.Rules / cfg.AI.Tracker / resolved.Pipeline 均被直接解引用，nil 会 panic
// （生产装配恒传完整配置；空 stages 即空管线，足够状态机测试）。
func minimalPipelineCfg() *config.Config {
	return &config.Config{Pipeline: &config.PipelineConfig{}}
}

func seedRunningRuntime(t *testing.T, cfg *config.Config) (*ChannelRuntime, *fakeInferenceService, *TaskPipeline) {
	t.Helper()
	if cfg == nil {
		cfg = minimalPipelineCfg()
	}
	rt, svc := newLifecycleRuntime(t, cfg)
	tp := NewTaskPipeline("detect", rt.ChannelID, "m1", cfg)
	rt.TaskPipelines["detect"] = tp
	rt.State = RuntimeStateRunning
	rt.Mode = RuntimeModePreview
	return rt, svc, tp
}

func setRuntimeStopped(rt *ChannelRuntime) {
	rt.mu.Lock()
	rt.State = RuntimeStateStopped
	rt.mu.Unlock()
}

// ─── runtime_health.go：状态查询与 reload 重指向 ─────────────────────────────

func TestGetPipelineRuntimeStatusShape(t *testing.T) {
	rt, _, _ := seedRunningRuntime(t, nil)

	status := rt.GetPipelineRuntimeStatus()

	if got := status["channel_id"]; got != "ch-lc" {
		t.Errorf("channel_id = %v, want ch-lc", got)
	}
	if got := status["state"]; got != RuntimeStateRunning {
		t.Errorf("state = %v, want running", got)
	}
	if got := status["mode"]; got != RuntimeModePreview {
		t.Errorf("mode = %v, want preview", got)
	}
	if got := status["health"]; got != RuntimeHealthHealthy {
		t.Errorf("health = %v, want healthy", got)
	}
	tps, ok := status["task_pipelines"].([]map[string]any)
	if !ok || len(tps) != 1 {
		t.Fatalf("task_pipelines = %#v, want 1 entry", status["task_pipelines"])
	}
	tp := tps[0]
	if tp["task_type"] != "detect" {
		t.Errorf("task_type = %v, want detect", tp["task_type"])
	}
	if tp["state"] != TaskPipelineStatusActive {
		t.Errorf("state = %v, want active", tp["state"])
	}
	if tp["model_key"] != "m1" {
		t.Errorf("model_key = %v, want m1", tp["model_key"])
	}
	if tp["mode"] != string(PipelineModeFrame) {
		t.Errorf("mode = %v, want %q (stringified)", tp["mode"], PipelineModeFrame)
	}
	ts, ok := tp["last_used"].(string)
	if !ok {
		t.Fatalf("last_used not RFC3339 string: %#v", tp["last_used"])
	}
	if _, err := time.Parse(time.RFC3339, ts); err != nil {
		t.Errorf("last_used not RFC3339: %v", err)
	}
}

func TestUpdatePipelineFromReloadOnlyWhenRunning(t *testing.T) {
	cfg := minimalPipelineCfg()
	rt, _ := newLifecycleRuntime(t, cfg)
	shared := NewTaskPipeline("detect", rt.ChannelID, "m1", cfg)
	rt.TaskPipelines["detect"] = shared

	replacement := pipeline.NewChannelPipeline(rt.ChannelID, cfg, config.ResolvedChannelConfig{ModelKey: "m1", Pipeline: cfg.Pipeline})

	// 非 running：no-op，防停止后残留新引用
	rt.State = RuntimeStateStopped
	rt.UpdatePipelineFromReload(replacement)
	if rt.TaskPipelines["detect"].Pipeline == replacement {
		t.Errorf("stopped runtime must not re-point pipeline")
	}

	// running：重指向共享 pipeline 并记录日志
	rt.State = RuntimeStateRunning
	rt.UpdatePipelineFromReload(replacement)
	if rt.TaskPipelines["detect"].Pipeline != replacement {
		t.Errorf("running runtime must re-point pipeline to replacement")
	}
}

func TestGetDisplayModeDefaultsAlways(t *testing.T) {
	rt, _ := newLifecycleRuntime(t, nil)
	if got := rt.GetDisplayMode(); got != "always" {
		t.Errorf("GetDisplayMode() = %q, want always", got)
	}
	rt.SetDisplayMode("on_demand")
	if got := rt.GetDisplayMode(); got != "on_demand" {
		t.Errorf("after SetDisplayMode, got %q", got)
	}
}

// ─── runtime_stop.go：Stop 幂等 + 释放 + Pause/Resume 状态机 ────────────────

func TestStopIdempotent(t *testing.T) {
	rt, _ := newLifecycleRuntime(t, nil)

	rt.Stop() // init 态：直返
	if rt.GetState() != RuntimeStateInit {
		t.Fatalf("Stop on init changed state to %q", rt.GetState())
	}

	setRuntimeStopped(rt)
	rt.Stop() // stopped 态：直返
	if rt.GetState() != RuntimeStateStopped {
		t.Errorf("Stop on stopped changed state to %q", rt.GetState())
	}
}

func TestStopReleasesPipelinesCallbacksAndBuffers(t *testing.T) {
	cfg := minimalPipelineCfg()
	cfg.Scenario.ReleaseTimeoutMs = 50
	rt, svc, tp := seedRunningRuntime(t, cfg)

	// ROI 回调：逐 modelKey 注销的输入
	roi := NewTaskPipeline("seg", rt.ChannelID, "seg-model", cfg)
	roi.Mode = PipelineModeROI
	rt.TaskPipelines["seg"] = roi

	// 挂第二个 runtime 共享 stateStore，验证 Stop 只清本通道条目
	rt.stateStore.UpdateFromInferenceResult(rt.ChannelID, &types.InferenceResult{FrameID: 1})
	rt.stateStore.UpdateFromInferenceResult("ch-other", &types.InferenceResult{FrameID: 2})

	rt.Stop()

	if got := rt.GetState(); got != RuntimeStateStopped {
		t.Errorf("state = %q, want stopped", got)
	}
	if rt.GetMode() != RuntimeModeIdle || rt.GetHealth() != RuntimeHealthHealthy {
		t.Errorf("mode/health = %q/%q, want idle/healthy", rt.GetMode(), rt.GetHealth())
	}
	if len(rt.TaskPipelines) != 0 {
		t.Errorf("TaskPipelines not cleared: %d entries", len(rt.TaskPipelines))
	}
	if tp.Status != TaskPipelineStatusReleased {
		t.Errorf("detect tp.Status = %q, want released", tp.Status)
	}
	if roi.Status != TaskPipelineStatusReleased {
		t.Errorf("roi tp.Status = %q, want released", roi.Status)
	}

	want := map[string]bool{
		"ch-lc|channel_runtime_ch-lc|m1":            true,
		"ch-lc|channel_runtime_ch-lc_seg|seg-model": true,
		"ch-lc|": true, // scheduler 注销
	}
	if len(svc.unregistered) != 2 {
		t.Errorf("unregistered callbacks = %v, want 2 (detect + roi)", svc.unregistered)
	}
	for _, u := range svc.unregistered {
		if !want[u] {
			t.Errorf("unexpected unregistration %q", u)
		}
	}
	if len(svc.schedulerUnreg) != 1 || svc.schedulerUnreg[0] != "ch-lc" {
		t.Errorf("schedulerUnreg = %v, want [ch-lc]", svc.schedulerUnreg)
	}
	// 即时清除契约：跨通道规则条件经 rule_engine 读取 GetChannelState，
	// 停止后不得残留旧检测值（Q6-T01 治理收口，替代原 30s TTL 自愈行为）
	if rt.stateStore.GetChannelState("ch-lc") != nil {
		t.Errorf("stateStore entry for stopped channel must be removed immediately")
	}
	if rt.stateStore.GetChannelState("ch-other") == nil {
		t.Errorf("stateStore entry for other channel must be kept")
	}

	// dataBus 已 Stop：后续 Publish 不得 panic、不产生可读数据（停止后无新数据契约）
	rt.dataBus.Publish(&stages.StageData{ChannelID: "ch-lc", TaskType: "detect"})
	if got := rt.dataBus.Latest("ch-lc", "detect"); got != nil {
		t.Errorf("stopped dataBus must not retain new data, got %#v", got)
	}
}

func TestPauseResumeStateMachine(t *testing.T) {
	rt, _, _ := seedRunningRuntime(t, minimalPipelineCfg())

	// 非 running 拒绝
	rt.State = RuntimeStateStopped
	if err := rt.PauseInference(); err == nil {
		t.Error("PauseInference on stopped must fail")
	}
	if err := rt.ResumeInference(); err == nil {
		t.Error("ResumeInference on stopped must fail")
	}

	rt.State = RuntimeStateRunning
	rt.Mode = RuntimeModeScenarioActive

	if err := rt.PauseInference(); err != nil {
		t.Fatalf("PauseInference: %v", err)
	}
	if rt.GetMode() != RuntimeModeMaintenance {
		t.Errorf("mode = %q, want maintenance", rt.GetMode())
	}
	if err := rt.PauseInference(); err != nil {
		t.Errorf("second PauseInference must be idempotent success, got %v", err)
	}

	if err := rt.ResumeInference(); err != nil {
		t.Fatalf("ResumeInference: %v", err)
	}
	if rt.GetMode() != RuntimeModeScenarioActive {
		t.Errorf("mode after resume = %q, want prevMode scenario_active", rt.GetMode())
	}
	// 非 maintenance resume：幂等成功（与 Pause 对称），不报错不改模式
	if err := rt.ResumeInference(); err != nil {
		t.Errorf("ResumeInference when not maintenance is idempotent success, got %v", err)
	}
	if rt.GetMode() != RuntimeModeScenarioActive {
		t.Errorf("idempotent resume must not change mode, got %q", rt.GetMode())
	}
}

func TestResumeEmptyPrevModeFallsBackPreview(t *testing.T) {
	rt, _, _ := seedRunningRuntime(t, minimalPipelineCfg())
	rt.Mode = RuntimeModeMaintenance
	rt.prevMode = "" // prevMode 仅在 Pause 时赋值；直接 resume 的异常路径为空

	if err := rt.ResumeInference(); err != nil {
		t.Fatalf("ResumeInference: %v", err)
	}
	if rt.GetMode() != RuntimeModePreview {
		t.Errorf("mode = %q, want preview fallback for empty prevMode", rt.GetMode())
	}
}

func TestCleanupIdleTaskPipelines(t *testing.T) {
	cfg := minimalPipelineCfg()
	cfg.Scenario.ReleaseTimeoutMs = 50
	cfg.Scenario.IdleTimeoutMs = 30
	rt, svc, _ := seedRunningRuntime(t, cfg)

	detect := rt.TaskPipelines["detect"]
	detect.Status = TaskPipelineStatusIdle
	detect.LastUsedAt = time.Now().Add(-time.Hour) // 超时 idle：detect 也永不清理

	stale := NewTaskPipeline("seg", rt.ChannelID, "seg-model", cfg)
	stale.Status = TaskPipelineStatusIdle
	stale.LastUsedAt = time.Now().Add(-time.Hour)
	rt.TaskPipelines["seg"] = stale

	fresh := NewTaskPipeline("depth", rt.ChannelID, "depth-model", cfg)
	fresh.Status = TaskPipelineStatusIdle
	fresh.LastUsedAt = time.Now() // 新近 idle：保留
	rt.TaskPipelines["depth"] = fresh

	busy := NewTaskPipeline("attr", rt.ChannelID, "attr-model", cfg)
	busy.Status = TaskPipelineStatusActive
	busy.LastUsedAt = time.Now().Add(-time.Hour)
	rt.TaskPipelines["attr"] = busy

	rt.FrameDistributor.Subscribe("seg", channel.NewLatestFrameChannel())
	if rt.FrameDistributor.SubscriberCount() == 0 {
		t.Fatal("precondition: seg subscriber registered")
	}

	rt.CleanupIdleTaskPipelines()

	if _, ok := rt.TaskPipelines["detect"]; !ok {
		t.Error("detect task pipeline must never be cleaned up")
	}
	if _, ok := rt.TaskPipelines["seg"]; ok {
		t.Error("stale idle task pipeline must be released and removed")
	}
	if stale.Status != TaskPipelineStatusReleased {
		t.Errorf("stale.Status = %q, want released", stale.Status)
	}
	if _, ok := rt.TaskPipelines["depth"]; !ok {
		t.Error("fresh idle task pipeline must be kept")
	}
	if _, ok := rt.TaskPipelines["attr"]; !ok {
		t.Error("active task pipeline must be kept regardless of LastUsedAt")
	}
	if rt.FrameDistributor.SubscriberCount() != 0 {
		t.Errorf("subscriber count = %d, want 0 after cleanup", rt.FrameDistributor.SubscriberCount())
	}
	// 非 ROI：无 ROI 回调注销
	for _, u := range svc.unregistered {
		if u == "ch-lc|channel_runtime_ch-lc_seg|seg-model" {
			t.Errorf("frame-mode cleanup must not unregister ROI callback: %q", u)
		}
	}
}

func TestCleanupIdleUnregistersROICallback(t *testing.T) {
	cfg := minimalPipelineCfg()
	cfg.Scenario.ReleaseTimeoutMs = 50
	cfg.Scenario.IdleTimeoutMs = 30
	rt, svc, _ := seedRunningRuntime(t, cfg)

	roi := NewTaskPipeline("seg", rt.ChannelID, "seg-model", cfg)
	roi.Mode = PipelineModeROI
	roi.Status = TaskPipelineStatusIdle
	roi.LastUsedAt = time.Now().Add(-time.Hour)
	rt.TaskPipelines["seg"] = roi

	rt.CleanupIdleTaskPipelines()

	if _, ok := rt.TaskPipelines["seg"]; ok {
		t.Fatal("stale ROI pipeline must be removed")
	}
	found := false
	for _, u := range svc.unregistered {
		if u == "ch-lc|channel_runtime_ch-lc_seg|seg-model" {
			found = true
		}
	}
	if !found {
		t.Errorf("ROI cleanup must unregister per-modelKey callback, got %v", svc.unregistered)
	}
}

// ─── 健康探针（cleanupLoop 拆出的原子单元）────────────────────────────────────

func TestCheckChannelFailedPropagatesToRuntime(t *testing.T) {
	rt, _ := newLifecycleRuntime(t, nil)
	ch := channel.NewChannel(rt.ChannelID, "rtsp://fake", &channel.ChannelConfig{})
	rt.channel = ch

	// 非 failed：不动
	rt.State = RuntimeStateRunning
	rt.checkChannelFailed()
	if rt.GetState() != RuntimeStateRunning {
		t.Fatalf("healthy channel must not fail runtime, got %q", rt.GetState())
	}

	// failed：running→failed（Channel.State 为导出字段，单线程测试直接置位）
	ch.State = channel.ChannelStateFailed
	rt.checkChannelFailed()
	if rt.GetState() != RuntimeStateFailed {
		t.Errorf("channel failed must propagate, got %q", rt.GetState())
	}

	// 非 running：不重复传播
	setRuntimeStopped(rt)
	ch.State = channel.ChannelStateFailed
	rt.checkChannelFailed()
	if rt.GetState() != RuntimeStateStopped {
		t.Errorf("non-running runtime must stay stopped, got %q", rt.GetState())
	}
}

func TestCheckPipelineCircuitBreakerZeroSideEffectWhenHealthy(t *testing.T) {
	rt, _, tp := seedRunningRuntime(t, minimalPipelineCfg())

	rt.checkPipelineCircuitBreaker()

	if rt.GetState() != RuntimeStateRunning {
		t.Errorf("healthy pipeline must not change state, got %q", rt.GetState())
	}
	if tp.Status != TaskPipelineStatusActive {
		t.Errorf("healthy pipeline must not be paused, got %q", tp.Status)
	}
}

// ─── 附件与通知器 ────────────────────────────────────────────────────────────

func TestAttachedScenarioIDsAndNotifierSync(t *testing.T) {
	rt, _, _ := seedRunningRuntime(t, minimalPipelineCfg())
	rt.AttachedScenarios["sc-1"] = &ScenarioAttachment{ScenarioID: "sc-1"}
	rt.AttachedScenarios["sc-2"] = &ScenarioAttachment{ScenarioID: "sc-2"}

	ids := rt.attachedScenarioIDs()
	if len(ids) != 2 {
		t.Fatalf("attachedScenarioIDs = %v, want 2 entries", ids)
	}

	n := &recordingNotifier{}
	rt.SetNotifier(n)
	if rt.notifier != n {
		t.Fatal("SetNotifier must store notifier")
	}
	// 同步到既有 TaskPipeline：Stop 后 map 清空，这里直接断言 tp.notifier
	for _, tp := range rt.TaskPipelines {
		tp.mu.Lock()
		synced := tp.notifier == n
		tp.mu.Unlock()
		if !synced {
			t.Errorf("task pipeline %s must receive notifier", tp.TaskType)
		}
	}
}

type recordingNotifier struct {
	mu   sync.Mutex
	msgs []string
}

func (n *recordingNotifier) ScenarioStartFailed(scenarioID, message string, meta map[string]any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.msgs = append(n.msgs, "start_failed:"+scenarioID)
}
func (n *recordingNotifier) ScenarioPipelineError(scenarioID, message string, meta map[string]any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.msgs = append(n.msgs, "pipeline_error:"+scenarioID)
}
