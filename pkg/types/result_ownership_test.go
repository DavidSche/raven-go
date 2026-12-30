package types

import (
	"image"
	"testing"
)

func TestCloneDetectionIsIndependentOfMutableSubstructures(t *testing.T) {
	source := &Detection{
		ClassID:        2,
		ClassName:      "defect",
		Score:          0.87,
		Box:            image.Rect(1, 2, 3, 4),
		Source:         DetectionSourceAnomaly,
		ScoreSemantics: ScoreSemanticsAnomalyPeak,
		TrackID:        7,
		KeyPoints:      []KeyPoint{{X: 8, Y: 9, Score: 0.6}},
		Corners:        []Corner{{X: 1, Y: 2}},
		ScenarioIDs:    []string{"scenario-a"},
		Attributes:     map[string]any{"trace_id": "trace-1"},
	}

	cloned := CloneDetection(source)
	if cloned == source {
		t.Fatal("CloneDetection returned the source pointer")
	}
	cloned.KeyPoints[0].X = 99
	cloned.Corners[0].X = 99
	cloned.ScenarioIDs[0] = "changed"
	cloned.Attributes["trace_id"] = "changed"
	if source.KeyPoints[0].X != 8 || source.Corners[0].X != 1 {
		t.Fatalf("source keypoint/corner mutated: %+v %+v", source.KeyPoints, source.Corners)
	}
	if source.ScenarioIDs[0] != "scenario-a" || source.Attributes["trace_id"] != "trace-1" {
		t.Fatalf("source scenario/attribute mutated: %+v %+v", source.ScenarioIDs, source.Attributes)
	}
}

func TestCloneDetectionsEmpty(t *testing.T) {
	if got := CloneDetections(nil); got != nil {
		t.Fatalf("CloneDetections(nil) = %#v, want nil", got)
	}
	if got := CloneDetections([]*Detection{}); got != nil {
		t.Fatalf("CloneDetections(empty) = %#v, want nil", got)
	}
}
