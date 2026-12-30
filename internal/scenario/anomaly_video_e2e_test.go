package scenario

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/DavidSche/raven-go/internal/inference/models"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/types"
)

func anomalyVideoE2ERoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Skip("cannot resolve anomaly video E2E repository root")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(thisFile))))
}

func copyVideoFrameToRGBA(t *testing.T, source *ffmpeg.RGBImage) *image.RGBA {
	t.Helper()
	bounds := source.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	destination := image.NewRGBA(bounds)

	sourceStride := source.Stride
	destinationStride := destination.Stride
	for y := 0; y < height; y++ {
		sourceRow := source.Pix[y*sourceStride : (y+1)*sourceStride]
		destinationRow := destination.Pix[y*destinationStride : (y+1)*destinationStride]
		for x := 0; x < width; x++ {
			sourceOffset := x * 3
			destinationOffset := x * 4
			destinationRow[destinationOffset] = sourceRow[sourceOffset]
			destinationRow[destinationOffset+1] = sourceRow[sourceOffset+1]
			destinationRow[destinationOffset+2] = sourceRow[sourceOffset+2]
			destinationRow[destinationOffset+3] = 255
		}
	}
	return destination
}

func anomalyVideoRuntimeConfig() config.RuntimeConfig {
	return config.RuntimeConfig{
		Inference: config.InferenceConfig{Mode: "local", NumWorkers: 1, MaxBatch: 1, QueueSize: 4, BatchTimeout: 5, PredictTimeout: 30000},
		Scheduling: config.SchedulingConfig{
			MaxQueuePerChannel: 4,
			OutputQueueSize:    4,
			Strategy:           "round_robin",
			Weights:            map[string]int{},
		},
		Batching: config.BatchingConfig{MaxBatch: 1, MaxPerChannel: 1, Timeout: 5, OutputSize: 4, MaxFrameGap: 100, MaxWaitPerChannel: 5},
		LoadControl: config.LoadControlConfig{
			GlobalMaxFPS:         2,
			GlobalDropRatio:      0.1,
			MaxFPSPerChannel:     map[string]float64{},
			OverlayMaxAge:        1000,
			BacklogThresholdHigh: 100,
			BacklogThresholdLow:  1,
			LatencyThresholdHigh: 30000,
			LatencyThresholdLow:  100,
		},
		Adaptive: config.AdaptiveConfig{Enabled: false},
	}
}

func stopAnomalyVideoE2E(tp *TaskPipeline, stopManager func(), decoder *ffmpeg.Decoder) {
	tp.StopFrameLoop()
	stopManager()
	_ = decoder.Stop()
}

func receiveAnomalyVideoE2EResult(resultQueue <-chan *types.InferenceResult, timeout time.Duration) *types.InferenceResult {
	select {
	case result := <-resultQueue:
		return result
	case <-time.After(timeout):
		return nil
	}
}

