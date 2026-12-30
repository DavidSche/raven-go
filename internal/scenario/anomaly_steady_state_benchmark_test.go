package scenario

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/DavidSche/raven-go/internal/inference/models"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

type anomalySteadyStateFailure struct {
	err error
}

type anomalySteadyStateSamples struct {
	mutex sync.Mutex

	queueWait      []float64
	inference      []float64
	frameService   []float64
	decision       []float64
	detectionEvent []float64
	eventFrames    int
}

func (s *anomalySteadyStateSamples) add(result *types.InferenceResult, pipelineResult *core.PipelineResult) error {
	if result == nil {
		return fmt.Errorf("received nil inference result")
	}
	if result.Error != nil {
		return fmt.Errorf("frame %d inference failed: %w", result.FrameID, result.Error)
	}
	if result.Anomaly == nil {
		return fmt.Errorf("frame %d has no anomaly summary", result.FrameID)
	}
	if pipelineResult == nil {
		return fmt.Errorf("frame %d has no pipeline result", result.FrameID)
	}
	if pipelineResult.HasErrors() {
		return fmt.Errorf("frame %d pipeline reported errors", result.FrameID)
	}

	timeline := result.Anomaly.Timeline
	if timeline.FrameReceivedMonotonicNS == 0 || timeline.InferenceStartMonotonicNS == 0 ||
		timeline.InferenceEndMonotonicNS == 0 || timeline.InferenceEndMonotonicNS < timeline.InferenceStartMonotonicNS {
		return fmt.Errorf("frame %d has invalid anomaly timeline", result.FrameID)
	}
	if timeline.QueueWaitMS == nil || *timeline.QueueWaitMS < 0 {
		return fmt.Errorf("frame %d has invalid queue wait", result.FrameID)
	}
	if timeline.DecisionMonotonicNS < timeline.InferenceEndMonotonicNS {
		return fmt.Errorf("frame %d has invalid decision timeline", result.FrameID)
	}

	hasEvent := false
	pipelineResult.ForEachEvent(func(event *events.Event) {
		if event != nil && event.Type == "anomaly" {
			hasEvent = true
		}
	})
	if hasEvent {
		if timeline.EventCreatedMonotonicNS == 0 || timeline.EventCreatedMonotonicNS < timeline.DecisionMonotonicNS {
			return fmt.Errorf("frame %d has invalid event timeline", result.FrameID)
		}
		s.detectionEvent = append(s.detectionEvent,
			float64(timeline.EventCreatedMonotonicNS-timeline.InferenceEndMonotonicNS)/float64(time.Millisecond))
		s.eventFrames++
	}

	s.queueWait = append(s.queueWait, *timeline.QueueWaitMS)
	s.inference = append(s.inference,
		float64(timeline.InferenceEndMonotonicNS-timeline.InferenceStartMonotonicNS)/float64(time.Millisecond))
	s.frameService = append(s.frameService,
		float64(timeline.InferenceEndMonotonicNS-timeline.FrameReceivedMonotonicNS)/float64(time.Millisecond))
	s.decision = append(s.decision,
		float64(timeline.DecisionMonotonicNS-timeline.FrameReceivedMonotonicNS)/float64(time.Millisecond))
	return nil
}

func (s *anomalySteadyStateSamples) resultCount() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return len(s.inference)
}

func (s *anomalySteadyStateSamples) eventFrameCount() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.eventFrames
}

func (s *anomalySteadyStateSamples) metrics() map[string]float64 {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	metrics := map[string]float64{
		"queue_wait_p50_ms":      percentileMS(s.queueWait, 0.50),
		"queue_wait_p95_ms":      percentileMS(s.queueWait, 0.95),
		"queue_wait_p99_ms":      percentileMS(s.queueWait, 0.99),
		"inference_p50_ms":       percentileMS(s.inference, 0.50),
		"inference_p95_ms":       percentileMS(s.inference, 0.95),
		"inference_p99_ms":       percentileMS(s.inference, 0.99),
		"frame_service_p50_ms":   percentileMS(s.frameService, 0.50),
		"frame_service_p95_ms":   percentileMS(s.frameService, 0.95),
		"frame_service_p99_ms":   percentileMS(s.frameService, 0.99),
		"decision_p50_ms":        percentileMS(s.decision, 0.50),
		"decision_p95_ms":        percentileMS(s.decision, 0.95),
		"decision_p99_ms":        percentileMS(s.decision, 0.99),
		"detection_event_p50_ms": percentileMS(s.detectionEvent, 0.50),
		"detection_event_p95_ms": percentileMS(s.detectionEvent, 0.95),
		"detection_event_p99_ms": percentileMS(s.detectionEvent, 0.99),
	}
	return metrics
}

