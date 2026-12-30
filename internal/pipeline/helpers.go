package pipeline

// Utility functions for type conversion.
// DetectionsToRegions, DetectionsToRegionRefs and CropROI are defined in stage_roi.go.

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	}
	return 0, false
}

// m1: removed unused toString/toFloat32/toIntSlice helpers.

func toFloat64(v any) (float64, bool) {
	switch f := v.(type) {
	case float64:
		return f, true
	case float32:
		return float64(f), true
	}
	return 0, false
}
