package scenario

import (
	"context"
	"runtime/debug"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (r *ChannelRuntime) Start() error {
	r.mu.Lock()

	if r.State == RuntimeStateRunning {
		r.mu.Unlock()
		return nil
	}

	r.State = RuntimeStateStarting

	primaryTaskType := r.primaryTaskType()
	primaryPipeline := NewTaskPipeline(primaryTaskType, r.ChannelID, r.resolvedCfg.ModelKey, r.cfg)
	if r.timelineStore != nil {
		primaryPipeline.Pipeline.SetTimelineStore(r.timelineStore)
	}
	primaryPipeline.SetErrorNotifier(r.notifier, r.attachedScenarioIDs)
	r.TaskPipelines[primaryTaskType] = primaryPipeline

	r.FrameDistributor.Subscribe(primaryTaskType, primaryPipeline.FrameChannel())
	primaryPipeline.StartFrameLoop(r.inferenceSvc, r.depthProvider)

	roiManager := primaryPipeline.Pipeline.GetROIManager()
	drawCfg := DefaultDrawConfig()
	r.OverlayComposer = NewAIOverlayComposer(r.ChannelID, drawCfg, roiManager)

	if r.inferenceSvc != nil {
		if lc := r.inferenceSvc.GetLoadController(); lc != nil {
			primaryPipeline.Pipeline.SetOverlayAgeProvider(lc)
			if r.channel != nil {
				r.channel.SetLoadController(lc)
			}
		}
	}

	if r.channel != nil {
		r.channel.SetHealthCallback(func(channelID string, oldHealth, newHealth channel.ChannelHealth) {
			r.mu.Lock()
			var runtimeHealth string
			switch newHealth {
			case channel.ChannelHealthHealthy:
				runtimeHealth = RuntimeHealthHealthy
			case channel.ChannelHealthDegraded:
				runtimeHealth = RuntimeHealthDegraded
			case channel.ChannelHealthReconnecting:
				runtimeHealth = RuntimeHealthDegraded
			case channel.ChannelHealthDisconnected:
				runtimeHealth = RuntimeHealthStarving
			default:
				runtimeHealth = RuntimeHealthDegraded
			}
			r.Health = runtimeHealth

			// 断线/重连时暂停/恢复 TaskPipeline，避免无帧时浪费推理资源
			shouldPause := newHealth == channel.ChannelHealthDisconnected || newHealth == channel.ChannelHealthReconnecting
			shouldResume := newHealth == channel.ChannelHealthHealthy && (oldHealth == channel.ChannelHealthDisconnected || oldHealth == channel.ChannelHealthReconnecting)

			// 收集需要操作的 TaskPipeline（在锁内复制引用避免死锁）
			var pipelinesToPause []*TaskPipeline
			var pipelinesToResume []*TaskPipeline
			if shouldPause {
				for _, tp := range r.TaskPipelines {
					pipelinesToPause = append(pipelinesToPause, tp)
				}
			}
			if shouldResume {
				for _, tp := range r.TaskPipelines {
					pipelinesToResume = append(pipelinesToResume, tp)
				}
			}
			r.mu.Unlock()

			// 在锁外执行暂停/恢复操作
			for _, tp := range pipelinesToPause {
				tp.Pause()
				r.log.Infow("task pipeline paused due to channel disconnect", "channelID", channelID, "taskType", tp.TaskType)
			}
			for _, tp := range pipelinesToResume {
				tp.Resume()
				r.log.Infow("task pipeline resumed after channel recovery", "channelID", channelID, "taskType", tp.TaskType)
			}

			if newHealth != channel.ChannelHealthHealthy {
				r.log.Warnw("channel health degraded", "channelID", channelID, "oldHealth", oldHealth, "newHealth", newHealth, "runtimeHealth", runtimeHealth)
			} else if oldHealth != channel.ChannelHealthHealthy {
				r.log.Infow("channel health recovered", "channelID", channelID, "oldHealth", oldHealth, "newHealth", newHealth)
			}
		})
		r.Health = RuntimeHealthHealthy
	}

	if r.inferenceSvc != nil {
		r.inferenceSvc.RegisterSchedulerChannel(r.ChannelID)
	}

	// Capture pipeline reference for post-unlock initialization.
	pipelineRef := primaryPipeline.Pipeline

	r.State = RuntimeStateRunning
	r.Mode = RuntimeModePreview

	// Release the lock before calling startFrameLoop/initDisplayBuffer.
	// startFrameLoop() registers an inference callback that calls HandleInferenceResult,
	// which acquires r.mu.RLock(). If we call it while holding r.mu.Lock(), a concurrent
	// inference result would deadlock.
	r.mu.Unlock()

	r.initDisplayBuffer(pipelineRef)
	r.startFrameLoop()

	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	r.cleanupCancel = cancel
	r.mu.Unlock()
	go r.cleanupLoop(ctx)

	r.log.Infow("channel runtime started", "channelID", r.ChannelID, "modelKey", r.resolvedCfg.ModelKey, "taskType", primaryTaskType)
	return nil
}

func (r *ChannelRuntime) primaryTaskType() string {
	if r.modelTask(r.resolvedCfg.ModelKey) == "anomaly" {
		return "anomaly"
	}
	return "detect"
}

func (r *ChannelRuntime) modelTask(modelKey string) string {
	if r.inferenceSvc != nil {
		if modelCfg, err := r.inferenceSvc.GetModelConfig(modelKey); err == nil && modelCfg != nil {
			return modelCfg.Task
		}
	}
	if r.cfg == nil {
		return ""
	}
	modelCfg, err := r.cfg.AI.GetModelConfig(modelKey)
	if err != nil {
		return ""
	}
	return modelCfg.Task
}

func (r *ChannelRuntime) initDisplayBuffer(p *pipeline.ChannelPipeline) {
	if r.webrtcEp == nil {
		return
	}

	// Skip display buffer initialization when display mode is "hidden"
	if r.GetDisplayMode() == "hidden" {
		r.log.Infow("skipping display buffer init, display mode is hidden", "channelID", r.ChannelID)
		return
	}

	displayBufCfg := internalwebrtc.DefaultFrameDisplayBufferConfig()
	if r.cfg != nil && r.cfg.Outputs.WebRTC.DisplayMaxDelay > 0 {
		displayBufCfg.MaxDelay = time.Duration(r.cfg.Outputs.WebRTC.DisplayMaxDelay) * time.Millisecond
	}
	if r.cfg != nil && r.cfg.Outputs.WebRTC.DisplayOverlayMaxAge > 0 {
		displayBufCfg.OverlayMaxAge = time.Duration(r.cfg.Outputs.WebRTC.DisplayOverlayMaxAge) * time.Millisecond
	}

	displayBuf := r.webrtcEp.InitDisplayBuffer(r.ChannelID, displayBufCfg)
	if displayBuf != nil {
		if r.inferenceSvc != nil {
			if lc := r.inferenceSvc.GetLoadController(); lc != nil {
				displayBuf.SetLatencyEstimator(lc)
			}
		}
		if p != nil {
			predictorCfg := stages.DefaultPredictionConfig()
			predictor := stages.NewTrackerOverlayPredictor(p, predictorCfg)
			displayBuf.SetOverlayPredictor(predictor)
		}
	}
}

func (r *ChannelRuntime) startFrameLoop() {
	if r.inferenceSvc != nil {
		r.registerPrimaryInferenceCallback()
	}
	if r.channel == nil {
		return
	}

	r.frameSub = r.channel.Subscribe()
	sub := r.frameSub
	r.frameDone = make(chan struct{})

	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Errorw("panic recovered in goroutine", "error", rec, "stack", string(debug.Stack()))
			}
		}()
		defer close(r.frameDone)

		for {
			_, ok := <-sub.Notify()
			if !ok {
				return
			}
			for {
				fr := sub.Get()
				if fr == nil {
					break
				}
				frame := fr.GetFrame()
				if frame != nil {
					r.OnFrame(frame, fr.SkipInference())
				}
				fr.Release()
			}
		}
	}()
}

