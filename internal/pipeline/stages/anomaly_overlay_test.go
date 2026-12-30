package stages

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

func anomalyOverlayContext(summary *types.AnomalySummary) *core.PipelineContext {
	ctx := core.NewPipelineContext()
	ctx.FrameID = 42
	ctx.StreamPTS = time.Second
	ctx.Timestamp = time.Unix(1000, 0)
	ctx.Result = &types.InferenceResult{Anomaly: summary}
	return ctx
}

func TestAnomalyOverlayStage_PublishesNoIdentityMapContract(t *testing.T) {
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		Threshold:   0.2,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
	}
	stage, err := NewAnomalyOverlayStage(nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := anomalyOverlayContext(summary)
	if !stage.ShouldProcess(ctx) {
		t.Fatal("stage skipped valid anomaly result")
	}
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}

	got := core.GetStageData[types.AnomalySummary](ctx, string(core.DataAnomaly))
	if got == nil || got != summary {
		t.Fatalf("expected anomaly semantic carrier to be published, got %T", ctx.StageData[string(core.DataAnomaly)])
	}
	render := core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay)
	if render == nil {
		t.Fatal("anomaly overlay rendering contract was not published")
	}
	if render.Colormap != "jet" || render.Alpha != 0.4 || !render.OnlyAnomalous {
		t.Fatalf("unexpected render defaults: %+v", render)
	}
	if render.MapWidth != 2 || render.MapHeight != 2 || len(render.AnomalyMap) != 4 {
		t.Fatalf("map dimensions/contents changed: %+v", render)
	}
}

func TestAnomalyOverlayStage_OnlyAnomalousAndValidation(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{Alpha: 0.5, Colormap: "jet", OnlyAnomalous: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := anomalyOverlayContext(&types.AnomalySummary{Score: 0.1, IsAnomalous: false})
	if !stage.ShouldProcess(ctx) {
		t.Fatal("stage should observe summary even when map is filtered")
	}
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}
	if core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay) != nil {
		t.Fatal("normal frame must not be forwarded when only_anomalous=true")
	}

	if _, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{Alpha: 1.1, Colormap: "jet"}); err == nil {
		t.Fatal("invalid alpha accepted")
	}
	if _, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{Alpha: 0.5, Colormap: "rainbow"}); err == nil {
		t.Fatal("unsupported colormap accepted")
	}
}