func percentileMS(values []float64, probability float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	index := int(float64(len(sorted))*probability + 0.999999)
	if index < 1 {
		index = 1
	}
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}

func anomalySteadyStateFixturePath(variant string) string {
	return filepath.Join("..", "..", "..", "raven-onnxruntime", "fixtures", "anomaly", variant)
}

func anomalySteadyStateModelType(variant string) string {
	if variant == "efficientad-s" {
		return "efficient-ad"
	}
	return "padim"
}

func anomalySteadyStateConfig(tb testing.TB, variant string) anomaly.Config {
	tb.Helper()
	fixturePath := anomalySteadyStateFixturePath(variant)
	if _, err := os.Stat(fixturePath); err != nil {
		tb.Skipf("anomaly fixture %s unavailable: %v", fixturePath, err)
	}
	cfg, err := anomaly.LoadConfig(fixturePath)
	if err != nil {
		tb.Fatalf("anomaly.LoadConfig(%s) error = %v", fixturePath, err)
	}

	cfg.OnnxRuntimeLibPath = os.Getenv("RAVEN_ORT_LIB_PATH")
	if cfg.OnnxRuntimeLibPath == "" {
		cfg.OnnxRuntimeLibPath = filepath.Join("..", "..", "..", "raven-go", "lib", "onnxruntime.dll")
	}
	if _, err := os.Stat(cfg.OnnxRuntimeLibPath); err != nil {
		tb.Skipf("ONNX Runtime library %s unavailable: %v", cfg.OnnxRuntimeLibPath, err)
	}
	cfg.ExecutionProviderPolicy = map[string]string{"cpu": "required"}
	return cfg
}

func anomalySteadyStateImage(cfg anomaly.Config) *image.RGBA {
	bounds := image.Rect(0, 0, cfg.InputSize.X, cfg.InputSize.Y)
	img := image.NewRGBA(bounds)
	// A high-frequency deterministic input keeps frames distinct without turning
	// this benchmark into a model-quality or business-detection claim.
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*13) % 256),
				G: uint8((x*29 + y*3) % 256),
				B: 128,
				A: 255,
			})
		}
	}
	return img
}

func anomalySteadyStateRuleConfig() *config.RulesConfig {
	return &config.RulesConfig{
		Enabled: true,
		Types: map[string]config.RuleTypeConfig{
			pipeline.AnomalyScoreRuleType: {
				Label:    "anomaly score",
				Event:    "anomaly",
				Priority: "high",
				DefaultParams: map[string]any{
					"consecutive_frames":     2,
					"alert_cooldown_seconds": 0,
				},
			},
		},
	}
}

func anomalySteadyStateModelConfig(modelKey, modelType, fixturePath string, fixtureCfg anomaly.Config) *config.ModelConfig {
	return &config.ModelConfig{
		Type:        modelType,
		ModelPath:   fixturePath,
		OnnxLibPath: fixtureCfg.OnnxRuntimeLibPath,
		Task:        "anomaly",
		NumThreads:  fixtureCfg.NumThreads,
		AnomalyContext: &config.AnomalyContextConfig{
			DeploymentBindingID: "steady-state-benchmark",
			CameraID:            fixtureCfg.CalibrationContext.CameraID,
			StreamID:            "steady-state-warmup",
			ROIPolicyHash:       fixtureCfg.CalibrationContext.ROIPolicyHash,
			ROIPolicyVersion:    fixtureCfg.CalibrationContext.ROIPolicyVersion,
			LightingProfile:     fixtureCfg.CalibrationContext.LightingProfile,
			Environment:         fixtureCfg.CalibrationContext.Environment,
		},
	}
}

func anomalySteadyStatePipeline(channelID, modelKey string, modelCfg *config.ModelConfig) *TaskPipeline {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{modelKey: *modelCfg}
	cfg.Rules = *anomalySteadyStateRuleConfig()
	cfg.Pipeline.Stages = []config.StageConfig{{Name: "rule_engine", Enabled: true}}
	return NewTaskPipeline("anomaly", channelID, modelKey, cfg)
}

