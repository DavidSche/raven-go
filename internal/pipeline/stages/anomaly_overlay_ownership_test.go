package stages

import (
	"slices"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestAnomalyOverlayStage_MapIsIndependentOfResultRelease(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{
		Alpha:         0.4,
		Colormap:      "jet",
		OnlyAnomalous: true,
		MaxMapPixels:  4,
	})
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
		t.Fatalf("rendering contract should own a map copy, got %+v", render)
	}

	// Release clears the pooled runtime artifact in place. The already-forwarded
	// rendering contract may still be read asynchronously and must not alias it.
	types.ReleaseInferenceResult(ctx.Result)
	if !slices.Equal(render.AnomalyMap, []float32{0.1, 0.2, 0.3, 0.4}) {
		t.Fatalf("rendering map was cleared with the pooled result: %v", render.AnomalyMap)
	}
	if len(summary.AnomalyMap) != 0 {
		t.Fatalf("runtime map was not cleared on release: %v", summary.AnomalyMap)
	}
}
