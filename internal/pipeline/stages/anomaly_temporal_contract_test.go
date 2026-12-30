package stages

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestFilterStageV2_RejectsGenericTemporalForAnomaly(t *testing.T) {
	stage := NewFilterStageV2(0, 0, 0, nil, 2, 100)
	ctx := core.NewPipelineContext()
	ctx.Detections = []*types.Detection{anomalyDetection(0.04, image.Rect(0, 0, 8, 8))}

	if err := stage.Process(ctx); err == nil {
		t.Fatal("generic temporal filter was accepted for anomaly pipeline")
	}
}
