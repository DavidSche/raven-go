package scenario

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

const (
	anomalyStabilityDefaultDuration  = 8 * time.Hour
	anomalyStabilityMinimumSmokeTime = 8 * time.Hour
	anomalyStabilityBlockLength      = 8
	anomalyStabilityDefaultMapDown   = 8
)

type anomalyStabilitySettings struct {
	variant             string
	totalDuration       time.Duration
	targetFPS           int
	streams             int
	mapDownsample       int
	maxRSSGrowthMIB     float64
	maxPrivateGrowthMIB float64
	maxHeapGrowthMIB    float64
	maxGoroutineGrowth  int
}

type anomalyStabilitySamples struct {
	queueWait        []float64
	inference        []float64
	frameService     []float64
	decision         []float64
	detectionEvent   []float64
	normalFrames     int64
	anomalyFrames    int64
	eventFrames      int64
	falseEventFrames int64
	minScore         float32
	maxScore         float32
}

func (s *anomalyStabilitySamples) observe(
	result *types.InferenceResult,
	pipelineResult *core.PipelineResult,
	frameID int64,
	mapEnabled bool,
) error {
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

	summary := result.Anomaly
	if mapEnabled {
		if summary.AnomalyMap == nil {
			return fmt.Errorf("frame %d has no anomaly map in map-on phase", result.FrameID)
		}
		if summary.MapWidth <= 0 || summary.MapHeight <= 0 ||
			len(summary.AnomalyMap) != summary.MapWidth*summary.MapHeight {
			return fmt.Errorf("frame %d has invalid anomaly map dimensions", result.FrameID)
		}
	} else if summary.AnomalyMap != nil || summary.MapWidth != 0 || summary.MapHeight != 0 {
		return fmt.Errorf("frame %d unexpectedly retained an anomaly map in map-off phase", result.FrameID)
	}

	timeline := summary.Timeline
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

	isAnomalyInput := (frameID-1)/anomalyStabilityBlockLength%2 == 1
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
		if !isAnomalyInput {
			s.falseEventFrames++
		}
	}

	s.queueWait = append(s.queueWait, *timeline.QueueWaitMS)
	s.inference = append(s.inference,
		float64(timeline.InferenceEndMonotonicNS-timeline.InferenceStartMonotonicNS)/float64(time.Millisecond))
	s.frameService = append(s.frameService,
		float64(timeline.InferenceEndMonotonicNS-timeline.FrameReceivedMonotonicNS)/float64(time.Millisecond))
	s.decision = append(s.decision,
		float64(timeline.DecisionMonotonicNS-timeline.FrameReceivedMonotonicNS)/float64(time.Millisecond))

	if len(s.inference) == 1 || summary.Score < s.minScore {
		s.minScore = summary.Score
	}
	if len(s.inference) == 1 || summary.Score > s.maxScore {
		s.maxScore = summary.Score
	}
	if isAnomalyInput {
		s.anomalyFrames++
	} else {
		s.normalFrames++
	}
	return nil
}

type stabilityResourceSummary struct {
	baseline          stabilityProcessStats
	final             stabilityProcessStats
	peakRSSBytes      uint64
	minRSSBytes       uint64
	peakPrivateBytes  uint64
	heapBaselineBytes uint64
	heapFinalBytes    uint64
	heapPeakBytes     uint64
	goroutineBaseline int
	goroutineFinal    int
	goroutineMin      int
	goroutineMax      int
}

type stabilityResourceMonitor struct {
	mutex             sync.Mutex
	stop              chan struct{}
	done              chan struct{}
	stopOnce          sync.Once
	baseline          stabilityProcessStats
	final             stabilityProcessStats
	peakRSS           uint64
	minRSS            uint64
	peakPrivate       uint64
	goroutineBaseline int
	goroutineFinal    int
	goroutineMin      int
	goroutineMax      int
	heapBaseline      uint64
	heapFinal         uint64
	heapPeak          uint64
}

