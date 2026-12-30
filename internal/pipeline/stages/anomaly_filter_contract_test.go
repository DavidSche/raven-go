package stages

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

func anomalyDetection(score float32, box image.Rectangle) *types.Detection {
	return &types.Detection{
		ClassID:        0,
		ClassName:      "anomaly",
		Score:          score,
		Box:            box,
		Source:         types.DetectionSourceAnomaly,
		ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
		TrackID:        0,
	}
}

func TestFilterStageV2_PreservesAnomalyProjectionsAndUpdatesStats(t *testing.T) {
	stage := NewFilterStageV2(1000, 0.95, 1, []int{0}, 1, 0)
	ctx := core.NewPipelineContext()
	ctx.FrameID = 1
	ctx.FrameWidth = 256
	ctx.FrameHeight = 256
	ctx.Detections = []*types.Detection{
		anomalyDetection(0.04, image.Rect(0, 0, 10, 10)),
		anomalyDetection(0.03, image.Rect(100, 100, 120, 120)),
	}
	ctx.Result = types.AcquireInferenceResult()
	ctx.Result.Anomaly = &types.AnomalySummary{
		IsAnomalous: true,
		ProjectionStats: types.AnomalyProjectionStats{
			DetectedRegionCount:  2,
			ProjectedRegionCount: 2,
		},
	}

	if !stage.ShouldProcess(ctx) {
		t.Fatal("FilterStageV2 skipped anomaly frame")
	}
	if err := stage.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}
	if len(ctx.Detections) != 1 {
		t.Fatalf("MaxObjects did not apply: got %d detections", len(ctx.Detections))
	}
	if got := ctx.Detections[0].Score; got != 0.04 {
		t.Fatalf("kept detection score = %v, want low anomaly_peak preserved", got)
	}
	stats := ctx.Result.Anomaly.ProjectionStats
	if stats.FilteredRegionCount != 1 || stats.ProjectedRegionCount != 1 || stats.DetectedRegionCount != 2 {
		t.Fatalf("projection stats = %+v", stats)
	}
	if !ctx.Result.Anomaly.IsAnomalous {
		t.Fatal("filter rewrote image-level anomaly semantics")
	}
	types.ReleaseInferenceResult(ctx.Result)
}

func TestFilterDetectionsWithStats_AppliesTopologyPolicyOnly(t *testing.T) {
	detections := []*types.Detection{
		anomalyDetection(0.04, image.Rect(0, 0, 10, 10)),
		{ClassName: "person", Score: 0.8, Box: image.Rect(1, 1, 2, 2)},
	}
	output, stats := utils.FilterDetectionsWithStats(detections, &utils.FilterConfig{FilterClasses: []int{0}})
	if len(output) != 1 || output[0].Source != types.DetectionSourceAnomaly {
		t.Fatalf("unexpected anomaly filter output: %+v", output)
	}
	if stats.InputCount != 2 || stats.OutputCount != 1 || stats.FilteredCount != 1 {
		t.Fatalf("filter stats = %+v", stats)
	}
}