func (r *ChannelRuntime) registerPrimaryInferenceCallback() {
	callbackID := "channel_runtime_" + r.ChannelID
	r.inferenceSvc.RegisterChannelCallbackWithID(r.ChannelID, callbackID, func(result *types.InferenceResult) {
		r.HandleInferenceResult(result)
	}, r.resolvedCfg.ModelKey)
}

func (r *ChannelRuntime) reregisterCallbacksLocked(oldModelKey, newModelKey string) {
	if r.inferenceSvc == nil {
		return
	}

	callbackID := "channel_runtime_" + r.ChannelID

	if oldModelKey != "" {
		r.inferenceSvc.UnregisterChannelCallbackByID(r.ChannelID, callbackID, oldModelKey)
	}
	r.inferenceSvc.RegisterChannelCallbackWithID(r.ChannelID, callbackID, func(result *types.InferenceResult) {
		r.HandleInferenceResult(result)
	}, newModelKey)

	r.log.Infow("runtime callbacks reregistered", "channelID", r.ChannelID, "oldModelKey", oldModelKey, "newModelKey", newModelKey)
}

func (r *ChannelRuntime) registerROICallbackLocked(tp *TaskPipeline) {
	if r.inferenceSvc == nil || tp.ModelKey == "" {
		return
	}
	if detectTP, exists := r.TaskPipelines["detect"]; exists && detectTP.ModelKey == tp.ModelKey {
		r.log.Infow("skipping ROI callback registration: ModelKey already covered by detect pipeline callback",
			"taskType", tp.TaskType, "modelKey", tp.ModelKey)
		return
	}
	callbackID := "channel_runtime_" + r.ChannelID + "_" + tp.TaskType
	r.inferenceSvc.RegisterChannelCallbackWithID(r.ChannelID, callbackID, func(result *types.InferenceResult) {
		r.HandleInferenceResult(result)
	}, tp.ModelKey)
}

