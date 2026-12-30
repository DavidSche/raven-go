package inference

import (
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestNewAnomalyPredictionMapDimensionsFollowTransportedMap(t *testing.T) {
	task := &types.InferenceTask{FrameID: 7}
	cfg := anomaly.Config{ScoreThreshold: 0.5, ModelSpec: "model-spec"}

	disabled := &anomaly.AnomalyResult{
		Score:           0.5,
		MapSourceWidth:  8,
		MapSourceHeight: 8,
		MapDownsample:   1,
	}
	disabledSummary := newAnomalyPrediction(task, disabled, cfg).Summary
	if disabledSummary.AnomalyMap != nil || disabledSummary.MapWidth != 0 || disabledSummary.MapHeight != 0 {
		t.Fatalf("map-off summary unexpectedly transports map metadata: %+v", disabledSummary)
	}
	if disabledSummary.MapSourceWidth != 8 || disabledSummary.MapSourceHeight != 8 || disabledSummary.MapDownsample != 1 {
		t.Fatalf("map-off source metadata = %dx%d/%d, want 8x8/1", disabledSummary.MapSourceWidth, disabledSummary.MapSourceHeight, disabledSummary.MapDownsample)
	}

	enabled := &anomaly.AnomalyResult{
		Score:           0.5,
		MapWidth:        4,
		MapHeight:       4,
		MapSourceWidth:  8,
		MapSourceHeight: 8,
		MapDownsample:   2,
		AnomalyMap:      make([]float32, 16),
	}
	enabledSummary := newAnomalyPrediction(task, enabled, cfg).Summary
	if len(enabledSummary.AnomalyMap) != 16 || enabledSummary.MapWidth != 4 || enabledSummary.MapHeight != 4 {
		t.Fatalf("map-on summary = %dx%d/%d elements, want 4x4/16", enabledSummary.MapWidth, enabledSummary.MapHeight, len(enabledSummary.AnomalyMap))
	}
}
