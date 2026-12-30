package events

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestEventBus_ClonesEventSnapshots(t *testing.T) {
	bus := NewEventBus()
	defer bus.Stop()

	trigger := func(*types.Detection, *types.ROI) bool { return true }
	source := &Event{
		Type:      EventCustom,
		ChannelID: "ch1",
		Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		ROI: &types.ROI{
			ID:       "roi-1",
			Name:     "entry",
			Polygon:  []image.Point{{X: 1, Y: 2}, {X: 3, Y: 4}},
			Metadata: map[string]any{"zone": "A"},
			Rules: []types.ROIRule{{
				Name:    "entry-rule",
				Enabled: true,
				Params:  map[string]any{"threshold": 0.5},
				Trigger: trigger,
			}},
		},
		Detection: &types.Detection{
			ClassName:   "person",
			Score:       0.87,
			KeyPoints:   []types.KeyPoint{{X: 5, Y: 6}},
			Corners:     []types.Corner{{X: 7, Y: 8}},
			ScenarioIDs: []string{"scenario-1"},
			Attributes:  map[string]any{"trace_id": "trace-1"},
		},
		Attributes: map[string]any{"region_trace_id": "trace-1"},
	}

	mutated := make(chan *Event, 1)
	observed := make(chan *Event, 1)
	bus.Subscribe(func(event *Event) {
		event.ROI.ID = "changed"
		event.ROI.Polygon[0].X = 999
		event.ROI.Metadata["zone"] = "changed"
		event.ROI.Rules[0].Params["threshold"] = 0.99
		event.Detection.Score = 0.99
		event.Detection.KeyPoints[0].X = 999
		event.Detection.Attributes["trace_id"] = "changed"
		event.Attributes["region_trace_id"] = "changed"
		mutated <- event
	})
	bus.Subscribe(func(event *Event) {
		observed <- event
	})

	bus.Publish(source)
	mutatorEvent := <-mutated
	observerEvent := <-observed

	if mutatorEvent == source || observerEvent == source {
		t.Fatal("subscribers must receive their own event snapshot")
	}
	if observerEvent == mutatorEvent {
		t.Fatal("subscribers must not share the same event snapshot")
	}
	if source.Detection.Score != 0.87 || source.Detection.KeyPoints[0].X != 5 ||
		source.Detection.Attributes["trace_id"] != "trace-1" ||
		source.Attributes["region_trace_id"] != "trace-1" {
		t.Fatal("publisher-owned event was mutated by subscriber")
	}
	if source.ROI.ID != "roi-1" || source.ROI.Polygon[0].X != 1 ||
		source.ROI.Metadata["zone"] != "A" ||
		source.ROI.Rules[0].Params["threshold"] != 0.5 {
		t.Fatal("publisher-owned ROI was mutated by subscriber")
	}
	if observerEvent.Detection.Score != 0.87 ||
		observerEvent.Detection.KeyPoints[0].X != 5 ||
		observerEvent.Detection.Attributes["trace_id"] != "trace-1" ||
		observerEvent.Attributes["region_trace_id"] != "trace-1" {
		t.Fatal("subscriber mutation leaked into another subscriber event")
	}
	if observerEvent.ROI.ID != "roi-1" || observerEvent.ROI.Polygon[0].X != 1 ||
		observerEvent.ROI.Metadata["zone"] != "A" ||
		observerEvent.ROI.Rules[0].Params["threshold"] != 0.5 {
		t.Fatal("subscriber mutation leaked into shared ROI")
	}
	if observerEvent.ROI.Rules[0].Trigger == nil {
		t.Fatal("ROI trigger function must be preserved")
	}

	recent := bus.RecentEvents(1)
	if len(recent) != 1 || recent[0] == nil {
		t.Fatalf("RecentEvents = %#v, want one event", recent)
	}
	if recent[0] == source || recent[0] == mutatorEvent || recent[0] == observerEvent {
		t.Fatal("RecentEvents must return an independent snapshot")
	}
	if recent[0].Detection.Score != 0.87 || recent[0].Detection.KeyPoints[0].X != 5 ||
		recent[0].Detection.Attributes["trace_id"] != "trace-1" ||
		recent[0].Attributes["region_trace_id"] != "trace-1" {
		t.Fatal("recent ring contains subscriber-mutated payload")
	}
	if recent[0].ROI.ID != "roi-1" || recent[0].ROI.Polygon[0].X != 1 ||
		recent[0].ROI.Metadata["zone"] != "A" ||
		recent[0].ROI.Rules[0].Params["threshold"] != 0.5 {
		t.Fatal("recent ring contains subscriber-mutated ROI payload")
	}

	recent[0].Detection.Score = 0.11
	recent[0].Detection.KeyPoints[0].X = 111
	recent[0].Detection.Attributes["trace_id"] = "recent-mutated"
	recent[0].Attributes["region_trace_id"] = "recent-mutated"

	recentAgain := bus.RecentEvents(1)
	if len(recentAgain) != 1 || recentAgain[0] == nil {
		t.Fatalf("second RecentEvents = %#v, want one event", recentAgain)
	}
	if recentAgain[0] == recent[0] {
		t.Fatal("RecentEvents snapshots must be independent across calls")
	}
	if recentAgain[0].Detection.Score != 0.87 || recentAgain[0].Detection.KeyPoints[0].X != 5 ||
		recentAgain[0].Detection.Attributes["trace_id"] != "trace-1" ||
		recentAgain[0].Attributes["region_trace_id"] != "trace-1" {
		t.Fatal("RecentEvents mutation changed the stored recent ring")
	}
	if recentAgain[0].ROI.ID != "roi-1" || recentAgain[0].ROI.Polygon[0].X != 1 ||
		recentAgain[0].ROI.Metadata["zone"] != "A" ||
		recentAgain[0].ROI.Rules[0].Params["threshold"] != 0.5 {
		t.Fatal("RecentEvents mutation changed the stored recent ring ROI")
	}
}