func (r *ChannelRuntime) EnsureTaskPipeline(taskType string) *TaskPipeline {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.EnsureTaskPipelineLocked(taskType)
}

func (r *ChannelRuntime) EnsureTaskPipelineLocked(taskType string) *TaskPipeline {
	if tp, exists := r.TaskPipelines[taskType]; exists {
		if tp.Status == TaskPipelineStatusIdle {
			tp.Status = TaskPipelineStatusActive
			tp.LastUsedAt = time.Now()
			if tp.Mode == PipelineModeFrame {
				r.FrameDistributor.Subscribe(taskType, tp.FrameChannel())
				tp.StartFrameLoop(r.inferenceSvc, r.depthProvider)
			} else if tp.Mode == PipelineModeROI {
				// 重激活闲置 ROI pipeline 时，先注销旧回调再重新注册，
				// 防止 registerROICallbackLocked 叠加注册导致同一 result 触发多次 TaskComplete()。
				// Fix 1（RegisterCallbackWithID 的 upsert 语义）已能防止重复；
				// 此处显式注销作为双重保险，并确保旧闭包被正确替换。
				if r.inferenceSvc != nil && tp.ModelKey != "" {
					roiCallbackID := "channel_runtime_" + r.ChannelID + "_" + tp.TaskType
					r.inferenceSvc.UnregisterChannelCallbackByID(r.ChannelID, roiCallbackID, tp.ModelKey)
				}
				roiCfg := r.getPipelineROIConfig(taskType)
				throttleInterval := time.Duration(roiCfg.ThrottleMs) * time.Millisecond
				tp.StartROILoop(r.dataBus, r.inferenceSvc, roiCfg.Labels, throttleInterval, r.GetCurrentFrame)
				r.registerROICallbackLocked(tp)
			}
		}
		return tp
	}

	modelKey := r.resolveModelKeyForTask(taskType)
	roiMode := r.isROIModel(modelKey)

	if !roiMode {
		for _, existing := range r.TaskPipelines {
			if existing.TaskType != taskType && existing.ModelKey == modelKey && existing.Mode == PipelineModeFrame && existing.Status == TaskPipelineStatusActive {
				roiMode = true
				r.log.Infow("auto-converting pipeline to ROI mode: ModelKey already used by active frame-mode pipeline",
					"taskType", taskType, "modelKey", modelKey, "existingTaskType", existing.TaskType)
				break
			}
		}
	}

	tp := NewTaskPipeline(taskType, r.ChannelID, modelKey, r.cfg)
	if r.timelineStore != nil {
		tp.Pipeline.SetTimelineStore(r.timelineStore)
	}
	tp.SetErrorNotifier(r.notifier, r.attachedScenarioIDs)
	r.TaskPipelines[taskType] = tp

	if roiMode {
		tp.Mode = PipelineModeROI
		roiCfg := r.getPipelineROIConfig(taskType)
		throttleInterval := time.Duration(roiCfg.ThrottleMs) * time.Millisecond
		tp.StartROILoop(r.dataBus, r.inferenceSvc, roiCfg.Labels, throttleInterval, r.GetCurrentFrame)
		r.registerROICallbackLocked(tp)
	} else {
		r.FrameDistributor.Subscribe(taskType, tp.FrameChannel())
		tp.StartFrameLoop(r.inferenceSvc, r.depthProvider)
	}

	r.log.Infow("task pipeline created", "taskType", taskType, "modelKey", modelKey, "mode", tp.Mode)
	return tp
}

