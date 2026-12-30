package core

import (
	"testing"
)

func TestDataKeyConstants(t *testing.T) {
	tests := []struct {
		key  DataKey
		want string
	}{
		{DataFrame, "frame"},
		{DataDetections, "detections"},
		{DataTracks, "tracks"},
		{DataMasks, "masks"},
		{DataKeypoints, "keypoints"},
		{DataDepth, "depth"},
		{DataDistance, "distance"},
		{DataSpeed, "speed"},
		{DataLaneDeparture, "lane_departure"},
		{DataWorldPositions, "world_positions"},
		{DataMaskMetrics, "mask_metrics"},
		{DataProximity, "proximity"},
		{DataClassCounts, "class_counts"},
		{DataDensity, "density"},
		{DataHeatmap, "heatmap"},
		{DataOCRResult, "ocr_result"},
		{DataDwellTime, "dwell_time"},
		{DataCollisionWarning, "collision_warning"},
		{DataFallEvents, "fall_events"},
		{DataClassification, "classification"},
	}
	for _, tt := range tests {
		if string(tt.key) != tt.want {
			t.Errorf("expected %q, got %q", tt.want, string(tt.key))
		}
	}
}
