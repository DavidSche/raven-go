package types

import (
	"maps"
	"slices"
)

// CloneDetections returns an independent slice for long-lived result owners.
// Pooled InferenceResult values are released by clearing Detection fields in
// place, so callers must not retain the original slice or its element pointers.
func CloneDetections(detections []*Detection) []*Detection {
	if len(detections) == 0 {
		return nil
	}
	cloned := make([]*Detection, len(detections))
	for i, det := range detections {
		cloned[i] = CloneDetection(det)
	}
	return cloned
}

// CloneDetection copies a Detection and its slice/map substructures.
// Mask is retained by reference: Release only clears the source Detection's
// pointer and does not reuse or clear the mask payload itself.
func CloneDetection(det *Detection) *Detection {
	if det == nil {
		return nil
	}
	cloned := *det
	if det.KeyPoints != nil {
		cloned.KeyPoints = slices.Clone(det.KeyPoints)
	}
	if det.Corners != nil {
		cloned.Corners = slices.Clone(det.Corners)
	}
	if det.ScenarioIDs != nil {
		cloned.ScenarioIDs = slices.Clone(det.ScenarioIDs)
	}
	if det.Attributes != nil {
		cloned.Attributes = maps.Clone(det.Attributes)
	}
	return &cloned
}