func startStabilityResourceMonitor(sampleInterval time.Duration) (*stabilityResourceMonitor, error) {
	baseline, err := readStabilityProcessStats()
	if err != nil {
		return nil, err
	}

	var baselineMem runtime.MemStats
	runtime.ReadMemStats(&baselineMem)
	monitor := &stabilityResourceMonitor{
		stop:              make(chan struct{}),
		done:              make(chan struct{}),
		baseline:          baseline,
		final:             baseline,
		peakRSS:           baseline.workingSetBytes,
		minRSS:            baseline.workingSetBytes,
		peakPrivate:       baseline.privateBytes,
		heapBaseline:      baselineMem.HeapAlloc,
		heapFinal:         baselineMem.HeapAlloc,
		heapPeak:          baselineMem.HeapAlloc,
		goroutineBaseline: runtime.NumGoroutine(),
		goroutineFinal:    runtime.NumGoroutine(),
		goroutineMin:      runtime.NumGoroutine(),
		goroutineMax:      runtime.NumGoroutine(),
	}

	go func() {
		defer close(monitor.done)
		ticker := time.NewTicker(sampleInterval)
		defer ticker.Stop()

		for {
			select {
			case <-monitor.stop:
				monitor.observe()
				return
			case <-ticker.C:
				monitor.observe()
			}
		}
	}()
	return monitor, nil
}

func (m *stabilityResourceMonitor) observe() {
	stats, err := readStabilityProcessStats()
	goroutines := runtime.NumGoroutine()
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if err == nil {
		m.final = stats
		if stats.workingSetBytes > m.peakRSS {
			m.peakRSS = stats.workingSetBytes
		}
		if stats.workingSetBytes < m.minRSS {
			m.minRSS = stats.workingSetBytes
		}
		if stats.privateBytes > m.peakPrivate {
			m.peakPrivate = stats.privateBytes
		}
		if m.heapBaseline == 0 {
			m.heapBaseline = stats.heapAllocBytes
		}
		if stats.heapAllocBytes > m.heapPeak {
			m.heapPeak = stats.heapAllocBytes
		}
		m.heapFinal = stats.heapAllocBytes
	}
	if goroutines < m.goroutineMin {
		m.goroutineMin = goroutines
	}
	if goroutines > m.goroutineMax {
		m.goroutineMax = goroutines
	}
	m.goroutineFinal = goroutines
}

func (m *stabilityResourceMonitor) finish() (stabilityResourceSummary, error) {
	m.stopOnce.Do(func() { close(m.stop) })
	<-m.done
	runtime.GC()

	var finalMem runtime.MemStats
	runtime.ReadMemStats(&finalMem)
	finalStats, err := readStabilityProcessStats()
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if err == nil {
		m.final = finalStats
		if finalStats.workingSetBytes > m.peakRSS {
			m.peakRSS = finalStats.workingSetBytes
		}
		if finalStats.privateBytes > m.peakPrivate {
			m.peakPrivate = finalStats.privateBytes
		}
	}
	if m.goroutineFinal < m.goroutineMin {
		m.goroutineMin = m.goroutineFinal
	}
	if m.goroutineFinal > m.goroutineMax {
		m.goroutineMax = m.goroutineFinal
	}

	return stabilityResourceSummary{
		baseline:          m.baseline,
		final:             m.final,
		peakRSSBytes:      m.peakRSS,
		minRSSBytes:       m.minRSS,
		peakPrivateBytes:  m.peakPrivate,
		heapBaselineBytes: m.heapBaseline,
		heapFinalBytes:    m.heapFinal,
		heapPeakBytes:     m.heapPeak,
		goroutineBaseline: m.goroutineBaseline,
		goroutineFinal:    m.goroutineFinal,
		goroutineMin:      m.goroutineMin,
		goroutineMax:      m.goroutineMax,
	}, err
}

func anomalyStabilityEnvDuration(t *testing.T) time.Duration {
	t.Helper()
	if value := os.Getenv("RAVEN_ANOMALY_STABILITY_DURATION"); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed <= 0 {
			t.Fatalf("RAVEN_ANOMALY_STABILITY_DURATION must be a positive Go duration, got %q", value)
		}
		return parsed
	}
	return anomalyStabilityDefaultDuration
}

