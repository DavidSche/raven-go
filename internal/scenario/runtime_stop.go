package scenario

import (
	"context"
	"fmt"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
)

func (r *ChannelRuntime) Stop() {
	// Phase 1: 持有锁快速完成状态变更和引用收集，尽快释放锁
	r.mu.Lock()

	if r.State == RuntimeStateStopped || r.State == RuntimeStateInit {
		r.mu.Unlock()
		return
	}

	r.State = RuntimeStateStopping

	if r.cleanupCancel != nil {
		r.cleanupCancel()
		r.cleanupCancel = nil
	}

	type roiCallbackInfo struct {
		TaskType string
		ModelKey string
	}
	var roiCallbacks []roiCallbackInfo
	for taskType, tp := range r.TaskPipelines {
		if tp.Mode == PipelineModeROI && tp.ModelKey != "" {
			roiCallbacks = append(roiCallbacks, roiCallbackInfo{TaskType: taskType, ModelKey: tp.ModelKey})
		}
	}

	// 收集 pipeline 引用以便在锁外执行 Release（Release 可能阻塞 10s）
	pipelinesToRelease := make([]*TaskPipeline, 0, len(r.TaskPipelines))
	for _, tp := range r.TaskPipelines {
		pipelinesToRelease = append(pipelinesToRelease, tp)
	}
	// 立即清空 map 并取消订阅，防止其他代码路径在新 state 生效前访问到被释放的 pipeline
	for taskType := range r.TaskPipelines {
		r.FrameDistributor.Unsubscribe(taskType)
	}
	r.TaskPipelines = make(map[string]*TaskPipeline)

	var frameDone chan struct{}
	if r.channel != nil {
		r.channel.Unsubscribe(r.frameSub)
		frameDone = r.frameDone
		r.frameSub = nil
	}

	if r.inferenceSvc != nil {
		callbackID := "channel_runtime_" + r.ChannelID
		r.inferenceSvc.UnregisterChannelCallbackByID(r.ChannelID, callbackID, r.resolvedCfg.ModelKey)

		for _, rc := range roiCallbacks {
			roiCallbackID := "channel_runtime_" + r.ChannelID + "_" + rc.TaskType
			r.inferenceSvc.UnregisterChannelCallbackByID(r.ChannelID, roiCallbackID, rc.ModelKey)
		}

		r.inferenceSvc.UnregisterSchedulerChannel(r.ChannelID)
	}

	if r.dataBus != nil {
		r.dataBus.Stop()
	}

	if r.webrtcEp != nil {
		r.webrtcEp.RemoveDisplayBuffer(r.ChannelID)
		r.webrtcEp.RemoveChannelFrame(r.ChannelID)
	}
	// 清理 PipelineBridge 中该通道的帧计数，防止 frameCounts 无界增长
	if r.bridge != nil {
		r.bridge.RemoveChannel(r.ChannelID)
	}

	// 即时清除检测状态缓存：跨通道规则条件经 rule_engine 读取 GetChannelState，
	// 停止后残留旧值会让已停止通道在 TTL（30s）窗口内继续满足规则条件
	if r.stateStore != nil {
		r.stateStore.RemoveChannel(r.ChannelID)
	}

	r.State = RuntimeStateStopped
	r.Mode = RuntimeModeIdle
	r.Health = RuntimeHealthHealthy

	r.mu.Unlock()

	// Phase 2: 在锁外释放 pipeline（可能因等待 in-flight 任务而阻塞 releaseTimeout）
	//         此时 r.mu 已释放，其他读操作（如 GetMode/GetState/ListChannels）不再被阻塞
	for _, tp := range pipelinesToRelease {
		_ = tp.Release()
	}

	if frameDone != nil {
		<-frameDone
	}

	r.log.Infow("channel runtime stopped", "channelID", r.ChannelID)
}

func (r *ChannelRuntime) PauseInference() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.State != RuntimeStateRunning {
		return fmt.Errorf("cannot pause: runtime state is %s, expected %s", r.State, RuntimeStateRunning)
	}

	if r.Mode == RuntimeModeMaintenance {
		return nil
	}

	r.prevMode = r.Mode
	r.Mode = RuntimeModeMaintenance

	for taskType, tp := range r.TaskPipelines {
		tp.Pause()
		r.log.Infow("task pipeline paused", "channelID", r.ChannelID, "taskType", taskType)
	}

	r.log.Infow("inference paused", "channelID", r.ChannelID, "previousMode", r.prevMode)
	return nil
}

