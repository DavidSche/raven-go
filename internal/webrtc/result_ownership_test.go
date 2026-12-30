package webrtc

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestPipelineBridge_DisplayBufferOwnsResultAfterRelease(t *testing.T) {
	ep, _ := NewEndpoint(&config.WebRTCOutputConfig{})
	defer ep.CloseAll()

	cfg := &FrameDisplayBufferConfig{
		DisplayDelay: 50 * time.Millisecond,
	}
	ep.InitDisplayBuffer("ch-ownership", cfg)
	bridge := NewPipelineBridge(ep, 1)

	det := &types.Detection{
		ClassID:    3,
		ClassName:  "defect",
		Score:      0.91,
		TrackID:    7,
		Box:        image.Rect(10, 20, 30, 40),
		Attributes: map[string]any{"region_trace_id": "trace-1"},
	}
	result := &types.InferenceResult{
		ChannelID: "ch-ownership",
		FrameID:   42,
		Timestamp: time.Now(),
		Detections: []*types.Detection{
			det,
		},
		Events: []types.ROIEvent{
			{
				EventType:  "defect",
				Detection:  det,
				Attributes: map[string]any{"policy": "v1"},
			},
		},
		DrawConfig:      map[string]any{"draw_bbox": true},
		ActiveScenarios: []types.ScenarioInfo{{ID: "sc-1", Name: "Scenario"}},
		Anomaly: &types.AnomalySummary{
			Score:       0.92,
			IsAnomalous: true,
			AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
		},
		StageData: map[string]any{
			"anomaly_overlay": map[string]any{"score": 0.92},
		},
	}

	bridge.PushResult(
		"ch-ownership",
		result,
		result.Detections,
		result.DrawConfig,
		0,
	)

	buf := ep.GetDisplayBuffer("ch-ownership")
	if buf == nil {
		t.Fatal("display buffer should exist")
	}
	buf.mu.Lock()
	stored := buf.metaIndex[42]
	buf.mu.Unlock()
	if stored == nil {
		t.Fatal("display buffer did not retain metadata")
	}

	types.ReleaseInferenceResult(result)

	if len(stored.Detections) != 1 || stored.Detections[0] == det {
		t.Fatalf("display buffer must own a cloned detection, got %+v", stored.Detections)
	}
	if stored.Detections[0].Score != 0.91 || stored.Detections[0].Attributes["region_trace_id"] != "trace-1" {
		t.Fatalf("cloned detection lost payload: %+v", stored.Detections[0])
	}
	if len(stored.Events) != 1 || stored.Events[0].Detection == nil || stored.Events[0].Detection == det {
		t.Fatalf("display buffer lost the cloned event detection: %+v", stored.Events)
	}
	if stored.Events[0].Attributes["anything"] != nil {
		t.Fatal("event attributes unexpectedly mutated")
	}
	if stored.StageData["anomaly_overlay"] == nil {
		t.Fatal("display buffer lost StageData")
	}
	if stored.DrawConfig["draw_bbox"] != true {
		t.Fatal("display buffer lost DrawConfig")
	}
	if len(stored.ActiveScenarios) != 1 || stored.ActiveScenarios[0].ID != "sc-1" {
		t.Fatalf("display buffer lost active scenarios: %+v", stored.ActiveScenarios)
	}
	if stored.Anomaly != nil {
		t.Fatalf("display buffer must not retain the internal anomaly artifact: %+v", stored.Anomaly)
	}
}