func anomalyStabilityPositiveEnv(t *testing.T, name string, fallback int) int {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		t.Fatalf("%s must be a positive integer, got %q", name, value)
	}
	return parsed
}

func anomalyStabilityMIBEnv(t *testing.T, name string, fallback float64) float64 {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed <= 0 {
		t.Fatalf("%s must be a positive number, got %q", name, value)
	}
	return parsed
}

func anomalyStabilitySettingsFromEnv(t *testing.T) anomalyStabilitySettings {
	t.Helper()
	variant := os.Getenv("RAVEN_ANOMALY_STABILITY_VARIANT")
	if variant == "" {
		variant = "padim-r18"
	}
	if variant != "efficientad-s" && variant != "padim-r18" {
		t.Fatalf("RAVEN_ANOMALY_STABILITY_VARIANT must be efficientad-s or padim-r18, got %q", variant)
	}

	duration := anomalyStabilityEnvDuration(t)
	if duration < anomalyStabilityMinimumSmokeTime && os.Getenv("RAVEN_ANOMALY_STABILITY_ALLOW_SHORT") != "1" {
		t.Fatalf("RAVEN_ANOMALY_STABILITY_DURATION=%s is below the 8h minimum smoke; set RAVEN_ANOMALY_STABILITY_ALLOW_SHORT=1 only for development smoke", duration)
	}
	if duration < 2*time.Second {
		t.Fatalf("stability duration must be at least 2s, got %s", duration)
	}

	targetFPS := anomalyStabilityPositiveEnv(t, "RAVEN_ANOMALY_STABILITY_FPS", 2)
	if targetFPS > 120 {
		t.Fatalf("RAVEN_ANOMALY_STABILITY_FPS must be between 1 and 120, got %d", targetFPS)
	}
	streams := anomalyStabilityPositiveEnv(t, "RAVEN_ANOMALY_STABILITY_STREAMS", 1)
	if streams > 8 {
		t.Fatalf("RAVEN_ANOMALY_STABILITY_STREAMS must be between 1 and 8, got %d", streams)
	}
	mapDownsample := anomalyStabilityPositiveEnv(t, "RAVEN_ANOMALY_STABILITY_MAP_DOWNSAMPLE", anomalyStabilityDefaultMapDown)
	if mapDownsample > 16 {
		t.Fatalf("RAVEN_ANOMALY_STABILITY_MAP_DOWNSAMPLE must be between 1 and 16, got %d", mapDownsample)
	}

	return anomalyStabilitySettings{
		variant:             variant,
		totalDuration:       duration,
		targetFPS:           targetFPS,
		streams:             streams,
		mapDownsample:       mapDownsample,
		maxRSSGrowthMIB:     anomalyStabilityMIBEnv(t, "RAVEN_ANOMALY_STABILITY_MAX_RSS_GROWTH_MIB", 256),
		maxPrivateGrowthMIB: anomalyStabilityMIBEnv(t, "RAVEN_ANOMALY_STABILITY_MAX_PRIVATE_GROWTH_MIB", 256),
		maxHeapGrowthMIB:    anomalyStabilityMIBEnv(t, "RAVEN_ANOMALY_STABILITY_MAX_HEAP_GROWTH_MIB", 128),
		maxGoroutineGrowth:  anomalyStabilityPositiveEnv(t, "RAVEN_ANOMALY_STABILITY_MAX_GOROUTINE_GROWTH", 2),
	}
}

func anomalyStabilityImages(cfg anomaly.Config) (normal, anomalous *image.RGBA) {
	normal = anomalySteadyStateImage(cfg)
	anomalous = anomalySteadyStateImage(cfg)
	bounds := anomalous.Bounds()
	minX := bounds.Min.X + bounds.Dx()/4
	maxX := bounds.Min.X + bounds.Dx()*3/4
	minY := bounds.Min.Y + bounds.Dy()/4
	maxY := bounds.Min.Y + bounds.Dy()*3/4
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			anomalous.SetRGBA(x, y, color.RGBA{R: 255, G: 16, B: 16, A: 255})
		}
	}
	return normal, anomalous
}