func waitForAnomalyVideoE2ECount(counter *atomic.Int64, target int64, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if counter.Load() >= target {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return counter.Load() >= target
}

func newAnomalyVideoE2EConfig(modelKey string, model *config.ModelConfig) *config.Config {
	cfg := minimalPipelineCfg()
	cfg.AI.Models = map[string]config.ModelConfig{modelKey: *model}
	cfg.Rules = config.RulesConfig{
		Enabled: true,
		Types: map[string]config.RuleTypeConfig{
			"anomaly_score": {
				Label:    "anomaly score",
				Event:    "anomaly",
				Priority: "high",
				DefaultParams: map[string]any{
					"consecutive_frames":     2,
					"alert_cooldown_seconds": 1,
				},
			},
		},
	}
	cfg.Pipeline.Stages = []config.StageConfig{{Name: "rule_engine", Enabled: true}}
	return cfg
}

func TestAnomalyVideoFileToONNXToPipelineE2E(t *testing.T) {
	pipeline.RegisterBuiltins()

	repositoryRoot := anomalyVideoE2ERoot(t)
	for _, fixture := range []struct {
		modelType string
		directory string
	}{
		{modelType: "padim", directory: "padim-r18"},
		{modelType: "patchcore", directory: "patchcore-r18-pcm25-v3"},
	} {
		t.Run(fixture.modelType, func(t *testing.T) {
			runAnomalyVideoFileToONNXToPipelineE2E(
				t,
				fixture.modelType,
				filepath.Join(repositoryRoot, "raven-onnxruntime", "fixtures", "anomaly", fixture.directory),
			)
		})
	}
}

func runAnomalyVideoFileToONNXToPipelineE2E(t *testing.T, modelType string, fixturePath string) {
	repositoryRoot := anomalyVideoE2ERoot(t)
	videoPath := filepath.Join(repositoryRoot, "raven-go", "scripts", "demo", ".demo-media", "demo-traffic.mp4")
	onnxLibPath := filepath.Join(repositoryRoot, "raven-go", "lib", "onnxruntime.dll")

	for label, path := range map[string]string{"anomaly fixture": fixturePath, "test video": videoPath, "onnx runtime": onnxLibPath} {
		if _, err := os.Stat(path); err != nil {
			t.Skipf("%s unavailable: %v", label, err)
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}

	fixtureCfg, err := anomaly.LoadConfig(fixturePath)
	if err != nil {
		t.Fatalf("anomaly.LoadConfig(%s) error = %v", fixturePath, err)
	}

	const frameCount = 3
	modelKey := modelType + "-r18-video-e2e"
	model := &config.ModelConfig{
		Type:       modelType,
		ModelPath:  fixturePath,
		Task:       "anomaly",
		NumThreads: 1,
		AnomalyContext: &config.AnomalyContextConfig{
			DeploymentBindingID: "video-file-e2e",
			CameraID:            fixtureCfg.CalibrationContext.CameraID,
			StreamID:            "video-file-stream-1",
			ROIPolicyHash:       fixtureCfg.CalibrationContext.ROIPolicyHash,
			ROIPolicyVersion:    fixtureCfg.CalibrationContext.ROIPolicyVersion,
			LightingProfile:     fixtureCfg.CalibrationContext.LightingProfile,
			Environment:         fixtureCfg.CalibrationContext.Environment,
		},
	}

	cfg := newAnomalyVideoE2EConfig(modelKey, model)
	cfg.AI.OnnxLibPath = onnxLibPath
	cfg.AI.DefaultModel = modelKey
	cfg.Runtime = anomalyVideoRuntimeConfig()

	mgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("inference.NewManager() error = %v", err)
	}

	var callbackCount atomic.Int64
	var callbackMu sync.Mutex
	callbackFrameIDs := make([]int64, 0, frameCount)
	mgr.RegisterChannelCallbackWithID("video-file-e2e", "video_file_e2e_contract", func(result *types.InferenceResult) {
		if result == nil {
			return
		}
		callbackMu.Lock()
		callbackFrameIDs = append(callbackFrameIDs, result.FrameID)
		callbackMu.Unlock()
		callbackCount.Add(1)
	}, modelKey)

	resultQueue := mgr.GetResultQueue()
	if resultQueue == nil {
		t.Fatal("inference manager did not expose an anomaly result queue")
	}

	if err := mgr.Start(); err != nil {
		t.Fatalf("inference manager Start() error = %v", err)
	}
	stopped := false
	stopManagerOnce := func() {
		if !stopped {
			mgr.Stop()
			stopped = true
		}
	}
	t.Cleanup(stopManagerOnce)

	tp := NewTaskPipeline("anomaly", "video-file-e2e", modelKey, cfg)
	tp.StartFrameLoop(mgr, nil)

	decoderCfg := ffmpeg.DefaultDecoderConfig()
	decoderCfg.Width = fixtureCfg.CalibrationContext.DecodedResolution.X
	decoderCfg.Height = fixtureCfg.CalibrationContext.DecodedResolution.Y
	decoderCfg.FPS = 2
	decoder := ffmpeg.NewDecoder(videoPath, decoderCfg)
	if err := decoder.Start(); err != nil {
		t.Fatalf("ffmpeg decoder Start() error = %v", err)
	}

	pipelineResults := make([]*core.PipelineResult, 0, frameCount)
	for frameIndex := 1; frameIndex <= frameCount; frameIndex++ {
		frameReceived := clock.Now()
		rawData, rawImage, err := decoder.ReadFrame()
		decodedAt := clock.Now()
		if err != nil {
			t.Fatalf("ffmpeg ReadFrame() frame %d error = %v (stderr: %s)", frameIndex, err, decoder.GetStderr())
		}
		sourceImage, ok := rawImage.(*ffmpeg.RGBImage)
		if !ok {
			decoder.ReturnFrameBuffer(rawData)
			t.Fatalf("frame %d image type = %T, want *ffmpeg.RGBImage", frameIndex, rawImage)
		}

		frameImage := copyVideoFrameToRGBA(t, sourceImage)
		decoder.ReturnFrameBuffer(rawData)

		frame := channel.NewFrame(nil, frameImage, int64(frameIndex), fixtureCfg.CalibrationContext.CaptureResolution.X, fixtureCfg.CalibrationContext.CaptureResolution.Y)
		frame.Timestamp = time.Now()
		frame.FrameCaptureTime = frame.Timestamp.Add(-10 * time.Millisecond)
		frame.StreamPTS = time.Duration(frameIndex) * 500 * time.Millisecond
		frame.FrameReceivedMonotonicNS = frameReceived
		frame.DecodeMonotonicNS = decodedAt
		tp.frameCh.Put(channel.NewFrameRef(frame, nil))

		if !waitForAnomalyVideoE2ECount(&callbackCount, int64(frameIndex), 60*time.Second) {
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("timed out waiting for frame %d inference callback", frameIndex)
		}

		result := receiveAnomalyVideoE2EResult(resultQueue, 5*time.Second)
		if result == nil {
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("did not receive frame %d result from inference result queue", frameIndex)
		}
		if result.Error != nil {
			inferenceError := result.Error
			frameID := result.FrameID
			types.ReleaseInferenceResult(result)
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("frame %d inference failed: %v", frameID, inferenceError)
		}
		if result.TaskType != "anomaly" || result.Anomaly == nil {
			taskType := result.TaskType
			frameID := result.FrameID
			hasAnomaly := result.Anomaly != nil
			types.ReleaseInferenceResult(result)
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("frame %d result contract invalid: taskType=%q anomaly=%t", frameID, taskType, hasAnomaly)
		}

		anomalySummary := *result.Anomaly
		anomalySummary.AnomalyMap = nil
		pipeResult := tp.Pipeline.HandleInferenceResult(result, nil, frameImage)
		if pipeResult == nil {
			types.ReleaseInferenceResult(result)
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("pipeline returned nil result for frame %d", result.FrameID)
		}

		pipeFrameID := pipeResult.FrameID()
		var eventTypes []string
		pipeResult.ForEachEvent(func(event *events.Event) {
			eventTypes = append(eventTypes, string(event.Type))
		})
		hasPipelineErrors := pipeResult.HasErrors()
		types.ReleaseInferenceResult(result)
		pipelineResults = append(pipelineResults, pipeResult)

		if pipeFrameID != int64(frameIndex) {
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("pipeline frame id = %d, want %d", pipeFrameID, frameIndex)
		}
		if anomalySummary.Timeline.FrameID != int64(frameIndex) ||
			anomalySummary.Timeline.FrameReceivedMonotonicNS == 0 ||
			anomalySummary.Timeline.DecodeMonotonicNS == 0 ||
			anomalySummary.Timeline.EnqueueMonotonicNS == 0 ||
			anomalySummary.Timeline.InferenceStartMonotonicNS == 0 ||
			anomalySummary.Timeline.InferenceEndMonotonicNS == 0 ||
			anomalySummary.Timeline.DecisionMonotonicNS == 0 {
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("frame %d anomaly timeline incomplete: %+v", frameIndex, anomalySummary.Timeline)
		}
		if hasPipelineErrors {
			stopAnomalyVideoE2E(tp, stopManagerOnce, decoder)
			t.Fatalf("pipeline reported errors for frame %d: %v", frameIndex, eventTypes)
		}
	}

	tp.StopFrameLoop()
	stopManagerOnce()
	if err := decoder.Stop(); err != nil {
		t.Fatalf("ffmpeg decoder Stop() error = %v", err)
	}

	if got := callbackCount.Load(); got != frameCount {
		t.Fatalf("inference callback count = %d, want %d", got, frameCount)
	}
	callbackMu.Lock()
	gotCallbackFrameIDs := append([]int64(nil), callbackFrameIDs...)
	callbackMu.Unlock()
	for frameIndex, frameID := range gotCallbackFrameIDs {
		if frameID != int64(frameIndex+1) {
			t.Fatalf("callback frame order = %v, want sequential IDs", gotCallbackFrameIDs)
		}
	}
	if len(pipelineResults) != frameCount {
		t.Fatalf("pipeline result count = %d, want %d", len(pipelineResults), frameCount)
	}
	for _, pipeResult := range pipelineResults {
		if pipeResult == nil || pipeResult.ChannelID() != "video-file-e2e" || pipeResult.FrameID() <= 0 {
			t.Fatalf("unexpected pipeline result identity: %+v", pipeResult)
		}
	}
}
