package inference

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type anomalyTimelineFailure struct {
	err error
}

type anomalyTimelineSamples struct {
	mutex     sync.Mutex
	queueWait []float64
	inference []float64
	service   []float64
}

func (s *anomalyTimelineSamples) add(result *types.InferenceResult) error {
	if result == nil {
		return fmt.Errorf("received nil result")
	}
	if result.Error != nil {
		return fmt.Errorf("inference result error: %w", result.Error)
	}
	if result.Anomaly == nil {
		return fmt.Errorf("result %d has no anomaly summary", result.FrameID)
	}
	timeline := result.Anomaly.Timeline
	if timeline.InferenceStartMonotonicNS == 0 || timeline.InferenceEndMonotonicNS == 0 ||
		timeline.InferenceEndMonotonicNS < timeline.InferenceStartMonotonicNS {
		return fmt.Errorf("result %d has invalid inference interval", result.FrameID)
	}
	if timeline.QueueWaitMS == nil || *timeline.QueueWaitMS < 0 {
		return fmt.Errorf("result %d has invalid queue wait", result.FrameID)
	}
	s.mutex.Lock()
	s.queueWait = append(s.queueWait, *timeline.QueueWaitMS)
	s.inference = append(s.inference, float64(timeline.InferenceEndMonotonicNS-timeline.InferenceStartMonotonicNS)/float64(time.Millisecond))
	s.service = append(s.service, float64(timeline.InferenceEndMonotonicNS-timeline.FrameReceivedMonotonicNS)/float64(time.Millisecond))
	s.mutex.Unlock()
	return nil
}

func timelinePercentile(values []float64, probability float64) float64 {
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

func timelineBenchmarkConfig(b *testing.B, variant string) anomaly.Config {
	b.Helper()
	fixturePath := filepath.Join("..", "..", "..", "raven-onnxruntime", "fixtures", "anomaly", variant)
	if _, err := os.Stat(fixturePath); err != nil {
		b.Skipf("anomaly fixture %s unavailable: %v", fixturePath, err)
	}
	cfg, err := anomaly.LoadConfig(fixturePath)
	if err != nil {
		b.Fatalf("anomaly.LoadConfig(%s) error = %v", variant, err)
	}
	cfg.OnnxRuntimeLibPath = os.Getenv("RAVEN_ORT_LIB_PATH")
	if cfg.OnnxRuntimeLibPath == "" {
		cfg.OnnxRuntimeLibPath = "lib/onnxruntime.dll"
	}
	cfg.ExecutionProviderPolicy = map[string]string{"cpu": "required"}
	return cfg
}

func timelineBenchmarkImage(cfg anomaly.Config) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, cfg.InputSize.X, cfg.InputSize.Y))
	for y := 0; y < cfg.InputSize.Y; y++ {
		for x := 0; x < cfg.InputSize.X; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*255)/(cfg.InputSize.X-1) + 1),
				G: uint8((y*255)/(cfg.InputSize.Y-1) + 1),
				B: 128,
				A: 255,
			})
		}
	}
	return img
}