func anomalyStabilityImageForFrame(frameID int64, normal, anomalous image.Image) image.Image {
	if (frameID-1)/anomalyStabilityBlockLength%2 == 1 {
		return anomalous
	}
	return normal
}

func anomalyStabilityModelCfg(modelKey, variant, fixturePath string, fixtureCfg anomaly.Config, mapEnabled bool, downsample int) *config.ModelConfig {
	modelCfg := anomalySteadyStateModelConfig(
		modelKey,
		anomalySteadyStateModelType(variant),
		fixturePath,
		fixtureCfg,
	)
	if mapEnabled {
		enabled := true
		modelCfg.OutputAnomalyMap = &enabled
		modelCfg.MapDownsample = &downsample
	}
	return modelCfg
}

func anomalyStabilityManagerCfg(modelKey string, modelCfg *config.ModelConfig, fixtureCfg anomaly.Config) *config.Config {
	cfg := config.DefaultConfig()
	cfg.AI.DefaultModel = modelKey
	cfg.AI.Models = map[string]config.ModelConfig{modelKey: *modelCfg}
	cfg.AI.OnnxLibPath = fixtureCfg.OnnxRuntimeLibPath
	cfg.Runtime.Inference.NumWorkers = 1
	cfg.Runtime.Inference.MaxBatch = 1
	cfg.Runtime.Inference.QueueSize = 64
	cfg.Runtime.Inference.BatchTimeout = 1
	cfg.Runtime.Inference.PredictTimeout = 30000
	cfg.Runtime.Scheduling.MaxQueuePerChannel = 32
	cfg.Runtime.Scheduling.OutputQueueSize = 64
	cfg.Runtime.Batching.MaxBatch = 1
	cfg.Runtime.Batching.MaxPerChannel = 1
	cfg.Runtime.Batching.Timeout = 1
	cfg.Runtime.Batching.OutputSize = 64
	cfg.Runtime.Adaptive.Enabled = false
	return cfg
}

func anomalyStabilityNewManager(
	t *testing.T,
	modelKey string,
	fixtureCfg anomaly.Config,
	modelCfg *config.ModelConfig,
) *inference.Manager {
	t.Helper()
	managerCfg := anomalyStabilityManagerCfg(modelKey, modelCfg, fixtureCfg)
	if err := managerCfg.Validate(); err != nil {
		t.Fatalf("stability manager config validation error = %v", err)
	}

	manager, err := inference.NewManager(managerCfg)
	if err != nil {
		t.Fatalf("inference.NewManager() error = %v", err)
	}
	if err := manager.Start(); err != nil {
		manager.Stop()
		t.Fatalf("inference.Manager.Start() error = %v", err)
	}
	if err := manager.Warmup(); err != nil {
		manager.Stop()
		t.Fatalf("inference.Manager.Warmup() error = %v", err)
	}
	return manager
}

