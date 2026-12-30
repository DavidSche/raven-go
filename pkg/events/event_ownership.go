package events

import (
	"maps"
	"slices"

	"github.com/DavidSche/raven-go/pkg/types"
)

// cloneEventForBus creates an independent long-lived snapshot of an event.
// Bus-owned storage and each subscriber own separate copies, so handlers may
// mutate Detection/Attributes without corrupting the recent ring or peers.
func cloneEventForBus(event *Event) *Event {
	if event == nil {
		return nil
	}

	cloned := *event
	cloned.ROI = cloneEventROI(event.ROI)
	cloned.Detection = types.CloneDetection(event.Detection)
	if event.Attributes != nil {
		cloned.Attributes = maps.Clone(event.Attributes)
	}
	return &cloned
}

func cloneEventROI(roi *types.ROI) *types.ROI {
	if roi == nil {
		return nil
	}

	cloned := *roi
	cloned.Polygon = slices.Clone(roi.Polygon)
	if roi.Rules != nil {
		cloned.Rules = make([]types.ROIRule, len(roi.Rules))
		for i, rule := range roi.Rules {
			// Trigger is copied by value; it intentionally remains a shared
			// function reference and must not be dereferenced or deep-copied.
			rule.Params = maps.Clone(rule.Params)
			cloned.Rules[i] = rule
		}
	}
	if roi.Metadata != nil {
		cloned.Metadata = maps.Clone(roi.Metadata)
	}
	return &cloned
}
