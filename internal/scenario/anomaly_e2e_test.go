package scenario

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

func newAnomalyE2EConfig(modelKey string) (*config.Config, *config.ModelConfig) {
	model := &config.ModelConfig{
		Task: "anomaly",
		AnomalyContext: &config.AnomalyContextConfig{
			DeploymentBindingID: "binding-1",
			CameraID:            "camera-1",
			StreamID:            "stream-1",
			ROIPolicyHash:       "full-frame-policy-sha256",
			ROIPolicyVersion:    "rect-v1",
		},
	}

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
	cfg.Pipeline.Stages = []config.StageConfig{
		{
			Name:    "filter",
			Enabled: true,
			Params: map[string]any{
				"min_box_size": 1000.0,
				"min_conf":     0.45,
				"max_objects":  1.0,
			},
		},
		{Name: "rule_engine", Enabled: true},
	}
	return cfg, model
}

func anomalyE2EResult(id int64, at time.Time, score float32, observeOnly bool) *types.InferenceResult {
	result := types.AcquireInferenceResult()
	result.ChannelID = "channel-1"
	result.FrameID = id
	result.ModelKey = "anomaly-model"
	result.TaskType = "anomaly"
	result.FrameWidth = 640
	result.FrameHeight = 480
	result.Timestamp = at
	result.FrameCaptureTime = at.Add(-10 * time.Millisecond)
	result.StreamPTS = time.Duration(id) * time.Second
	result.Detections = []*types.Detection{
		{
			ClassID:        0,
			ClassName:      "anomaly",
			Score:          score,
			Box:            image.Rect(20, 30, 80, 90),
			Source:         types.DetectionSourceAnomaly,
			ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
			TrackID:        0,
			Attributes: map[string]any{
				"region_trace_id": "binding-1:camera-1:stream-1:0:0",
				"region_index":    0,
			},
		},
	}
	result.Anomaly = &types.AnomalySummary{
		Score:                 score,
		ScoreSemantics:        types.ScoreSemanticsMapMax,
		IsAnomalous:           score >= 0.25,
		Threshold:             0.25,
		ThresholdVersion:      "threshold-v1",
		ModelArtifactHash:     "artifact-sha256",
		DeploymentBindingID:   "binding-1",
		RegionPolicyVersion:   "region-v1",
		DecisionPolicyVersion: "decision-v1",
		ObserveOnly:           observeOnly,
		RegionCount:           1,
		ProjectionStats: types.AnomalyProjectionStats{
			DetectedRegionCount:  1,
			ProjectedRegionCount: 1,
		},
		Timeline: types.AnomalyFrameTimeline{
			FrameID:                   id,
			CaptureTime:               result.FrameCaptureTime,
			StreamPTS:                 result.StreamPTS,
			FrameReceivedMonotonicNS:  clock.Now(),
			DecodeMonotonicNS:         clock.Now(),
			EnqueueMonotonicNS:        clock.Now(),
			InferenceStartMonotonicNS: clock.Now(),
			InferenceEndMonotonicNS:   clock.Now(),
			DecisionMonotonicNS:       clock.Now(),
		},
	}
	return result
}

func eventTypesByFrame(t *testing.T, results []*core.PipelineResult) map[int64][]string {
	t.Helper()
	out := make(map[int64][]string)
	for _, pipeResult := range results {
		pipeResult.ForEachEvent(func(event *events.Event) {
			out[pipeResult.FrameID()] = append(out[pipeResult.FrameID()], string(event.Type))
		})
	}
	return out
}