func reportStabilityPhaseMetrics(t *testing.T, phase string, samples *anomalyStabilitySamples, resources stabilityResourceSummary, duration time.Duration) {
	t.Helper()
	t.Logf("%s_resources baseline_rss_mib=%.2f final_rss_mib=%.2f peak_rss_mib=%.2f baseline_private_mib=%.2f final_private_mib=%.2f peak_private_mib=%.2f heap_baseline_mib=%.2f heap_final_mib=%.2f heap_peak_mib=%.2f process_cpu_seconds=%.2f goroutines_peak=%d",
		phase,
		float64(resources.baseline.workingSetBytes)/(1024*1024),
		float64(resources.final.workingSetBytes)/(1024*1024),
		float64(resources.peakRSSBytes)/(1024*1024),
		float64(resources.baseline.privateBytes)/(1024*1024),
		float64(resources.final.privateBytes)/(1024*1024),
		float64(resources.peakPrivateBytes)/(1024*1024),
		float64(resources.heapBaselineBytes)/(1024*1024),
		float64(resources.heapFinalBytes)/(1024*1024),
		float64(resources.heapPeakBytes)/(1024*1024),
		resources.final.cpuTotal.Seconds()-resources.baseline.cpuTotal.Seconds(),
		resources.goroutineMax,
	)

	t.Logf("%s_latency queue_wait_p50_ms=%.2f queue_wait_p95_ms=%.2f queue_wait_p99_ms=%.2f inference_p50_ms=%.2f inference_p95_ms=%.2f inference_p99_ms=%.2f frame_service_p50_ms=%.2f frame_service_p95_ms=%.2f frame_service_p99_ms=%.2f decision_p50_ms=%.2f decision_p95_ms=%.2f decision_p99_ms=%.2f detection_event_p50_ms=%.2f detection_event_p95_ms=%.2f detection_event_p99_ms=%.2f",
		phase,
		percentileMS(samples.queueWait, 0.50),
		percentileMS(samples.queueWait, 0.95),
		percentileMS(samples.queueWait, 0.99),
		percentileMS(samples.inference, 0.50),
		percentileMS(samples.inference, 0.95),
		percentileMS(samples.inference, 0.99),
		percentileMS(samples.frameService, 0.50),
		percentileMS(samples.frameService, 0.95),
		percentileMS(samples.frameService, 0.99),
		percentileMS(samples.decision, 0.50),
		percentileMS(samples.decision, 0.95),
		percentileMS(samples.decision, 0.99),
		percentileMS(samples.detectionEvent, 0.50),
		percentileMS(samples.detectionEvent, 0.95),
		percentileMS(samples.detectionEvent, 0.99),
	)
	t.Logf("%s_samples normal_frames=%d anomaly_frames=%d event_frames=%d normal_input_event_frames=%d min_score=%.4f max_score=%.4f wall_seconds=%.2f",
		phase,
		samples.normalFrames,
		samples.anomalyFrames,
		samples.eventFrames,
		samples.falseEventFrames,
		samples.minScore,
		samples.maxScore,
		duration.Seconds(),
	)
}