func anomalySteadyStateRequest(cfg anomaly.Config, img image.Image, modelKey, channelID string, frameID int64) *types.AnomalyTaskRequest {
	frameReceived := clock.Now()
	return &types.AnomalyTaskRequest{
		ChannelID:                channelID,
		FrameID:                  frameID,
		ModelKey:                 modelKey,
		Image:                    img,
		CaptureTime:              time.Now().Add(-10 * time.Millisecond),
		StreamPTS:                time.Duration(frameID) * 500 * time.Millisecond,
		FrameReceivedAt:          time.Now(),
		DecodedAt:                time.Now(),
		FrameReceivedMonotonicNS: frameReceived,
		DecodeMonotonicNS:        clock.Now(),
		Context: types.AnomalyTaskContext{
			DeploymentBindingID: "steady-state-benchmark",
			CameraID:            cfg.CalibrationContext.CameraID,
			StreamID:            channelID,
			CaptureResolution:   cfg.CalibrationContext.CaptureResolution,
			DecodedResolution:   cfg.InputSize,
			ROIResolution:       cfg.InputSize,
			ROIPolicyHash:       cfg.CalibrationContext.ROIPolicyHash,
			ROIPolicyVersion:    cfg.CalibrationContext.ROIPolicyVersion,
			LightingProfile:     cfg.CalibrationContext.LightingProfile,
			Environment:         cfg.CalibrationContext.Environment,
		},
	}
}