func (r *ChannelRuntime) resolveModelKeyForTask(taskType string) string {
	if taskType == "detect" {
		return r.resolvedCfg.ModelKey
	}

	// 优先经 InferenceService 加锁访问（m.mu.RLock）遍历模型配置，避免直接迭代
	// 共享 config.AI.Models（与 inference 包同一实例）与 RegisterModel/UnregisterModel
	// 并发写 map 造成数据竞争。inferenceSvc 为 nil（仅测试场景）时回退到 cfg 直读。
	if r.inferenceSvc != nil {
		for _, key := range r.inferenceSvc.ListModels() {
			modelCfg, err := r.inferenceSvc.GetModelConfig(key)
			if err == nil && modelCfg.Task == taskType {
				return key
			}
		}
		return taskType
	}

	if r.cfg == nil {
		return taskType
	}

	for key, modelCfg := range r.cfg.AI.Models {
		if modelCfg.Task == taskType {
			return key
		}
	}

	return taskType
}

func (r *ChannelRuntime) isROIModel(modelKey string) bool {
	if r.taskModes != nil {
		if mode, ok := r.taskModes[modelKey]; ok {
			return mode == "roi"
		}
	}

	// 优先经 InferenceService 加锁访问（m.mu.RLock），避免直接读取共享 config.AI.Models
	// 与 RegisterModel/UnregisterModel 并发写 map 形成数据竞争。
	if r.inferenceSvc != nil {
		modelCfg, err := r.inferenceSvc.GetModelConfig(modelKey)
		if err != nil {
			return false
		}
		task := modelCfg.Task
		return task == "pose" || task == "seg" || task == "ocr" || task == "reid"
	}

	if r.cfg == nil {
		return false
	}
	modelCfg, err := r.cfg.AI.GetModelConfig(modelKey)
	if err != nil {
		return false
	}
	task := modelCfg.Task
	return task == "pose" || task == "seg" || task == "ocr" || task == "reid"
}

func (r *ChannelRuntime) getPipelineROIConfig(taskType string) config.PipelineROIConfig {
	defaultCfg := config.PipelineROIConfig{
		Enabled:         true,
		ThrottleMs:      100,
		MaxQueueSize:    8,
		MaxTrackEntries: 256,
	}

	if r.cfg == nil {
		return defaultCfg
	}

	if r.cfg.Pipeline != nil && r.cfg.Pipeline.ROI != nil {
		roiCfg := *r.cfg.Pipeline.ROI
		if !roiCfg.Enabled {
			roiCfg.Enabled = defaultCfg.Enabled
		}
		if roiCfg.ThrottleMs <= 0 {
			roiCfg.ThrottleMs = defaultCfg.ThrottleMs
		}
		if roiCfg.MaxQueueSize <= 0 {
			roiCfg.MaxQueueSize = defaultCfg.MaxQueueSize
		}
		if roiCfg.MaxTrackEntries <= 0 {
			roiCfg.MaxTrackEntries = defaultCfg.MaxTrackEntries
		}
		return roiCfg
	}

	return defaultCfg
}