func anomalyStabilityRunPhase(
	t *testing.T,
	manager *inference.Manager,
	modelKey string,
	modelCfg *config.ModelConfig,
	normal, anomalous image.Image,
	streams int,
	targetFPS int,
	phaseDuration time.Duration,
	mapEnabled bool,
	requestCfg anomaly.Config,
) (*anomalyStabilitySamples, stabilityResourceSummary, error) {
	t.Helper()

	pipelines := make([]*TaskPipeline, 0, streams)
	pipelineIndexes := make(map[string]int, streams)
	for stream := 0; stream < streams; stream++ {
		channelID := fmt.Sprintf("stability-%02d", stream)
		manager.RegisterSchedulerChannel(channelID)
		pipelineIndexes[channelID] = stream
		pipelines = append(pipelines, anomalySteadyStatePipeline(channelID, modelKey, modelCfg))
	}
	defer func() {
		for _, taskPipeline := range pipelines {
			taskPipeline.Pipeline.Cleanup()
		}
	}()

	framesPerStream := int64(math.Ceil(phaseDuration.Seconds() * float64(targetFPS)))
	if framesPerStream < 1 {
		framesPerStream = 1
	}
	totalFrames := framesPerStream * int64(streams)
	submitInterval := time.Second / time.Duration(targetFPS)

	samples := anomalyStabilitySamples{minScore: math.MaxFloat32, maxScore: -math.MaxFloat32}
	failure := atomic.Pointer[anomalySteadyStateFailure]{}
	processed := atomic.Int64{}
	phaseDone := make(chan struct{})
	stop := make(chan struct{})
	stopOnce := sync.Once{}
	resultQueue := manager.GetResultQueue()
	if resultQueue == nil {
		return &samples, stabilityResourceSummary{}, fmt.Errorf("inference manager result queue is unavailable")
	}

	sampleInterval := phaseDuration / 20
	if sampleInterval > 5*time.Second {
		sampleInterval = 5 * time.Second
	}
	if sampleInterval < 100*time.Millisecond {
		sampleInterval = 100 * time.Millisecond
	}
	monitor, err := startStabilityResourceMonitor(sampleInterval)
	if err != nil {
		return &samples, stabilityResourceSummary{}, err
	}

	readerWG := sync.WaitGroup{}
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			select {
			case result, ok := <-resultQueue:
				if !ok {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
						err: fmt.Errorf("result queue closed after %d of %d results", processed.Load(), totalFrames),
					})
					close(phaseDone)
					return
				}

				index, ok := pipelineIndexes[result.ChannelID]
				if !ok {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
						err: fmt.Errorf("unexpected channel %q for frame %d", result.ChannelID, result.FrameID),
					})
					types.ReleaseInferenceResult(result)
					close(phaseDone)
					return
				}
				if result.ModelKey != modelKey {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
						err: fmt.Errorf("result model key %q, want %q", result.ModelKey, modelKey),
					})
				}
				if result.FrameID <= 0 || result.FrameID > framesPerStream {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
						err: fmt.Errorf("frame %d is outside stability phase range", result.FrameID),
					})
					types.ReleaseInferenceResult(result)
					close(phaseDone)
					return
				}

				pipelineResult := pipelines[index].Pipeline.HandleInferenceResult(
					result,
					nil,
					anomalyStabilityImageForFrame(result.FrameID, normal, anomalous),
				)
				if observeErr := samples.observe(result, pipelineResult, result.FrameID, mapEnabled); observeErr != nil {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{err: observeErr})
				}
				types.ReleaseInferenceResult(result)

				if failure.Load() != nil {
					close(phaseDone)
					return
				}
				if processed.Add(1) >= totalFrames {
					close(phaseDone)
					return
				}
			case <-stop:
				return
			}
		}
	}()

	submitWG := sync.WaitGroup{}
	submitFailure := make(chan struct{})
	submitWG.Add(streams)
	go func() {
		submitWG.Wait()
		if failure.Load() != nil {
			close(submitFailure)
		}
	}()
	for stream := 0; stream < streams; stream++ {
		go func(stream int) {
			defer submitWG.Done()
			channelID := fmt.Sprintf("stability-%02d", stream)
			nextSend := time.Now()
			for frame := int64(1); frame <= framesPerStream; frame++ {
				if delay := time.Until(nextSend); delay > 0 {
					time.Sleep(delay)
				}
				request := anomalySteadyStateRequest(
					requestCfg,
					anomalyStabilityImageForFrame(frame, normal, anomalous),
					modelKey,
					channelID,
					frame,
				)
				if err := manager.SubmitAnomalyTask(request); err != nil {
					failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
						err: fmt.Errorf("stream %d frame %d submit failed: %w", stream, frame, err),
					})
					return
				}
				nextSend = nextSend.Add(submitInterval)
			}
		}(stream)
	}

	timeout := time.NewTimer(phaseDuration + 2*time.Minute)
	select {
	case <-phaseDone:
	case <-submitFailure:
	case <-timeout.C:
		failure.CompareAndSwap(nil, &anomalySteadyStateFailure{
			err: fmt.Errorf("stability phase timed out after %s: processed=%d total=%d", phaseDuration, processed.Load(), totalFrames),
		})
	}
	timeout.Stop()
	stopOnce.Do(func() { close(stop) })
	readerWG.Wait()
	resources, resourceErr := monitor.finish()

	if failure.Load() != nil {
		return &samples, resources, failure.Load().err
	}
	if resourceErr != nil {
		return &samples, resources, fmt.Errorf("read final stability resources: %w", resourceErr)
	}
	if got := processed.Load(); got != totalFrames {
		return &samples, resources, fmt.Errorf("processed results = %d, want %d", got, totalFrames)
	}
	return &samples, resources, nil
}