func BenchmarkAnomalySteadyStatePipeline(b *testing.B) {
	pipeline.RegisterBuiltins()

	targetFPS := 2
	if value := os.Getenv("RAVEN_ANOMALY_STEADY_FPS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed <= 0 {
			b.Fatalf("RAVEN_ANOMALY_STEADY_FPS must be a positive integer, got %q", value)
		}
		targetFPS = parsed
	}
	aggregateInterval := time.Second / time.Duration(targetFPS)

	for _, variant := range []string{"efficientad-s", "padim-r18"} {
		for _, streams := range []int{1, 2, 4, 8} {
			b.Run(fmt.Sprintf("%s/streams=%d/fps=%d", variant, streams, targetFPS), func(b *testing.B) {
				fixtureCfg := anomalySteadyStateConfig(b, variant)
				fixturePath := anomalySteadyStateFixturePath(variant)
				img := anomalySteadyStateImage(fixtureCfg)
				modelKey := "anomaly-steady"
				modelCfg := anomalySteadyStateModelConfig(modelKey, anomalySteadyStateModelType(variant), fixturePath, fixtureCfg)

				managerCfg := config.DefaultConfig()
				managerCfg.AI.DefaultModel = modelKey
				managerCfg.AI.Models = map[string]config.ModelConfig{modelKey: *modelCfg}
				managerCfg.AI.OnnxLibPath = fixtureCfg.OnnxRuntimeLibPath
				managerCfg.Runtime.Inference.NumWorkers = 1
				managerCfg.Runtime.Inference.MaxBatch = 1
				managerCfg.Runtime.Inference.QueueSize = 64
				managerCfg.Runtime.Inference.BatchTimeout = 1
				managerCfg.Runtime.Inference.PredictTimeout = 30000
				managerCfg.Runtime.Scheduling.MaxQueuePerChannel = 32
				managerCfg.Runtime.Scheduling.OutputQueueSize = 64
				managerCfg.Runtime.Batching.MaxBatch = 1
				managerCfg.Runtime.Batching.MaxPerChannel = 1
				managerCfg.Runtime.Batching.Timeout = 1
				managerCfg.Runtime.Batching.OutputSize = 64
				managerCfg.Runtime.Adaptive.Enabled = false
				if err := managerCfg.Validate(); err != nil {
					b.Fatalf("manager config validation error = %v", err)
				}

				manager, err := inference.NewManager(managerCfg)
				if err != nil {
					b.Fatalf("inference.NewManager() error = %v", err)
				}
				defer manager.Stop()

				if err := manager.Start(); err != nil {
					b.Fatalf("inference.Manager.Start() error = %v", err)
				}
				// Public Manager warmup exercises the configured adapter path and
				// happens before the benchmark timer, matching production startup.
				if err := manager.Warmup(); err != nil {
					b.Fatalf("inference.Manager.Warmup() error = %v", err)
				}

				pipelines := make([]*TaskPipeline, 0, streams)
				pipelineIndexes := make(map[string]int, streams)
				for stream := 0; stream < streams; stream++ {
					channelID := fmt.Sprintf("steady-state-%02d", stream)
					manager.RegisterSchedulerChannel(channelID)
					pipelineIndexes[channelID] = stream
					pipelines = append(pipelines, anomalySteadyStatePipeline(channelID, modelKey, modelCfg))
				}

				framesPerStream := max(1, b.N)
				totalFrames := framesPerStream * streams
				samples := &anomalySteadyStateSamples{}
				firstFailure := atomic.Pointer[anomalySteadyStateFailure]{}
				collected := make(chan *types.InferenceResult, 64)
				resultQueue := manager.GetResultQueue()
				if resultQueue == nil {
					b.Fatal("inference manager result queue is unavailable")
				}

				readerWG := sync.WaitGroup{}
				readerWG.Add(1)
				go func() {
					defer readerWG.Done()
					for result := range collected {
						index, ok := pipelineIndexes[result.ChannelID]
						if !ok {
							firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
								err: fmt.Errorf("unexpected channel %q for frame %d", result.ChannelID, result.FrameID),
							})
							types.ReleaseInferenceResult(result)
							continue
						}
						if result.FrameID <= 0 || result.FrameID > int64(framesPerStream) {
							firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
								err: fmt.Errorf("channel %s frame %d is outside benchmark range", result.ChannelID, result.FrameID),
							})
							types.ReleaseInferenceResult(result)
							continue
						}
						if result.ModelKey != modelKey {
							firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
								err: fmt.Errorf("result model key %q, want %q", result.ModelKey, modelKey),
							})
						}

						pipelineResult := pipelines[index].Pipeline.HandleInferenceResult(result, nil, img)
						if err := samples.add(result, pipelineResult); err != nil {
							firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{err: err})
						}
						types.ReleaseInferenceResult(result)
					}
				}()

				submitInterval := aggregateInterval * time.Duration(streams)
				collectionTimeout := time.Duration(totalFrames)*submitInterval + 2*time.Minute
				submitWG := sync.WaitGroup{}
				submitWG.Add(streams)
				b.ResetTimer()
				for stream := 0; stream < streams; stream++ {
					go func(stream int) {
						defer submitWG.Done()
						channelID := fmt.Sprintf("steady-state-%02d", stream)
						nextSend := time.Now()
						for frame := int64(1); frame <= int64(framesPerStream); frame++ {
							if delay := time.Until(nextSend); delay > 0 {
								time.Sleep(delay)
							}
							request := anomalySteadyStateRequest(fixtureCfg, img, modelKey, channelID, frame)
							if err := manager.SubmitAnomalyTask(request); err != nil {
								firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
									err: fmt.Errorf("stream %d frame %d submit failed: %w", stream, frame, err),
								})
								return
							}
							nextSend = nextSend.Add(submitInterval)
						}
					}(stream)
				}
				submitWG.Wait()

				collectionDone := make(chan struct{})
				collectedCount := atomic.Int64{}
				go func() {
					defer close(collectionDone)
					defer close(collected)

					count := int64(0)
					for count < int64(totalFrames) {
						select {
						case result, ok := <-resultQueue:
							if !ok {
								firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
									err: fmt.Errorf("result queue closed after %d of %d results", count, totalFrames),
								})
								return
							}
							collected <- result
							count++
							collectedCount.Store(count)
						case <-time.After(collectionTimeout):
							firstFailure.CompareAndSwap(nil, &anomalySteadyStateFailure{
								err: fmt.Errorf("steady-state benchmark timed out: collected=%d total=%d",
									collectedCount.Load(), totalFrames),
							})
							return
						}
					}
				}()

				select {
				case <-collectionDone:
					readerWG.Wait()
					b.StopTimer()
					manager.Stop()
				case <-time.After(collectionTimeout):
					b.StopTimer()
					manager.Stop()
					<-collectionDone
					readerWG.Wait()
				}

				if failure := firstFailure.Load(); failure != nil {
					b.Fatalf("steady-state benchmark failed: %v", failure.err)
				}
				if got := samples.resultCount(); got != totalFrames {
					b.Fatalf("collected samples = %d, want %d", got, totalFrames)
				}

				elapsed := b.Elapsed()
				b.ReportMetric(float64(streams), "streams")
				b.ReportMetric(float64(targetFPS), "target_fps")
				b.ReportMetric(float64(totalFrames), "frames")
				b.ReportMetric(float64(samples.eventFrameCount()), "event_frames")
				b.ReportMetric(float64(elapsed.Nanoseconds())/1e6, "wall_ms")
				b.ReportMetric(float64(totalFrames)/elapsed.Seconds(), "fps")
				for name, value := range samples.metrics() {
					b.ReportMetric(value, name)
				}

				for _, taskPipeline := range pipelines {
					taskPipeline.Pipeline.Cleanup()
				}
			})
		}
	}
}