func (r *ChannelRuntime) ResumeInference() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.State != RuntimeStateRunning {
		return fmt.Errorf("cannot resume: runtime state is %s, expected %s", r.State, RuntimeStateRunning)
	}

	if r.Mode != RuntimeModeMaintenance {
		return nil
	}

	r.Mode = r.prevMode
	if r.Mode == "" || r.Mode == RuntimeModeMaintenance {
		r.Mode = RuntimeModePreview
	}

	for taskType, tp := range r.TaskPipelines {
		tp.Resume()
		r.log.Infow("task pipeline resumed", "channelID", r.ChannelID, "taskType", taskType)
	}

	r.log.Infow("inference resumed", "channelID", r.ChannelID, "mode", r.Mode)
	return nil
}

func (r *ChannelRuntime) CleanupIdleTaskPipelines() {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	for taskType, tp := range r.TaskPipelines {
		if taskType == "detect" {
			continue
		}
		if tp.Status == TaskPipelineStatusIdle && now.Sub(tp.LastUsedAt) > r.idleTimeout() {
			if tp.Mode == PipelineModeROI && r.inferenceSvc != nil && tp.ModelKey != "" {
				roiCallbackID := "channel_runtime_" + r.ChannelID + "_" + taskType
				r.inferenceSvc.UnregisterChannelCallbackByID(r.ChannelID, roiCallbackID, tp.ModelKey)
			}
			_ = tp.Release()
			delete(r.TaskPipelines, taskType)
			r.FrameDistributor.Unsubscribe(taskType)
			r.log.Infow("idle task pipeline released",
				"taskType", taskType, "idleDuration", now.Sub(tp.LastUsedAt).String())
		}
	}
}

func (r *ChannelRuntime) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(r.cleanupInterval())
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.CleanupIdleTaskPipelines()
			r.checkChannelFailed()
			r.checkPipelineCircuitBreaker()
		}
	}
}

// checkChannelFailed 检测底层通道是否进入 Failed 状态，传播到 Runtime。
// 通道的 healthCheckLoop 在持续断线后会置 State=Failed，此处定期轮询并同步。
func (r *ChannelRuntime) checkChannelFailed() {
	if r.channel == nil {
		return
	}
	if r.channel.GetState() != channel.ChannelStateFailed {
		return
	}
	r.mu.Lock()
	if r.State == RuntimeStateRunning {
		r.State = RuntimeStateFailed
		r.log.Warnw("runtime transitioned to Failed due to channel failure", "channelID", r.ChannelID)
	}
	r.mu.Unlock()
}

// checkPipelineCircuitBreaker 检测 TaskPipeline 是否因持续 panic 被熔断，
// 触发后通知所有 attached scenario，并将 Runtime State 置为 Failed。
func (r *ChannelRuntime) checkPipelineCircuitBreaker() {
	r.mu.RLock()
	pipelines := make([]*TaskPipeline, 0, len(r.TaskPipelines))
	for _, tp := range r.TaskPipelines {
		pipelines = append(pipelines, tp)
	}
	r.mu.RUnlock()

	for _, tp := range pipelines {
		if tp.Pipeline == nil || !tp.Pipeline.IsDisabled() {
			continue
		}
		// 暂停 TaskPipeline，停止继续提交推理任务，避免熔断后仍消耗推理资源
		tp.Pause()
		tp.notifyPipelineError(
			fmt.Sprintf("Pipeline 因持续 panic 被熔断 (taskType=%s)", tp.TaskType),
			map[string]any{"taskType": tp.TaskType, "channelID": r.ChannelID, "modelKey": tp.ModelKey},
		)
		r.mu.Lock()
		if r.State == RuntimeStateRunning {
			r.State = RuntimeStateFailed
			r.log.Warnw("runtime transitioned to Failed due to pipeline circuit breaker",
				"channelID", r.ChannelID, "taskType", tp.TaskType)
		}
		r.mu.Unlock()
	}
}

// SetNotifier 注入通知器，并同步设置到所有已存在的 TaskPipeline。
func (r *ChannelRuntime) SetNotifier(n Notifier) {
	r.mu.Lock()
	r.notifier = n
	for _, tp := range r.TaskPipelines {
		tp.SetErrorNotifier(n, r.attachedScenarioIDs)
	}
	r.mu.Unlock()
}

// attachedScenarioIDs 返回当前 attached scenario ID 列表（线程安全）。
func (r *ChannelRuntime) attachedScenarioIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.AttachedScenarios))
	for sid := range r.AttachedScenarios {
		ids = append(ids, sid)
	}
	return ids
}