func anomalyStabilityCheckGrowth(
	t *testing.T,
	phase string,
	resources stabilityResourceSummary,
	settings anomalyStabilitySettings,
) {
	t.Helper()
	rssGrowth := int64(resources.final.workingSetBytes) - int64(resources.baseline.workingSetBytes)
	privateGrowth := int64(resources.final.privateBytes) - int64(resources.baseline.privateBytes)
	rssGrowthMIB := float64(rssGrowth) / (1024 * 1024)
	privateGrowthMIB := float64(privateGrowth) / (1024 * 1024)
	goroutineGrowth := resources.goroutineFinal - resources.goroutineBaseline

	heapGrowth := int64(resources.heapFinalBytes) - int64(resources.heapBaselineBytes)
	heapGrowthMIB := float64(heapGrowth) / (1024 * 1024)
	t.Logf("%s_growth rss_mib=%.2f private_mib=%.2f heap_mib=%.2f heap_peak_mib=%.2f goroutines=%d",
		phase, rssGrowthMIB, privateGrowthMIB, heapGrowthMIB,
		float64(resources.heapPeakBytes)/(1024*1024), goroutineGrowth,
	)

	if rssGrowthMIB > settings.maxRSSGrowthMIB {
		t.Fatalf("%s RSS growth %.1f MiB exceeds local smoke limit %.1f MiB", phase, rssGrowthMIB, settings.maxRSSGrowthMIB)
	}
	if privateGrowthMIB > settings.maxPrivateGrowthMIB {
		t.Fatalf("%s private memory growth %.1f MiB exceeds local smoke limit %.1f MiB", phase, privateGrowthMIB, settings.maxPrivateGrowthMIB)
	}
	if heapGrowthMIB > settings.maxHeapGrowthMIB {
		t.Fatalf("%s Go heap growth %.1f MiB exceeds local smoke limit %.1f MiB", phase, heapGrowthMIB, settings.maxHeapGrowthMIB)
	}
	if goroutineGrowth > settings.maxGoroutineGrowth {
		t.Fatalf("%s goroutine growth %d exceeds local smoke limit %d", phase, goroutineGrowth, settings.maxGoroutineGrowth)
	}
}

