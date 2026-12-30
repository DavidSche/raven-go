package scenario

import (
	"context"
	"fmt"
	"image"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

const (
	TaskPipelineStatusActive    = "active"
	TaskPipelineStatusIdle      = "idle"
	TaskPipelineStatusPaused    = "paused"
	TaskPipelineStatusReleasing = "releasing"
	TaskPipelineStatusReleased  = "released"
)

type PipelineMode string

const (
	PipelineModeFrame PipelineMode = "frame"
	PipelineModeROI   PipelineMode = "roi"
)

type TaskPipeline struct {
	TaskType   string
	ChannelID  string
	ModelKey   string
	Mode       PipelineMode
	Pipeline   *pipeline.ChannelPipeline
	FPS        float64
	TargetFPS  int
	LastUsedAt time.Time
	Status     string
	paused     bool

	releaseTimeout time.Duration

	frameCh     *channel.LatestFrameChannel
	frameCancel context.CancelFunc
	inflightWg  sync.WaitGroup
	mu          sync.RWMutex
	log         *zap.SugaredLogger

	roiSubCh    <-chan *stages.StageData
	roiCancel   context.CancelFunc
	roiThrottle *pipeline.ROIThrottle
	dataBus     stages.AIDataBus

	notifier                   Notifier
	attachedScenariosProvider  func() []string
	errorNotifySuppressedUntil time.Time
}

func NewTaskPipeline(taskType, channelID, modelKey string, cfg *config.Config) *TaskPipeline {
	resolved := config.ResolvedChannelConfig{ModelKey: modelKey}
	if cfg != nil && cfg.Pipeline != nil {
		resolved.Pipeline = cfg.Pipeline
	}

	p := pipeline.NewChannelPipeline(channelID, cfg, resolved)

	releaseTimeout := 10 * time.Second
	if cfg != nil && cfg.Scenario.ReleaseTimeoutMs > 0 {
		releaseTimeout = time.Duration(cfg.Scenario.ReleaseTimeoutMs) * time.Millisecond
	}

	return &TaskPipeline{
		TaskType:       taskType,
		ChannelID:      channelID,
		ModelKey:       modelKey,
		Mode:           PipelineModeFrame,
		Pipeline:       p,
		LastUsedAt:     time.Now(),
		Status:         TaskPipelineStatusActive,
		releaseTimeout: releaseTimeout,
		frameCh:        channel.NewLatestFrameChannel(),
		log: logger.With(
			zap.String("component", "task_pipeline"),
			zap.String("taskType", taskType),
			zap.String("channelID", channelID),
		),
	}
}

func (tp *TaskPipeline) StartFrameLoop(inferenceSvc InferenceService, depthProvider core.DepthEngineProvider) {
	if depthProvider != nil {
		tp.Pipeline.DepthEngineProvider = depthProvider
	}

	ctx, cancel := context.WithCancel(context.Background())
	tp.mu.Lock()
	tp.frameCancel = cancel
	tp.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		defer tp.log.Infow("frame loop goroutine exited", "taskType", tp.TaskType)

		submitCount := int64(0)
		skipCount := int64(0)
		for {
			select {
			case <-ctx.Done():
				tp.log.Infow("frame loop context cancelled", "taskType", tp.TaskType, "submitCount", submitCount)
				return
			case _, ok := <-tp.frameCh.Notify():
				if !ok {
					tp.log.Infow("frame loop notify channel closed", "taskType", tp.TaskType, "submitCount", submitCount)
					return
				}
				for {
					fr := tp.frameCh.Get()
					if fr == nil {
						break
					}
					frame := fr.GetFrame()
					if frame == nil || frame.Image == nil {
						fr.Release()
						continue
					}

					tp.mu.RLock()
					status := tp.Status
					tp.mu.RUnlock()

					if status != TaskPipelineStatusActive {
						fr.Release()
						skipCount++
						if skipCount%100 == 1 {
							tp.log.Warnw("frame loop: pipeline not active, skipping frame",
								"taskType", tp.TaskType, "status", status, "frameID", frame.ID, "skipCount", skipCount)
						}
						continue
					}

					if inferenceSvc != nil {
						captureTime := frame.FrameCaptureTime
						if captureTime.IsZero() {
							captureTime = time.Now()
						}
						if !tp.SubmitTask() {
							fr.Release()
							skipCount++
							if skipCount%100 == 1 {
								tp.log.Warnw("frame loop: SubmitTask returned false",
									"taskType", tp.TaskType, "frameID", frame.ID, "skipCount", skipCount)
							}
							continue
						}

						var err error
						if tp.TaskType == "anomaly" {
							err = tp.submitAnomalyFrame(inferenceSvc, frame, captureTime)
						} else {
							err = inferenceSvc.SubmitTaskWithModel(tp.ChannelID, frame.ID, frame.Image, tp.ModelKey, tp.TaskType, captureTime, frame.StreamPTS)
						}

						if err != nil {
							tp.TaskComplete()
							tp.log.Warnw("failed to submit inference task",
								"taskType", tp.TaskType, "modelKey", tp.ModelKey, "error", err)
							tp.notifyPipelineError(
								fmt.Sprintf("inference task submit failed: %v", err),
								map[string]any{"taskType": tp.TaskType, "modelKey": tp.ModelKey, "channelID": tp.ChannelID, "error": err.Error()},
							)
						} else {
							submitCount++
							if submitCount%60 == 0 {
								tp.log.Infow("frame loop submit count",
									"taskType", tp.TaskType, "submitCount", submitCount, "frameID", frame.ID)
							}
						}
					}
					fr.Release()
				}
			}
		}
	}()
}