func timelineBenchmarkRequest(cfg anomaly.Config, img image.Image, stream int, frame int64) *types.AnomalyTaskRequest {
	now := time.Now()
	return &types.AnomalyTaskRequest{
		ChannelID:                fmt.Sprintf("benchmark-stream-%02d", stream),
		FrameID:                  frame,
		ModelKey:                 "anomaly-model",
		Image:                    img,
		CaptureTime:              now.Add(-10 * time.Millisecond),
		StreamPTS:                time.Duration(frame) * time.Second,
		FrameReceivedAt:          now,
		DecodedAt:                now,
		FrameReceivedMonotonicNS: monotonicNow(),
		DecodeMonotonicNS:        monotonicNow(),
		Context: types.AnomalyTaskContext{
			DeploymentBindingID: "timeline-benchmark",
			CameraID:            cfg.CalibrationContext.CameraID,
			StreamID:            fmt.Sprintf("benchmark-stream-%02d", stream),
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

func BenchmarkAnomalyTimelineQueue(b *testing.B) {
	for _, variant := range []string{"efficientad-s", "padim-r18"} {
		for _, streams := range []int{1, 2, 4, 8} {
			b.Run(fmt.Sprintf("%s/streams=%d", variant, streams), func(b *testing.B) {
				cfg := timelineBenchmarkConfig(b, variant)
				engine, err := anomaly.NewEngine(cfg)
				if err != nil {
					b.Fatalf("anomaly.NewEngine() error = %v", err)
				}
				defer engine.Destroy()

				warmCtx := anomaly.AnomalyRuntimeContext{
					DeploymentBindingID:      "timeline-benchmark",
					CameraID:                 cfg.CalibrationContext.CameraID,
					StreamID:                 "benchmark-warmup",
					CaptureResolution:        cfg.CalibrationContext.CaptureResolution,
					DecodedResolution:        cfg.InputSize,
					ROIResolution:            cfg.InputSize,
					ROIPolicyHash:            cfg.CalibrationContext.ROIPolicyHash,
					ROIPolicyVersion:         cfg.CalibrationContext.ROIPolicyVersion,
					LightingProfile:          cfg.CalibrationContext.LightingProfile,
					Environment:              cfg.CalibrationContext.Environment,
					FrameReceivedMonotonicNS: 1,
					DecodeMonotonicNS:        2,
				}
				if _, err := engine.PredictAnomaly(timelineBenchmarkImage(cfg), warmCtx); err != nil {
					b.Fatalf("warmup PredictAnomaly error = %v", err)
				}

				adapter := NewAnomalyPredictorAdapter(engine, cfg)
				workers := make([]*Worker, 0, streams)
				for i := 0; i < streams; i++ {
					worker := NewWorker(adapter, &WorkerConfig{
						QueueSize:      512,
						MaxBatch:       1,
						BatchTimeout:   time.Millisecond,
						PredictTimeout: 30 * time.Second,
					})
					workers = append(workers, worker)
				}
				pool := NewWorkerPool(workers...)
				// Defer ordering guarantees pool quiesce before the direct engine cleanup.
				defer pool.Stop()
				manager := &Manager{
					workerPools:  map[string]*WorkerPool{"anomaly-model": pool},
					defaultModel: "anomaly-model",
					config: &config.Config{AI: config.AIConfig{
						Models: map[string]config.ModelConfig{"anomaly-model": {Task: "anomaly"}},
					}},
					log: logger.With(),
				}
				pool.Start()

				img := timelineBenchmarkImage(cfg)
				framesPerStream := min(256, max(1, b.N))
				totalFrames := framesPerStream * streams
				samples := &anomalyTimelineSamples{}
				firstFailure := atomic.Pointer[anomalyTimelineFailure]{}
				collected := atomic.Int64{}
				nextFrame := atomic.Int64{}
				collectedDone := make(chan struct{})
				readerWG := sync.WaitGroup{}
				readerWG.Add(len(workers))

				for _, worker := range workers {
					go func(worker *Worker) {
						defer readerWG.Done()
						for result := range worker.GetResultQueue() {
							if err := samples.add(result); err != nil {
								firstFailure.CompareAndSwap(nil, &anomalyTimelineFailure{err: err})
							}
							types.ReleaseInferenceResult(result)
							if collected.Add(1) == int64(totalFrames) {
								close(collectedDone)
							}
						}
					}(worker)
				}

				b.ResetTimer()
				submitWG := sync.WaitGroup{}
				for stream := 0; stream < streams; stream++ {
					submitWG.Add(1)
					go func(stream int) {
						defer submitWG.Done()
						for {
							frame := nextFrame.Add(1)
							if frame > int64(totalFrames) {
								return
							}
							if err := manager.SubmitAnomalyTask(timelineBenchmarkRequest(cfg, img, stream, frame)); err != nil {
								firstFailure.CompareAndSwap(nil, &anomalyTimelineFailure{err: err})
								return
							}
						}
					}(stream)
				}
				submitWG.Wait()

				select {
				case <-collectedDone:
				case <-time.After(2 * time.Minute):
					b.Fatalf("timeline benchmark timed out: collected=%d total=%d", collected.Load(), totalFrames)
				}
				b.StopTimer()
				pool.Stop()
				readerWG.Wait()

				if failure := firstFailure.Load(); failure != nil {
					b.Fatalf("timeline benchmark failure = %v", failure.err)
				}
				if got := collected.Load(); got != int64(totalFrames) {
					b.Fatalf("collected results = %d, want %d", got, totalFrames)
				}

				elapsed := b.Elapsed()
				b.ReportMetric(float64(streams), "streams")
				b.ReportMetric(float64(totalFrames), "frames")
				b.ReportMetric(float64(elapsed.Nanoseconds())/1e6, "wall_ms")
				b.ReportMetric(float64(totalFrames)/elapsed.Seconds(), "fps")
				b.ReportMetric(timelinePercentile(samples.queueWait, 0.50), "queue_wait_p50_ms")
				b.ReportMetric(timelinePercentile(samples.queueWait, 0.95), "queue_wait_p95_ms")
				b.ReportMetric(timelinePercentile(samples.queueWait, 0.99), "queue_wait_p99_ms")
				b.ReportMetric(timelinePercentile(samples.inference, 0.50), "inference_p50_ms")
				b.ReportMetric(timelinePercentile(samples.inference, 0.95), "inference_p95_ms")
				b.ReportMetric(timelinePercentile(samples.inference, 0.99), "inference_p99_ms")
				b.ReportMetric(timelinePercentile(samples.service, 0.50), "frame_service_p50_ms")
				b.ReportMetric(timelinePercentile(samples.service, 0.95), "frame_service_p95_ms")
				b.ReportMetric(timelinePercentile(samples.service, 0.99), "frame_service_p99_ms")
			})
		}
	}
}
