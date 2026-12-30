package scenario

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

// TestAnomalyRTSPToONNXToPipelineE2E is an opt-in production-path harness.
// Set RAVEN_ANOMALY_RTSP_E2E_URL to an already-running, permission-controlled
// RTSP endpoint, or set RAVEN_ANOMALY_RTSP_E2E_ENABLED=1 together with
// RAVEN_RTSP_SOURCE. The harness never starts automatically in CI and never
// writes credentials to logs or assertions.
func TestAnomalyRTSPToONNXToPipelineE2E(t *testing.T) {
	pipeline.RegisterBuiltins()

	source := os.Getenv("RAVEN_ANOMALY_RTSP_E2E_URL")
	if source == "" && os.Getenv("RAVEN_ANOMALY_RTSP_E2E_ENABLED") == "1" {
		source = os.Getenv("RAVEN_RTSP_SOURCE")
	}
	if source == "" {
		t.Skip("RTSP E2E disabled: set RAVEN_ANOMALY_RTSP_E2E_URL to enable")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("ffmpeg unavailable: %v", err)
	}

	repositoryRoot := anomalyVideoE2ERoot(t)
	fixturePath := filepath.Join(repositoryRoot, "raven-onnxruntime", "fixtures", "anomaly", "padim-r18")
	onnxLibPath := filepath.Join(repositoryRoot, "raven-go", "lib", "onnxruntime.dll")
	for label, path := range map[string]string{"anomaly fixture": fixturePath, "onnx runtime": onnxLibPath} {
		if _, err := os.Stat(path); err != nil {
			t.Skipf("%s unavailable: %v", label, err)
		}
	}

	fixtureCfg, err := anomaly.LoadConfig(fixturePath)
	if err != nil {
		t.Fatalf("anomaly.LoadConfig(%s) error = %v", fixturePath, err)
	}

	captureWidth := envInt(t, "RAVEN_ANOMALY_RTSP_E2E_CAPTURE_WIDTH", fixtureCfg.CalibrationContext.CaptureResolution.X)
	captureHeight := envInt(t, "RAVEN_ANOMALY_RTSP_E2E_CAPTURE_HEIGHT", fixtureCfg.CalibrationContext.CaptureResolution.Y)
	targetFPS := envInt(t, "RAVEN_ANOMALY_RTSP_E2E_TARGET_FPS", 2)

	modelKey := "padim-r18-rtsp-e2e"
	model := &config.ModelConfig{
		Type:       "padim",
		ModelPath:  fixturePath,
		Task:       "anomaly",
		NumThreads: 1,
		AnomalyContext: &config.AnomalyContextConfig{
			DeploymentBindingID: "rtsp-e2e",
			CameraID:            fixtureCfg.CalibrationContext.CameraID,
			StreamID:            "rtsp-e2e-stream-1",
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

	const frameCount = 2
	var callbackCount atomic.Int64
	var callbackMu sync.Mutex
	callbackFrameIDs := make([]int64, 0, frameCount)
	mgr.RegisterChannelCallbackWithID("rtsp-e2e", "rtsp_e2e_contract", func(result *types.InferenceResult) {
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
	managerStopped := false
	stopManagerOnce := func() {
		if !managerStopped {
			mgr.Stop()
			managerStopped = true
		}
	}
	t.Cleanup(stopManagerOnce)

	tp := NewTaskPipeline("anomaly", "rtsp-e2e", modelKey, cfg)
	tp.StartFrameLoop(mgr, nil)

	channelCfg := &channel.ChannelConfig{
		FrameQueueSize:        2,
		TargetFPS:             float64(targetFPS),
		SourceFPS:             float64(targetFPS),
		ReadWidth:             fixtureCfg.InputSize.X,
		ReadHeight:            fixtureCfg.InputSize.Y,
		CaptureWidth:          captureWidth,
		CaptureHeight:         captureHeight,
		RTSPTransport:         "tcp",
		MaxRetries:            0,
		AdaptiveDrop:          false,
		ReconnectBaseDelay:    100 * time.Millisecond,
		ReconnectMaxDelay:     500 * time.Millisecond,
		ReadFrameTimeout:      10 * time.Second,
		DecoderStartRetries:   1,
		DecoderStartDelay:     200 * time.Millisecond,
		ValidateTimeout:       20 * time.Second,
		HealthCheckInterval:   5 * time.Second,
		HealthDegradedSec:     10,
		HealthDisconnectedSec: 30,
		StopTimeout:           20 * time.Second,
		ReconnectStopTimeout:  5 * time.Second,
	}
	ch := channel.NewChannel("rtsp-e2e", source, channelCfg)
	frameSub := ch.Subscribe()
	if err := ch.Start(); err != nil {
		t.Fatalf("production Channel.Start() error = %v", err)
	}

	type observedFrame struct {
		image       image.Image
		id          int64
		captureSize [2]int
		decodedSize [2]int
	}
	observed := make([]observedFrame, 0, frameCount)

	produceFrames := func() bool {
		deadline := time.Now().Add(90 * time.Second)
		for len(observed) < frameCount {
			select {
			case _, ok := <-frameSub.Notify():
				if !ok {
					return false
				}
				fr := frameSub.Get()
				if fr == nil {
					continue
				}
				frame := fr.GetFrame()
				if frame == nil || frame.Image == nil {
					fr.Release()
					continue
				}

				bounds := frame.Image.Bounds().Size()
				observed = append(observed, observedFrame{
					image:       frame.Image,
					id:          frame.ID,
					captureSize: [2]int{frame.CaptureWidth, frame.CaptureHeight},
					decodedSize: [2]int{bounds.X, bounds.Y},
				})
				tp.frameCh.Put(channel.NewFrameRef(frame, nil))
				fr.Release()

				if len(observed) >= frameCount {
					return true
				}
			case <-time.After(time.Until(deadline)):
				return false
			}
		}
		return true
	}

	stopEverything := func() {
		ch.Stop()
		tp.StopFrameLoop()
		stopManagerOnce()
	}

	if !produceFrames() {
		stopEverything()
		t.Fatalf("timed out receiving %d production RTSP frames; observed=%d", frameCount, len(observed))
	}

	if !waitForAnomalyVideoE2ECount(&callbackCount, frameCount, 90*time.Second) {
		stopEverything()
		callbackMu.Lock()
		ids := append([]int64(nil), callbackFrameIDs...)
		callbackMu.Unlock()
		t.Fatalf("timed out waiting for %d inference callbacks; received=%d ids=%v", frameCount, callbackCount.Load(), ids)
	}

	pipelineResults := make([]*core.PipelineResult, 0, frameCount)
	for index := 0; index < frameCount; index++ {
		result := receiveAnomalyVideoE2EResult(resultQueue, 10*time.Second)
		if result == nil {
			stopEverything()
			t.Fatalf("did not receive RTSP result %d", index+1)
		}
		if result.Error != nil {
			inferenceError := result.Error
			frameID := result.FrameID
			types.ReleaseInferenceResult(result)
			stopEverything()
			t.Fatalf("RTSP frame %d inference failed: %v", frameID, inferenceError)
		}
		if result.TaskType != "anomaly" || result.Anomaly == nil {
			taskType := result.TaskType
			hasAnomaly := result.Anomaly != nil
			types.ReleaseInferenceResult(result)
			stopEverything()
			t.Fatalf("RTSP result contract invalid: taskType=%q anomaly=%t", taskType, hasAnomaly)
		}

		anomalySummary := *result.Anomaly
		anomalySummary.AnomalyMap = nil
		pipeResult := tp.Pipeline.HandleInferenceResult(result, nil, observed[index].image)
		if pipeResult == nil {
			types.ReleaseInferenceResult(result)
			stopEverything()
			t.Fatalf("pipeline returned nil result for RTSP frame %d", result.FrameID)
		}
		var eventTypes []string
		pipeResult.ForEachEvent(func(event *events.Event) {
			eventTypes = append(eventTypes, string(event.Type))
		})
		hasPipelineErrors := pipeResult.HasErrors()
		types.ReleaseInferenceResult(result)
		pipelineResults = append(pipelineResults, pipeResult)

		if anomalySummary.Timeline.FrameID <= 0 ||
			anomalySummary.Timeline.FrameReceivedMonotonicNS == 0 ||
			anomalySummary.Timeline.DecodeMonotonicNS == 0 ||
			anomalySummary.Timeline.EnqueueMonotonicNS == 0 ||
			anomalySummary.Timeline.InferenceStartMonotonicNS == 0 ||
			anomalySummary.Timeline.InferenceEndMonotonicNS == 0 ||
			anomalySummary.Timeline.DecisionMonotonicNS == 0 {
			stopEverything()
			t.Fatalf("RTSP frame %d anomaly timeline incomplete: %+v", anomalySummary.Timeline.FrameID, anomalySummary.Timeline)
		}
		if hasPipelineErrors {
			stopEverything()
			t.Fatalf("pipeline reported errors for RTSP frame %d: %v", anomalySummary.Timeline.FrameID, eventTypes)
		}
	}

	stopEverything()

	if len(observed) != frameCount {
		t.Fatalf("observed production frame count = %d, want %d", len(observed), frameCount)
	}
	for index, frame := range observed {
		if frame.id <= 0 {
			t.Fatalf("production frame %d has invalid ID %d", index, frame.id)
		}
		if frame.captureSize != [2]int{captureWidth, captureHeight} {
			t.Fatalf("production frame %d capture resolution = %v, want %v", index, frame.captureSize, [2]int{captureWidth, captureHeight})
		}
		if frame.decodedSize != [2]int{fixtureCfg.InputSize.X, fixtureCfg.InputSize.Y} {
			t.Fatalf("production frame %d decoded resolution = %v, want %v", index, frame.decodedSize, [2]int{fixtureCfg.InputSize.X, fixtureCfg.InputSize.Y})
		}
	}
	if callbackCount.Load() != frameCount {
		t.Fatalf("inference callback count = %d, want %d", callbackCount.Load(), frameCount)
	}
	callbackMu.Lock()
	ids := append([]int64(nil), callbackFrameIDs...)
	callbackMu.Unlock()
	for index, frameID := range ids {
		if frameID <= 0 {
			t.Fatalf("callback frame %d has invalid ID %d", index, frameID)
		}
		if frameID != observed[index].id {
			t.Fatalf("callback %d frame ID = %d, want production frame ID %d", index, frameID, observed[index].id)
		}
	}
	if len(pipelineResults) != frameCount {
		t.Fatalf("pipeline result count = %d, want %d", len(pipelineResults), frameCount)
	}
	for index, pipeResult := range pipelineResults {
		if pipeResult == nil || pipeResult.ChannelID() != "rtsp-e2e" || pipeResult.FrameID() <= 0 {
			t.Fatalf("unexpected pipeline result %d: %+v", index, pipeResult)
		}
	}
}

func envInt(t *testing.T, name string, fallback int) int {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		t.Fatalf("%s=%q is not a positive integer", name, value)
	}
	return parsed
}