func TestAnomalyFrameLoopAndPipelineE2E(t *testing.T) {
	pipeline.RegisterBuiltins()
	cfg, model := newAnomalyE2EConfig("anomaly-model")
	svc := &fakeInferenceService{models: map[string]*config.ModelConfig{"anomaly-model": model}}
	tp := NewTaskPipeline("anomaly", "channel-1", "anomaly-model", cfg)
	tp.StartFrameLoop(svc, nil)

	frame := channel.NewFrame(nil, image.NewRGBA(image.Rect(0, 0, 640, 480)), 101, 1920, 1080)
	frame.FrameCaptureTime = time.Unix(1000, 0)
	frame.Timestamp = time.Unix(1000, 0).Add(10 * time.Millisecond)
	frame.StreamPTS = 101 * time.Second
	frame.FrameReceivedMonotonicNS = clock.Now()
	frame.DecodeMonotonicNS = clock.Now()
	tp.frameCh.Put(channel.NewFrameRef(frame, nil))

	deadline := time.Now().Add(2 * time.Second)
	for {
		svc.mu.Lock()
		count := len(svc.anomalyRequests)
		svc.mu.Unlock()
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			tp.StopFrameLoop()
			t.Fatal("frame loop did not submit anomaly request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	tp.StopFrameLoop()

	svc.mu.Lock()
	req := svc.anomalyRequests[0]
	svc.mu.Unlock()
	if req.ChannelID != "channel-1" || req.FrameID != 101 || req.ModelKey != "anomaly-model" {
		t.Fatalf("unexpected anomaly request identity: %+v", req)
	}
	if req.IsROI || req.ROIOffset != (image.Point{}) {
		t.Fatalf("full-frame anomaly task was converted to ROI: %+v", req)
	}
	if req.Image != frame.Image {
		t.Fatal("frame image was copied or replaced before anomaly admission")
	}
	if req.FrameReceivedAt != frame.Timestamp || req.CaptureTime != frame.FrameCaptureTime || req.StreamPTS != frame.StreamPTS {
		t.Fatalf("source timeline was not preserved: received=%v capture=%v pts=%v", req.FrameReceivedAt, req.CaptureTime, req.StreamPTS)
	}
	if req.FrameReceivedMonotonicNS == 0 || req.DecodeMonotonicNS == 0 || req.DecodeMonotonicNS < req.FrameReceivedMonotonicNS {
		t.Fatalf("Raven monotonic clock boundary invalid: received=%d decode=%d", req.FrameReceivedMonotonicNS, req.DecodeMonotonicNS)
	}
	if req.Context.DeploymentBindingID != "binding-1" || req.Context.CameraID != "camera-1" || req.Context.StreamID != "stream-1" {
		t.Fatalf("deployment context missing: %+v", req.Context)
	}
	if req.Context.CaptureResolution != (image.Point{X: 1920, Y: 1080}) || req.Context.DecodedResolution != (image.Point{X: 640, Y: 480}) || req.Context.ROIResolution != (image.Point{X: 640, Y: 480}) {
		t.Fatalf("resolution contract failed: %+v", req.Context)
	}
	if req.Context.ROIPolicyHash == "" || req.Context.ROIPolicyVersion == "" {
		t.Fatalf("effective ROI identity missing: %+v", req.Context)
	}

	tp.Pipeline.ROIManager.AddRegion(&types.ROI{
		ID:      "roi-1",
		Name:    "press",
		Type:    "polygon",
		Polygon: []image.Point{{X: 0, Y: 0}, {X: 10000, Y: 0}, {X: 10000, Y: 10000}, {X: 0, Y: 10000}},
		Enabled: true,
	})

	base := time.Unix(2000, 0)
	frames := []struct {
		id    int64
		at    time.Time
		score float32
	}{
		{1, base, 0.8},
		{2, base.Add(time.Second), 0.8},
		{3, base.Add(1500 * time.Millisecond), 0.8},
		{4, base.Add(2 * time.Second), 0.1},
		{5, base.Add(3 * time.Second), 0.8},
		{6, base.Add(4 * time.Second), 0.8},
	}
	results := make([]*core.PipelineResult, 0, len(frames))
	for _, item := range frames {
		result := anomalyE2EResult(item.id, item.at, item.score, false)
		results = append(results, tp.Pipeline.HandleInferenceResult(result, nil, frame.Image))
	}

	eventsByFrame := eventTypesByFrame(t, results)
	imageEventCount := make(map[int64]int, len(eventsByFrame))
	for frameID, types := range eventsByFrame {
		for _, eventType := range types {
			if eventType == "anomaly" {
				imageEventCount[frameID]++
			}
		}
	}

	if imageEventCount[1] != 0 {
		t.Fatalf("first anomalous frame emitted %d image event(s), want 0", imageEventCount[1])
	}
	if len(eventsByFrame[2]) != 2 || imageEventCount[2] != 1 {
		t.Fatalf("second anomalous frame emitted %v, want one image and one ROI event", eventsByFrame[2])
	}
	if imageEventCount[3] != 0 {
		t.Fatalf("cooldown emitted %d image event(s), want 0", imageEventCount[3])
	}
	if imageEventCount[4] != 0 || imageEventCount[5] != 0 {
		t.Fatalf("low-score reset state leaked: frame4=%d frame5=%d", imageEventCount[4], imageEventCount[5])
	}
	if len(eventsByFrame[6]) != 2 || imageEventCount[6] != 1 {
		t.Fatalf("post-reset second score emitted %v, want one image and one ROI event", eventsByFrame[6])
	}

	second := results[1]
	for _, event := range second.Events() {
		if event.TrackID != 0 {
			t.Fatalf("anomaly event kept object identity: %+v", event)
		}
	}
	secondResult := second.Result()
	if secondResult.Anomaly == nil || secondResult.Anomaly.Timeline.EventCreatedMonotonicNS == 0 || secondResult.Anomaly.Timeline.EventCreatedMonotonicNS < secondResult.Anomaly.Timeline.DecisionMonotonicNS {
		t.Fatalf("event timeline not populated: %+v", secondResult.Anomaly)
	}
	if secondResult.Anomaly.ProjectionStats.FilteredRegionCount != 0 || secondResult.Anomaly.ProjectionStats.ProjectedRegionCount != 1 {
		t.Fatalf("generic filter changed anomaly projection stats: %+v", secondResult.Anomaly.ProjectionStats)
	}

	for _, result := range results {
		types.ReleaseInferenceResult(result.Result())
	}
	tp.StopFrameLoop()
}

func TestAnomalyPipelineSuppressesObserveOnlyEvents(t *testing.T) {
	cfg, _ := newAnomalyE2EConfig("anomaly-model")
	tp := NewTaskPipeline("anomaly", "channel-observe", "anomaly-model", cfg)
	now := time.Unix(3000, 0)

	for i := int64(1); i <= 3; i++ {
		result := anomalyE2EResult(i, now.Add(time.Duration(i)*time.Second), 0.9, true)
		pipeResult := tp.Pipeline.HandleInferenceResult(result, nil, nil)
		if got := pipeResult.Events(); len(got) != 0 {
			t.Fatalf("observe-only frame %d emitted %d event(s)", i, len(got))
		}
		if result.Anomaly.Timeline.EventCreatedMonotonicNS != 0 {
			t.Fatalf("observe-only frame populated production event timeline: %+v", result.Anomaly.Timeline)
		}
		types.ReleaseInferenceResult(result)
	}
}