func (tp *TaskPipeline) submitAnomalyFrame(inferenceSvc InferenceService, frame *channel.Frame, captureTime time.Time) error {
	modelCfg, err := inferenceSvc.GetModelConfig(tp.ModelKey)
	if err != nil {
		return fmt.Errorf("anomaly model config unavailable: %w", err)
	}
	if modelCfg.AnomalyContext == nil {
		return fmt.Errorf("%w: anomaly_context is required for model %s", types.ErrAnomalyDirectPredictUnsupported, tp.ModelKey)
	}

	bounds := frame.Image.Bounds().Size()

	captureWidth := frame.CaptureWidth
	if captureWidth <= 0 {
		captureWidth = frame.Width
	}
	captureHeight := frame.CaptureHeight
	if captureHeight <= 0 {
		captureHeight = frame.Height
	}

	req := &types.AnomalyTaskRequest{
		ChannelID:                tp.ChannelID,
		FrameID:                  frame.ID,
		ModelKey:                 tp.ModelKey,
		Image:                    frame.Image,
		CaptureTime:              captureTime,
		StreamPTS:                frame.StreamPTS,
		FrameReceivedAt:          frame.Timestamp,
		DecodedAt:                time.Now(),
		FrameReceivedMonotonicNS: frame.FrameReceivedMonotonicNS,
		DecodeMonotonicNS:        frame.DecodeMonotonicNS,
		Context: types.AnomalyTaskContext{
			DeploymentBindingID: modelCfg.AnomalyContext.DeploymentBindingID,
			CameraID:            modelCfg.AnomalyContext.CameraID,
			StreamID:            modelCfg.AnomalyContext.StreamID,
			CaptureResolution:   image.Point{X: captureWidth, Y: captureHeight},
			DecodedResolution:   bounds,
			ROIResolution:       bounds,
			ROIPolicyHash:       modelCfg.AnomalyContext.ROIPolicyHash,
			ROIPolicyVersion:    modelCfg.AnomalyContext.ROIPolicyVersion,
			LightingProfile:     modelCfg.AnomalyContext.LightingProfile,
			Environment:         modelCfg.AnomalyContext.Environment,
		},
	}
	return inferenceSvc.SubmitAnomalyTask(req)
}

func (tp *TaskPipeline) StopFrameLoop() {
	tp.mu.Lock()
	if tp.frameCancel != nil {
		tp.frameCancel()
		tp.frameCancel = nil
	}
	tp.mu.Unlock()
}

type FrameProvider func() image.Image

func (tp *TaskPipeline) StartROILoop(
	dataBus stages.AIDataBus,
	inferenceSvc InferenceService,
	labels []string,
	throttleInterval time.Duration,
	frameProvider FrameProvider,
) {
	tp.mu.Lock()
	tp.Mode = PipelineModeROI
	tp.dataBus = dataBus
	if throttleInterval > 0 {
		tp.roiThrottle = pipeline.NewROIThrottle(throttleInterval, 256)
	} else {
		tp.roiThrottle = pipeline.NewROIThrottle(100*time.Millisecond, 256)
	}
	tp.mu.Unlock()

	opts := stages.SubscribeOptions{
		ChannelID:  tp.ChannelID,
		TaskType:   "detect",
		BufferSize: 8,
	}
	tp.roiSubCh = dataBus.Subscribe(opts)

	ctx, cancel := context.WithCancel(context.Background())
	tp.mu.Lock()
	tp.roiCancel = cancel
	tp.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case data, ok := <-tp.roiSubCh:
				if !ok {
					return
				}
				if data == nil {
					continue
				}
				var frameImg image.Image
				if frameProvider != nil {
					frameImg = frameProvider()
				}
				tp.ProcessROIData(data, inferenceSvc, labels, frameImg)
			}
		}
	}()
}