func TestAnomalyLongStabilityMinimumSmoke(t *testing.T) {
	report := anomalyStabilityReport{
		SchemaVersion: "raven-anomaly-minimum-smoke-report-v1",
		StartedAt:     time.Now(),
		EvidenceScope: "Windows local synthetic inference stability; not model quality, RTSP E2E, M4.5 or cross-device SLA",
	}
	reportPath := os.Getenv("RAVEN_ANOMALY_STABILITY_REPORT")
	if reportPath != "" {
		t.Cleanup(func() {
			finalizeAnomalyStabilityReport(&report, t.Failed())
			if report.Status == "" {
				report.Status = "failed"
			}
			report.FinishedAt = time.Now()
			if err := writeAnomalyStabilityReport(reportPath, report); err != nil {
				t.Errorf("write anomaly stability report: %v", err)
			}
		})
	}
	if testing.Short() {
		t.Skip("anomaly 8h stability minimum smoke is skipped in -short mode")
	}
	if os.Getenv("RAVEN_ANOMALY_STABILITY_ENABLED") != "1" {
		t.Skip("set RAVEN_ANOMALY_STABILITY_ENABLED=1 to run anomaly long-stability smoke")
	}
	if _, err := readStabilityProcessStats(); err != nil {
		t.Skipf("stability process sampler unavailable: %v", err)
	}

	settings := anomalyStabilitySettingsFromEnv(t)
	report.Variant = settings.variant
	report.DurationMS = int64(settings.totalDuration / time.Millisecond)
	report.TargetFPS = settings.targetFPS
	report.Streams = settings.streams
	report.MapDownsample = settings.mapDownsample
	report.Thresholds = anomalyStabilityReportSettings{
		MaxRSSGrowthMIB:     settings.maxRSSGrowthMIB,
		MaxPrivateGrowthMIB: settings.maxPrivateGrowthMIB,
		MaxHeapGrowthMIB:    settings.maxHeapGrowthMIB,
		MaxGoroutineGrowth:  settings.maxGoroutineGrowth,
	}
	report.setMinimumSmoke()
	phaseDuration := settings.totalDuration / 2
	fixturePath := anomalySteadyStateFixturePath(settings.variant)
	fixtureCfg := anomalySteadyStateConfig(t, settings.variant)
	report.ModelVersion = fixtureCfg.ModelVersion
	report.ModelSpec = fixtureCfg.ModelSpec
	report.ThresholdVersion = fixtureCfg.ThresholdVersion
	modelKey := "anomaly-stability"
	modelCfgOff := anomalyStabilityModelCfg(modelKey, settings.variant, fixturePath, fixtureCfg, false, settings.mapDownsample)
	modelCfgOn := anomalyStabilityModelCfg(modelKey, settings.variant, fixturePath, fixtureCfg, true, settings.mapDownsample)
	normal, anomalous := anomalyStabilityImages(fixtureCfg)
	baselineGoroutines := runtime.NumGoroutine()

	managerOff := anomalyStabilityNewManager(t, modelKey, fixtureCfg, modelCfgOff)
	samplesOff, resourcesOff, err := anomalyStabilityRunPhase(
		t,
		managerOff,
		modelKey,
		modelCfgOff,
		normal,
		anomalous,
		settings.streams,
		settings.targetFPS,
		phaseDuration,
		false,
		fixtureCfg,
	)
	managerOff.Stop()
	if err != nil {
		report.Error = err.Error()
		t.Fatalf("map-off stability phase failed: %v", err)
	}
	reportStabilityPhaseMetrics(t, "map_off", samplesOff, resourcesOff, phaseDuration)
	report.Phases = map[string]*anomalyStabilityReportPhase{}
	report.Phases["map_off"] = newAnomalyStabilityReportPhase(samplesOff, resourcesOff, phaseDuration)
	anomalyStabilityCheckGrowth(t, "map_off", resourcesOff, settings)

	managerOn := anomalyStabilityNewManager(t, modelKey, fixtureCfg, modelCfgOn)
	samplesOn, resourcesOn, err := anomalyStabilityRunPhase(
		t,
		managerOn,
		modelKey,
		modelCfgOn,
		normal,
		anomalous,
		settings.streams,
		settings.targetFPS,
		phaseDuration,
		true,
		fixtureCfg,
	)
	managerOn.Stop()
	if err != nil {
		report.Error = err.Error()
		t.Fatalf("map-on stability phase failed: %v", err)
	}
	reportStabilityPhaseMetrics(t, "map_on", samplesOn, resourcesOn, phaseDuration)
	report.Phases["map_on"] = newAnomalyStabilityReportPhase(samplesOn, resourcesOn, phaseDuration)
	anomalyStabilityCheckGrowth(t, "map_on", resourcesOn, settings)

	rssDelta := float64(int64(resourcesOn.final.workingSetBytes)-int64(resourcesOff.final.workingSetBytes)) / (1024 * 1024)
	privateDelta := float64(int64(resourcesOn.final.privateBytes)-int64(resourcesOff.final.privateBytes)) / (1024 * 1024)
	t.Logf("map_on_vs_off_resources rss_mib=%.2f private_mib=%.2f", rssDelta, privateDelta)

	finalGoroutines := runtime.NumGoroutine()
	t.Logf("final_resources goroutine_growth=%d", finalGoroutines-baselineGoroutines)
	report.FinalGoroutineGrowth = finalGoroutines - baselineGoroutines
	if finalGoroutines-baselineGoroutines > settings.maxGoroutineGrowth {
		t.Fatalf("final goroutine growth %d exceeds local smoke limit %d", finalGoroutines-baselineGoroutines, settings.maxGoroutineGrowth)
	}

	t.Logf(
		"anomaly stability smoke: variant=%s duration=%s fps=%d streams=%d map_downsample=%d normal=%d anomaly=%d",
		settings.variant,
		settings.totalDuration,
		settings.targetFPS,
		settings.streams,
		settings.mapDownsample,
		samplesOff.normalFrames+samplesOn.normalFrames,
		samplesOff.anomalyFrames+samplesOn.anomalyFrames,
	)
}
