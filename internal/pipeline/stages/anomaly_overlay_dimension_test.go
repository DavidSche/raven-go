package stages

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestAnomalyOverlayStage_DropsDimensionMismatchedMap(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(nil)
	if err != nil {
		t.Fatal(err)
	}
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		MapWidth:    4,
		MapHeight:   4,
		AnomalyMap:  []float32{0.1, 0.2},
	}
	ctx := anomalyOverlayContext(summary)
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}
	render := core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay)
	if render == nil {
		t.Fatal("overlay result should still forward identity metadata")
	}
	if render.AnomalyMap != nil {
		t.Fatalf("dimension-mismatched map must be dropped, got %d elements", len(render.AnomalyMap))
	}
	if render.MapWidth != 4 || render.MapHeight != 4 || render.Score != 0.9 {
		t.Fatalf("identity metadata must survive the dimension check: %+v", render)
	}
}

func TestAnomalyOverlayStage_AcceptsMatchingDimensions(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(nil)
	if err != nil {
		t.Fatal(err)
	}
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
	}
	ctx := anomalyOverlayContext(summary)
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}
	render := core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay)
	if render == nil || len(render.AnomalyMap) != 4 {
		t.Fatalf("matching-dimension map must be forwarded, got %+v", render)
	}
}