func (tp *TaskPipeline) ProcessROIData(data *stages.StageData, inferenceSvc InferenceService, labels []string, frameImg image.Image) {
	if inferenceSvc == nil || data == nil {
		return
	}

	tp.mu.RLock()
	status := tp.Status
	throttle := tp.roiThrottle
	tp.mu.RUnlock()

	if status != TaskPipelineStatusActive {
		return
	}

	if len(data.Regions) == 0 {
		return
	}

	for _, region := range data.Regions {
		if len(labels) > 0 {
			matched := false
			for _, l := range labels {
				if region.Label == l {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		if throttle != nil && !throttle.ShouldInfer(region.TrackID) {
			continue
		}

		var roiImg image.Image
		if frameImg != nil {
			roiImg = pipeline.CropROI(frameImg, region.Box)
			if roiImg == nil {
				continue
			}
		}

		if !tp.SubmitTask() {
			continue
		}
		if err := inferenceSvc.SubmitROITask(
			tp.ChannelID, data.FrameID, roiImg,
			tp.ModelKey, tp.TaskType, time.Now(), data.StreamPTS,
			image.Point{X: region.Box.Min.X, Y: region.Box.Min.Y},
			int(region.TrackID),
		); err != nil {
			tp.TaskComplete()
			tp.log.Warnw("ROI inference submit failed",
				"taskType", tp.TaskType, "modelKey", tp.ModelKey, "trackID", region.TrackID, "error", err)
			tp.notifyPipelineError(
				fmt.Sprintf("ROI inference task submit failed: %v", err),
				map[string]any{"taskType": tp.TaskType, "modelKey": tp.ModelKey, "channelID": tp.ChannelID, "trackID": region.TrackID, "error": err.Error()},
			)
		}
	}
}

func (tp *TaskPipeline) StopROILoop() {
	tp.mu.Lock()
	if tp.roiCancel != nil {
		tp.roiCancel()
		tp.roiCancel = nil
	}
	if tp.roiSubCh != nil && tp.dataBus != nil {
		tp.dataBus.Unsubscribe(tp.roiSubCh)
		tp.roiSubCh = nil
	}
	tp.mu.Unlock()
}

func (tp *TaskPipeline) FrameChannel() *channel.LatestFrameChannel { return tp.frameCh }

func (tp *TaskPipeline) UpdateModelKey(modelKey string) {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	tp.ModelKey = modelKey
	tp.log.Infow("task pipeline modelKey updated", "newModelKey", modelKey)
}

func (tp *TaskPipeline) SetErrorNotifier(n Notifier, provider func() []string) {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	tp.notifier = n
	tp.attachedScenariosProvider = provider
}

func (tp *TaskPipeline) notifyPipelineError(message string, meta map[string]any) {
	tp.mu.Lock()
	n := tp.notifier
	provider := tp.attachedScenariosProvider
	if n == nil || provider == nil {
		tp.mu.Unlock()
		return
	}
	now := time.Now()
	if now.Before(tp.errorNotifySuppressedUntil) {
		tp.mu.Unlock()
		return
	}
	tp.errorNotifySuppressedUntil = now.Add(30 * time.Second)
	tp.mu.Unlock()

	for _, sid := range provider() {
		n.ScenarioPipelineError(sid, message, meta)
	}
}

func (tp *TaskPipeline) Release() error {
	tp.StopFrameLoop()
	tp.StopROILoop()

	tp.mu.Lock()
	tp.Status = TaskPipelineStatusReleasing
	tp.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		tp.inflightWg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(tp.releaseTimeout):
		tp.log.Warnw("task pipeline release timed out, forcing cleanup",
			"taskType", tp.TaskType, "timeout", tp.releaseTimeout)
	}

	tp.mu.Lock()
	defer tp.mu.Unlock()

	if tp.Pipeline != nil {
		tp.Pipeline.Cleanup()
	}

	tp.Status = TaskPipelineStatusReleased
	tp.log.Infow("task pipeline released", "taskType", tp.TaskType)
	return nil
}

func (tp *TaskPipeline) SubmitTask() bool {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	if tp.Status != TaskPipelineStatusActive {
		return false
	}
	tp.inflightWg.Add(1)
	return true
}

func (tp *TaskPipeline) TaskComplete() { tp.inflightWg.Done() }

func (tp *TaskPipeline) GetROIManager() *pipeline.ROIManager {
	tp.mu.RLock()
	defer tp.mu.RUnlock()
	if tp.Pipeline != nil {
		return tp.Pipeline.GetROIManager()
	}
	return nil
}

func (tp *TaskPipeline) GetRuleEngine() core.RuleEvaluator {
	tp.mu.RLock()
	defer tp.mu.RUnlock()
	if tp.Pipeline != nil {
		return tp.Pipeline.GetRuleEngine()
	}
	return nil
}

func (tp *TaskPipeline) GetFPS() float64 {
	tp.mu.RLock()
	defer tp.mu.RUnlock()
	if tp.Pipeline != nil {
		return tp.Pipeline.GetInferenceFPS()
	}
	return 0
}

func (tp *TaskPipeline) String() string {
	return fmt.Sprintf("TaskPipeline[%s](%s)", tp.TaskType, tp.Status)
}

func (tp *TaskPipeline) Pause() {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	if tp.paused {
		return
	}
	tp.paused = true
	tp.Status = TaskPipelineStatusPaused
	tp.log.Infow("task pipeline paused", "taskType", tp.TaskType)
}

func (tp *TaskPipeline) Resume() {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	if !tp.paused {
		return
	}
	tp.paused = false
	tp.Status = TaskPipelineStatusActive
	tp.LastUsedAt = time.Now()
	tp.log.Infow("task pipeline resumed", "taskType", tp.TaskType)
}
