package inference

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type fakeAnomalyPredictor struct {
	result *anomaly.AnomalyResult
	err    error

	gotImage image.Image
	gotCtx   anomaly.AnomalyRuntimeContext
	calls    int
	destroy  int
}

func (f *fakeAnomalyPredictor) PredictAnomaly(img image.Image, ctx anomaly.AnomalyRuntimeContext) (*anomaly.AnomalyResult, error) {
	f.calls++
	f.gotImage = img
	f.gotCtx = ctx
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func (f *fakeAnomalyPredictor) Destroy() { f.destroy++ }

func anomalyTestConfig() anomaly.Config {
	return anomaly.Config{
		ModelSpec:             "model-artifact-sha256",
		ScoreThreshold:        0.25,
		ScoreSemantics:        anomaly.ScoreSemanticsMapMax,
		ThresholdVersion:      "threshold-v1",
		RegionPolicyVersion:   "region-v1",
		DecisionPolicyVersion: "decision-v1",
		CalibrationContext: anomaly.CalibrationContextConfig{
			CameraID:          "camera-cal",
			CaptureResolution: image.Point{X: 1280, Y: 720},
			DecodedResolution: image.Point{X: 256, Y: 256},
			ROIPolicyHash:     "full-frame-hash",
			ROIPolicyVersion:  "rect-v1",
		},
		ContextPolicy: anomaly.AnomalyContextPolicy{
			CameraID: anomaly.ContextGateHard,
		},
	}
}

func TestAnomalyAdapter_RejectsDirectPredict(t *testing.T) {
	fake := &fakeAnomalyPredictor{}
	engine := NewAnomalyPredictorAdapter(fake, anomalyTestConfig())

	if got := engine.MaxBatchSupport(); got != 1 {
		t.Fatalf("MaxBatchSupport() = %d, want 1", got)
	}
	_, err := engine.Predict(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	if !errors.Is(err, types.ErrAnomalyDirectPredictUnsupported) {
		t.Fatalf("Predict error = %v, want ErrAnomalyDirectPredictUnsupported", err)
	}
	if fake.calls != 0 {
		t.Fatalf("direct predict called model %d time(s), want 0", fake.calls)
	}
}

func TestAnomalyAdapter_ManagerDetectIsBlocked(t *testing.T) {
	fake := &fakeAnomalyPredictor{}
	engine := NewAnomalyPredictorAdapter(fake, anomalyTestConfig())
	worker := NewWorker(engine, DefaultWorkerConfig())
	manager := &Manager{
		workerPools:  map[string]*WorkerPool{"anomaly": {workers: []*Worker{worker}}},
		defaultModel: "anomaly",
		config: &config.Config{AI: config.AIConfig{Models: map[string]config.ModelConfig{
			"anomaly": {Task: "anomaly"},
		}}},
		log: logger.With(),
	}

	_, err := manager.Detect(context.Background(), image.NewRGBA(image.Rect(0, 0, 4, 4)), "anomaly")
	if !errors.Is(err, types.ErrAnomalyDirectPredictUnsupported) {
		t.Fatalf("Manager.Detect error = %v, want ErrAnomalyDirectPredictUnsupported", err)
	}
	if fake.calls != 0 {
		t.Fatalf("Manager.Detect called model %d time(s), want 0", fake.calls)
	}
}

func TestAnomalyAdapter_TaskPredictionProjection(t *testing.T) {
	fake := &fakeAnomalyPredictor{result: &anomaly.AnomalyResult{
		Score:                 0.75,
		ScoreSemantics:        anomaly.ScoreSemanticsMapMax,
		IsAnomalous:           true,
		ThresholdVersion:      "threshold-v1",
		RegionPolicyVersion:   "region-v1",
		DecisionPolicyVersion: "decision-v1",
		MapWidth:              8,
		MapHeight:             4,
		MapSourceWidth:        64,
		MapSourceHeight:       64,
		MapDownsample:         8,
		AnomalyMap:            []float32{0.1, 0.9},
		Regions: []anomaly.Region{
			{
				PeakScore: 0.04,
				Box:       image.Rect(1, 2, 11, 12),
				MeanScore: 0.03,
				Area:      100,
				Coverage:  0.2,
			},
		},
	}}
	engine := NewAnomalyPredictorAdapter(fake, anomalyTestConfig())
	task := &types.InferenceTask{
		ChannelID:                       "camera-1",
		FrameID:                         42,
		TaskType:                        "anomaly",
		Image:                           image.NewRGBA(image.Rect(0, 0, 256, 256)),
		CaptureTime:                     time.Unix(1000, 0),
		StreamPTS:                       10 * time.Second,
		AnomalyDeploymentBindingID:      "binding-1",
		AnomalyCameraID:                 "camera-1",
		AnomalyStreamID:                 "stream-1",
		AnomalyFrameReceivedMonotonicNS: clock.Now(),
		AnomalyDecodeMonotonicNS:        clock.Now(),
		AnomalyEnqueueMonotonicNS:       clock.Now(),
	}

	taskPredictor := engine.(AnomalyTaskPredictor)
	prediction, err := taskPredictor.PredictAnomalyTask(task)
	if err != nil {
		t.Fatalf("PredictAnomalyTask failed: %v", err)
	}
	if len(prediction.Detections) != 1 {
		t.Fatalf("detection count = %d, want 1", len(prediction.Detections))
	}
	det := prediction.Detections[0]
	if det.TrackID != 0 || det.ClassID != 0 || det.ClassName != "anomaly" {
		t.Fatalf("unexpected identity projection: TrackID=%d ClassID=%d ClassName=%q", det.TrackID, det.ClassID, det.ClassName)
	}
	if det.Source != types.DetectionSourceAnomaly || det.ScoreSemantics != types.ScoreSemanticsAnomalyPeak {
		t.Fatalf("unexpected score/source semantics: source=%q semantics=%q", det.Source, det.ScoreSemantics)
	}
	traceID, ok := det.Attributes["region_trace_id"].(string)
	if !ok || traceID != "binding-1:camera-1:stream-1:42:0" {
		t.Fatalf("region_trace_id = %q, want frame-local deployment trace", traceID)
	}

	summary := prediction.Summary
	if summary.RegionCount != 1 || summary.ProjectionStats.DetectedRegionCount != 1 || summary.ProjectionStats.ProjectedRegionCount != 1 {
		t.Fatalf("unexpected projection stats: %+v", summary.ProjectionStats)
	}
	if summary.MapWidth != 8 || summary.MapHeight != 4 || summary.MapSourceWidth != 64 || summary.MapSourceHeight != 64 || summary.MapDownsample != 8 {
		t.Fatalf("unexpected anomaly map dimensions: %+v", summary)
	}
	if summary.Timeline.FrameID != 42 || summary.Timeline.CaptureTime.IsZero() {
		t.Fatalf("source timeline not preserved: %+v", summary.Timeline)
	}
	if fake.gotCtx.FrameReceivedMonotonicNS == 0 || fake.gotCtx.DecodeMonotonicNS == 0 {
		t.Fatal("runtime context did not receive Raven monotonic timestamps")
	}
}

func TestAnomalyAdapter_PredictAnomalyTaskRequiresClock(t *testing.T) {
	engine := NewAnomalyPredictorAdapter(&fakeAnomalyPredictor{}, anomalyTestConfig())
	task := &types.InferenceTask{Image: image.NewRGBA(image.Rect(0, 0, 8, 8))}
	predictor := engine.(AnomalyTaskPredictor)
	_, err := predictor.PredictAnomalyTask(task)
	if !errors.Is(err, types.ErrAnomalyDirectPredictUnsupported) {
		t.Fatalf("missing clock error = %v, want ErrAnomalyDirectPredictUnsupported", err)
	}
}

func TestSubmitAnomalyTask_AdmissionGate(t *testing.T) {
	fake := &fakeAnomalyPredictor{result: &anomaly.AnomalyResult{ScoreSemantics: anomaly.ScoreSemanticsMapMax}}
	engine := NewAnomalyPredictorAdapter(fake, anomalyTestConfig())
	worker := NewWorker(engine, &WorkerConfig{QueueSize: 8, MaxBatch: 1})
	manager := &Manager{
		workerPools:  map[string]*WorkerPool{"anomaly": {workers: []*Worker{worker}}},
		defaultModel: "anomaly",
		config: &config.Config{AI: config.AIConfig{Models: map[string]config.ModelConfig{
			"anomaly": {Task: "anomaly", AnomalyContext: &config.AnomalyContextConfig{
				DeploymentBindingID: "binding-1",
				StreamID:            "stream-1",
				ROIPolicyHash:       "hash",
				ROIPolicyVersion:    "v1",
			}},
		}}},
		log: logger.With(),
	}
	valid := func() *types.AnomalyTaskRequest {
		bounds := image.Point{X: 64, Y: 32}
		return &types.AnomalyTaskRequest{
			ChannelID:                "camera-1",
			FrameID:                  1,
			ModelKey:                 "anomaly",
			Image:                    image.NewRGBA(image.Rect(0, 0, bounds.X, bounds.Y)),
			FrameReceivedMonotonicNS: clock.Now(),
			DecodeMonotonicNS:        clock.Now(),
			Context: types.AnomalyTaskContext{
				DeploymentBindingID: "binding-1",
				StreamID:            "stream-1",
				CaptureResolution:   image.Point{X: 1280, Y: 720},
				DecodedResolution:   bounds,
				ROIResolution:       bounds,
				ROIPolicyHash:       "hash",
				ROIPolicyVersion:    "v1",
			},
		}
	}

	tests := []struct {
		name   string
		mutate func(*types.AnomalyTaskRequest)
	}{
		{name: "roi rejected", mutate: func(r *types.AnomalyTaskRequest) { r.IsROI = true }},
		{name: "incomplete context", mutate: func(r *types.AnomalyTaskRequest) { r.Context.DeploymentBindingID = "" }},
		{name: "missing clock", mutate: func(r *types.AnomalyTaskRequest) { r.DecodeMonotonicNS = 0 }},
		{name: "geometry mismatch", mutate: func(r *types.AnomalyTaskRequest) { r.Context.DecodedResolution = image.Point{X: 16, Y: 16} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := valid()
			tt.mutate(req)
			if err := manager.SubmitAnomalyTask(req); err == nil {
				t.Fatal("SubmitAnomalyTask accepted invalid task")
			}
		})
	}

	req := valid()
	if err := manager.SubmitAnomalyTask(req); err != nil {
		t.Fatalf("SubmitAnomalyTask rejected valid task: %v", err)
	}
	if worker.QueueDepth() != 1 {
		t.Fatalf("queue depth = %d, want 1", worker.QueueDepth())
	}
}

func TestWorker_StopDrainsAndReleasesResults(t *testing.T) {
	predictor := &fakeAnomalyPredictor{result: &anomaly.AnomalyResult{ScoreSemantics: anomaly.ScoreSemanticsMapMax}}
	engine := NewAnomalyPredictorAdapter(predictor, anomalyTestConfig())
	worker := NewWorker(engine, &WorkerConfig{QueueSize: 4, MaxBatch: 1, BatchTimeout: time.Millisecond})
	worker.Start()

	task := &types.InferenceTask{
		ChannelID:                       "drain",
		FrameID:                         1,
		TaskType:                        "anomaly",
		Image:                           image.NewRGBA(image.Rect(0, 0, 8, 8)),
		AnomalyFrameReceivedMonotonicNS: clock.Now(),
		AnomalyDecodeMonotonicNS:        clock.Now(),
	}
	if err := worker.Submit(task); err != nil {
		t.Fatalf("submit failed: %v", err)
	}

	var result *types.InferenceResult
	deadline := time.Now().Add(2 * time.Second)
	for result == nil && time.Now().Before(deadline) {
		select {
		case r := <-worker.GetResultQueue():
			result = r
		case <-time.After(10 * time.Millisecond):
		}
	}
	if result == nil {
		t.Fatal("did not receive anomaly result")
	}
	if result.Anomaly == nil || result.Anomaly.Timeline.FrameReceivedMonotonicNS == 0 || result.Anomaly.Timeline.DecodeMonotonicNS == 0 {
		t.Fatalf("worker did not assemble Raven monotonic timeline: %+v", result.Anomaly)
	}
	worker.Stop()

	result.ModelKey = "sentinel"
	result.TaskType = "sentinel"
	result.Anomaly = &types.AnomalySummary{Score: 1, AnomalyMap: make([]float32, 8)}
	types.ReleaseInferenceResult(result)

	again := types.AcquireInferenceResult()
	if again.ModelKey != "" || again.TaskType != "" || again.Anomaly != nil {
		t.Fatalf("pool acquire retained state: modelKey=%q taskType=%q anomaly=%+v", again.ModelKey, again.TaskType, again.Anomaly)
	}
	types.ReleaseInferenceResult(again)
}
