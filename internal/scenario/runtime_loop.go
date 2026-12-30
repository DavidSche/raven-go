package scenario

import (
	"image"
	"image/draw"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	internalwebrtc "github.com/DavidSche/raven-go/internal/webrtc"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (r *ChannelRuntime) OnFrame(frame *channel.Frame, skipInference bool) {
	if frame.Image == nil {
		return
	}

	fr := channel.NewFrameRef(frame, nil)
	r.FrameQueue.Push(fr)

	if !skipInference {
		subCount := r.FrameDistributor.SubscriberCount()
		if frame.ID%60 == 0 {
			r.log.Infow("distributing frame",
				"frameID", frame.ID,
				"subscriberCount", subCount,
			)
		}
		r.FrameDistributor.Distribute(frame)
	} else {
		if frame.ID%60 == 0 {
			r.log.Infow("frame skipped inference", "frameID", frame.ID)
		}
	}

	r.handleFramePush(frame)
}

func (r *ChannelRuntime) handleFramePush(frame *channel.Frame) {
	if frame.Image == nil || r.webrtcEp == nil {
		return
	}

	r.rawFrameMu.Lock()
	r.rawFrame = frame.Image
	r.rawFrameMu.Unlock()

	// Cache frame by FrameID so HandleInferenceResult can retrieve the
	// exact frame that produced the detections. Keep only the last 30
	// entries to bound memory.
	r.frameCacheMu.Lock()
	r.frameCache[frame.ID] = frame.Image
	if len(r.frameCache) > 30 {
		// FrameIDs are monotonically increasing; find and remove the
		// smallest (oldest) keys.
		minID := frame.ID
		for k := range r.frameCache {
			if k < minID {
				minID = k
			}
		}
		// Remove oldest entries until we're back to 20.
		for len(r.frameCache) > 20 {
			delete(r.frameCache, minID)
			nextMin := frame.ID
			for k := range r.frameCache {
				if k < nextMin {
					nextMin = k
				}
			}
			minID = nextMin
		}
	}
	r.frameCacheMu.Unlock()

	// When display mode is "hidden", skip encoding and display buffer push
	// to save CPU. Inference still runs independently.
	displayMode := r.GetDisplayMode()
	if displayMode == "hidden" {
		return
	}

	imgCopy := cloneImage(frame.Image)
	fps := float64(0)
	if detectTP, ok := r.TaskPipelines["detect"]; ok {
		fps = detectTP.Pipeline.GetVideoFPS()
	}

	displayBuf := r.webrtcEp.GetDisplayBuffer(r.ChannelID)

	if rgba, ok := imgCopy.(*image.RGBA); ok {
		r.mu.RLock()
		activeScenarios := make([]types.ScenarioInfo, 0, len(r.AttachedScenarios))
		for id, att := range r.AttachedScenarios {
			activeScenarios = append(activeScenarios, types.ScenarioInfo{
				ID:   id,
				Name: att.ScenarioID,
			})
		}
		r.mu.RUnlock()

		// When displayBuf is active, skip detection overlay (bbox/skeleton/label)
		// on the base frame. The DisplayBuffer will draw detections from the exact
		// synced metadata via drawOverlayWithConfig(). Drawing detections here from
		// the OverlayFrameCache (which holds stale positions) would cause double
		// boxes when the target moves: one stale box from cache, one precise box
		// from metadata. Only ROI and FPS are drawn here as non-detection overlays.
		if displayBuf != nil {
			r.OverlayComposer.Compose(rgba, r.OverlayCache, fps, activeScenarios, true)
		} else {
			r.OverlayComposer.Compose(rgba, r.OverlayCache, fps, activeScenarios, false)
		}
	}

	r.webrtcEp.UpdateChannelFrame(r.ChannelID, &internalwebrtc.ChannelFrame{
		Image:     imgCopy,
		FrameID:   frame.ID,
		Timestamp: time.Now(),
		FPS:       fps,
	})

	if displayBuf != nil {
		captureAt := frame.FrameCaptureTime
		if captureAt.IsZero() {
			captureAt = time.Now()
		}
		displayBuf.PushFrame(frame.ID, captureAt, imgCopy, frame.StreamPTS)
	}
}

func (r *ChannelRuntime) HandleInferenceResult(result *types.InferenceResult) {
	defer types.ReleaseInferenceResult(result)

	if result.IsROI {
		for _, det := range result.Detections {
			det.Box = image.Rect(
				det.Box.Min.X+result.ROIOffset.X,
				det.Box.Min.Y+result.ROIOffset.Y,
				det.Box.Max.X+result.ROIOffset.X,
				det.Box.Max.Y+result.ROIOffset.Y,
			)
			for i := range det.KeyPoints {
				det.KeyPoints[i].X += result.ROIOffset.X
				det.KeyPoints[i].Y += result.ROIOffset.Y
			}
			if det.TrackID == 0 && result.ROITrackID > 0 {
				det.TrackID = result.ROITrackID
			}
		}
		// Fix FrameWidth/FrameHeight: they are still the ROI crop size,
		// but detections are now in full-frame coordinates. Use the raw
		// frame dimensions so downstream (ROI drawing, rule engine) uses
		// the correct coordinate system.
		r.rawFrameMu.RLock()
		if r.rawFrame != nil {
			bounds := r.rawFrame.Bounds()
			result.FrameWidth = bounds.Dx()
			result.FrameHeight = bounds.Dy()
		}
		r.rawFrameMu.RUnlock()
	}

	r.mu.RLock()
	var targetTP *TaskPipeline
	if result.TaskType != "" {
		if tp, exists := r.TaskPipelines[result.TaskType]; exists && tp.Status == TaskPipelineStatusActive {
			targetTP = tp
		}
	}
	if targetTP == nil && result.ModelKey != "" {
		for _, tp := range r.TaskPipelines {
			if tp.ModelKey == result.ModelKey && tp.Status == TaskPipelineStatusActive {
				targetTP = tp
				break
			}
		}
	}
	if targetTP == nil {
		for _, tp := range r.TaskPipelines {
			if tp.Status == TaskPipelineStatusActive {
				targetTP = tp
				break
			}
		}
	}
	activeScenario := len(r.AttachedScenarios) > 0
	r.mu.RUnlock()

	if targetTP == nil {
		r.log.Warnw("HandleInferenceResult: no active task pipeline found",
			"channelID", result.ChannelID, "frameID", result.FrameID)
		return
	}

	targetTP.TaskComplete()

	if result.FrameID%300 == 0 {
		r.log.Infow("HandleInferenceResult",
			"channelID", result.ChannelID,
			"frameID", result.FrameID,
			"detectionCount", len(result.Detections),
			"processTime", result.ProcessTime.String(),
			"taskType", targetTP.TaskType,
			"modelKey", targetTP.ModelKey,
		)
	}

	if r.stateStore != nil && activeScenario {
		r.stateStore.UpdateFromInferenceResult(r.ChannelID, result)
	}

	if r.timelineStore != nil {
		r.timelineStore.UpdateModelResult(r.ChannelID, result)
	}

	overlayCache := r.channel.GetOverlayCache()

	var frameImg image.Image
	// Try to get the frame that matches the inference result's FrameID
	// to avoid temporal mismatch (detection boxes from frame N drawn on
	// frame N+k).
	r.frameCacheMu.RLock()
	if cached, ok := r.frameCache[result.FrameID]; ok {
		frameImg = cached
	}
	r.frameCacheMu.RUnlock()
	// Fallback to rawFrame if the exact frame is not in cache
	if frameImg == nil {
		r.rawFrameMu.RLock()
		if r.rawFrame != nil {
			frameImg = r.rawFrame
		}
		r.rawFrameMu.RUnlock()
	}

	pipeResult := targetTP.Pipeline.HandleInferenceResult(result, overlayCache, frameImg)

	if pipeResult != nil {
		r.OverlayCache.Update(pipeResult.Detections())

		if targetTP.TaskType == "detect" && r.dataBus != nil && len(pipeResult.Detections()) > 0 {
			regions := pipeline.DetectionsToRegions(pipeResult.Detections(), "detect")
			data := stages.StageDataFromRegions(r.ChannelID, "detect", result.FrameID, result.StreamPTS, regions)
			r.dataBus.Publish(data)
		}

		if infResult := pipeResult.Result(); infResult != nil && r.bridge != nil {
			if infResult.FrameID%100 == 0 {
				r.log.Infow("bridge.PushResult called",
					"frameID", infResult.FrameID,
					"detectionCount", len(pipeResult.Detections()),
					"lagMs", pipeResult.LagMs(),
				)
			}
			r.mu.RLock()
			if len(r.AttachedScenarios) > 0 {
				infResult.ActiveScenarios = make([]types.ScenarioInfo, 0, len(r.AttachedScenarios))
				for id, att := range r.AttachedScenarios {
					infResult.ActiveScenarios = append(infResult.ActiveScenarios, types.ScenarioInfo{
						ID:   id,
						Name: att.ScenarioID,
					})
				}
			}
			r.mu.RUnlock()

			r.bridge.PushResult(
				r.ChannelID,
				infResult,
				pipeResult.Detections(),
				pipeResult.DrawConfig(),
				pipeResult.LagMs(),
			)
		}

		if r.eventBus != nil && activeScenario {
			pipeResult.ForEachEvent(func(evt *events.Event) {
				r.eventBus.Publish(evt)
			})
		}
	}
}

func (r *ChannelRuntime) AttachScenario(scenarioID string, taskTypes []string, taskModes map[string]string, spatialAssets []pipeline.SpatialAssetDef, dslRules []*dsl.DSLRuleDef, display string, resolvedCfg config.ResolvedChannelConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 状态守卫：非 Running 态时无法 attach scenario（底层 TaskPipeline 可能已被 Release）
	if r.State != RuntimeStateRunning {
		r.log.Warnw("cannot attach scenario: runtime not running",
			"scenarioID", scenarioID, "channelID", r.ChannelID, "state", r.State)
		return
	}

	r.resolvedCfg = resolvedCfg
	r.taskModes = taskModes

	for _, taskType := range taskTypes {
		tp := r.EnsureTaskPipelineLocked(taskType)
		if taskType == "detect" && tp.ModelKey != resolvedCfg.ModelKey {
			oldKey := tp.ModelKey
			tp.UpdateModelKey(resolvedCfg.ModelKey)
			r.reregisterCallbacksLocked(oldKey, resolvedCfg.ModelKey)
			r.log.Infow("detect pipeline modelKey updated on reattach",
				"oldKey", oldKey, "newKey", resolvedCfg.ModelKey)
		}
	}

	r.AttachedScenarios[scenarioID] = &ScenarioAttachment{
		ScenarioID:    scenarioID,
		TaskTypes:     taskTypes,
		SpatialAssets: spatialAssets,
		DSLRules:      dslRules,
		Display:       display,
		AttachedAt:    time.Now(),
	}

	r.recalcDisplayModeLocked()

	detectTP := r.TaskPipelines["detect"]
	if detectTP != nil && detectTP.Pipeline != nil {
		roiMgr := detectTP.Pipeline.GetROIManager()
		ruleEngine := detectTP.Pipeline.GetRuleEngine()

		var regions []*types.ROI
		var lines []*spatial.LineDef
		if len(spatialAssets) > 0 {
			regions = roiMgr.SpatialAssetsToROI(spatialAssets)
			lines = roiMgr.SpatialAssetsToLines(spatialAssets)
			roiMgr.AttachGroup(scenarioID, regions, lines)
		}

		var roiRules []core.Rule
		var globalRules []core.Rule
		if len(dslRules) > 0 {
			for _, def := range dslRules {
				dslRule, err := dsl.NewDSLRule(def, roiMgr)
				if err != nil {
					logger.Errorw("failed to create DSL rule in AttachScenario", "ruleID", def.ID, "error", err)
					continue
				}
				adapter := pipeline.NewDSLRuleAdapter(dslRule, roiMgr)
				if len(def.Trigger.RoiRefs) > 0 {
					roiRules = append(roiRules, adapter)
				} else {
					globalRules = append(globalRules, adapter)
				}
			}
		}

		if len(roiRules) > 0 || len(globalRules) > 0 {
			ruleEngine.AttachGroup(scenarioID, roiRules, globalRules)
		}
	}

	r.Mode = RuntimeModeScenarioActive

	if len(r.AttachedScenarios) > 1 {
		r.Mode = RuntimeModeMultiScenario
	}

	for _, tp := range r.TaskPipelines {
		if tp.Status == TaskPipelineStatusIdle {
			tp.Status = TaskPipelineStatusActive
		}
		tp.LastUsedAt = time.Now()
	}

	r.log.Infow("scenario attached to runtime",
		"scenarioID", scenarioID, "taskTypes", taskTypes,
		"spatialAssetCount", len(spatialAssets), "dslRuleCount", len(dslRules))
}

func (r *ChannelRuntime) DetachScenario(scenarioID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 状态守卫：Stopped/Init/Failed 态的运行时中 scenario 不可能仍被 attach，直接返回
	if r.State == RuntimeStateStopped || r.State == RuntimeStateInit || r.State == RuntimeStateFailed {
		return
	}

	_, exists := r.AttachedScenarios[scenarioID]
	if exists {
		detectTP := r.TaskPipelines["detect"]
		if detectTP != nil && detectTP.Pipeline != nil {
			detectTP.Pipeline.GetROIManager().DetachGroup(scenarioID)
			detectTP.Pipeline.GetRuleEngine().DetachGroup(scenarioID)
		}
	}

	delete(r.AttachedScenarios, scenarioID)

	r.recalcDisplayModeLocked()

	for _, tp := range r.TaskPipelines {
		tp.LastUsedAt = time.Now()
		if len(r.AttachedScenarios) == 0 {
			if tp.TaskType != "detect" {
				tp.Status = TaskPipelineStatusIdle
			}
		}
	}

	if len(r.AttachedScenarios) == 0 {
		r.Mode = RuntimeModePreview
	} else if len(r.AttachedScenarios) == 1 {
		r.Mode = RuntimeModeScenarioActive
	}

	r.log.Infow("scenario detached from runtime",
		"scenarioID", scenarioID, "remainingScenarios", len(r.AttachedScenarios))
}

// recalcDisplayModeLocked recalculates the effective display mode from all
// attached scenarios. Priority: if any scenario says "always" → "always";
// else if any says "on_demand" → "on_demand"; else "hidden".
// Must be called with r.mu held.
func (r *ChannelRuntime) recalcDisplayModeLocked() {
	hasAlways := false
	hasOnDemand := false
	for _, att := range r.AttachedScenarios {
		d := att.Display
		if d == "" {
			d = "always" // default per ChannelBinding spec
		}
		switch d {
		case "always":
			hasAlways = true
		case "on_demand":
			hasOnDemand = true
		}
	}
	switch {
	case hasAlways:
		r.DisplayMode = "always"
	case hasOnDemand:
		r.DisplayMode = "on_demand"
	default:
		r.DisplayMode = "hidden"
	}
}

func cloneImage(src image.Image) image.Image {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)
	return dst
}
