package tracker

import (
	"testing"
)

// ─── MetricsAccumulator ───────────────────────────────

func TestMetricsAccumulator_Empty(t *testing.T) {
	m := &MetricsAccumulator{}
	metrics := m.Snapshot(0, 0, 0)
	if metrics.ActiveTracks != 0 {
		t.Errorf("ActiveTracks=%d", metrics.ActiveTracks)
	}
	if metrics.LostTracks != 0 {
		t.Errorf("LostTracks=%d", metrics.LostTracks)
	}
	if metrics.RemovedTracks != 0 {
		t.Errorf("RemovedTracks=%d", metrics.RemovedTracks)
	}
	if metrics.TrackCreated != 0 {
		t.Errorf("TrackCreated=%d", metrics.TrackCreated)
	}
	if metrics.TrackRemoved != 0 {
		t.Errorf("TrackRemoved=%d", metrics.TrackRemoved)
	}
	if metrics.MatchCount != 0 {
		t.Errorf("MatchCount=%d", metrics.MatchCount)
	}
	if metrics.MissCount != 0 {
		t.Errorf("MissCount=%d", metrics.MissCount)
	}
	if metrics.AvgTrackLife != 0 {
		t.Errorf("AvgTrackLife=%f", metrics.AvgTrackLife)
	}
}

func TestMetricsAccumulator_IncMethods(t *testing.T) {
	m := &MetricsAccumulator{}
	m.IncTrackCreated()
	m.IncTrackRemoved()
	m.IncTrackReactivated()
	m.IncMatch()
	m.IncMiss()
	m.IncKalmanFailure()
	m.IncAssociationReject()
	m.IncIDSwitch()

	metrics := m.Snapshot(3, 1, 2)

	if metrics.TrackCreated != 1 {
		t.Errorf("TrackCreated=%d", metrics.TrackCreated)
	}
	if metrics.TrackRemoved != 1 {
		t.Errorf("TrackRemoved=%d", metrics.TrackRemoved)
	}
	if metrics.TrackReactivated != 1 {
		t.Errorf("TrackReactivated=%d", metrics.TrackReactivated)
	}
	if metrics.MatchCount != 1 {
		t.Errorf("MatchCount=%d", metrics.MatchCount)
	}
	if metrics.MissCount != 1 {
		t.Errorf("MissCount=%d", metrics.MissCount)
	}
	if metrics.KalmanFailures != 1 {
		t.Errorf("KalmanFailures=%d", metrics.KalmanFailures)
	}
	if metrics.AssociationRejects != 1 {
		t.Errorf("AssociationRejects=%d", metrics.AssociationRejects)
	}
	if metrics.IDSwitches != 1 {
		t.Errorf("IDSwitches=%d", metrics.IDSwitches)
	}
	if metrics.ActiveTracks != 3 {
		t.Errorf("ActiveTracks=%d", metrics.ActiveTracks)
	}
	if metrics.LostTracks != 1 {
		t.Errorf("LostTracks=%d", metrics.LostTracks)
	}
	if metrics.RemovedTracks != 2 {
		t.Errorf("RemovedTracks=%d", metrics.RemovedTracks)
	}
}

func TestMetricsAccumulator_MatchRate(t *testing.T) {
	m := &MetricsAccumulator{}
	m.IncMatch()
	m.IncMatch()
	m.IncMatch()
	m.IncMiss()

	metrics := m.Snapshot(0, 0, 0)
	// matchRate = 3 / (3+1) = 0.75
	if metrics.MatchRate != 0.75 {
		t.Errorf("expected MatchRate=0.75, got %f", metrics.MatchRate)
	}
}

func TestMetricsAccumulator_MatchRate_AllMiss(t *testing.T) {
	m := &MetricsAccumulator{}
	m.IncMiss()
	m.IncMiss()

	metrics := m.Snapshot(0, 0, 0)
	if metrics.MatchRate != 0 {
		t.Errorf("expected MatchRate=0, got %f", metrics.MatchRate)
	}
}

func TestMetricsAccumulator_MatchRate_AllMatch(t *testing.T) {
	m := &MetricsAccumulator{}
	m.IncMatch()
	m.IncMatch()

	metrics := m.Snapshot(0, 0, 0)
	if metrics.MatchRate != 1.0 {
		t.Errorf("expected MatchRate=1.0, got %f", metrics.MatchRate)
	}
}

func TestMetricsAccumulator_AvgTrackLife(t *testing.T) {
	m := &MetricsAccumulator{}
	m.AddTrackLife(100)
	m.AddTrackLife(200)

	metrics := m.Snapshot(0, 0, 0)
	// avg = (100+200) / 2 = 150
	if metrics.AvgTrackLife != 150.0 {
		t.Errorf("expected AvgTrackLife=150.0, got %f", metrics.AvgTrackLife)
	}
}

func TestMetricsAccumulator_AvgTrackLife_NoTracks(t *testing.T) {
	m := &MetricsAccumulator{}
	metrics := m.Snapshot(0, 0, 0)
	if metrics.AvgTrackLife != 0 {
		t.Errorf("expected AvgTrackLife=0 (no tracks), got %f", metrics.AvgTrackLife)
	}
}

func TestMetricsAccumulator_LastUpdateTime(t *testing.T) {
	m := &MetricsAccumulator{}
	metrics := m.Snapshot(0, 0, 0)
	if metrics.LastUpdateTime.IsZero() {
		t.Error("expected non-zero LastUpdateTime")
	}
}

// ─── TrackerMetrics Delta ─────────────────────────────

func TestTrackerMetrics_Delta_Zero(t *testing.T) {
	first := TrackerMetrics{}
	second := TrackerMetrics{}

	delta := second.Delta(first)
	if delta.TrackCreated != 0 {
		t.Errorf("TrackCreated=%d", delta.TrackCreated)
	}
	if delta.TrackRemoved != 0 {
		t.Errorf("TrackRemoved=%d", delta.TrackRemoved)
	}
	if delta.TrackReactivated != 0 {
		t.Errorf("TrackReactivated=%d", delta.TrackReactivated)
	}
}

func TestTrackerMetrics_Delta_Positive(t *testing.T) {
	first := TrackerMetrics{
		TrackCreated:     5,
		TrackRemoved:     2,
		TrackReactivated: 1,
		MatchCount:       50,
		MissCount:        10,
		KalmanFailures:   3,
	}
	second := TrackerMetrics{
		TrackCreated:     10,
		TrackRemoved:     5,
		TrackReactivated: 3,
		MatchCount:       80,
		MissCount:        15,
		KalmanFailures:   5,
	}

	delta := second.Delta(first)
	if delta.TrackCreated != 5 {
		t.Errorf("TrackCreated delta=%d", delta.TrackCreated)
	}
	if delta.TrackRemoved != 3 {
		t.Errorf("TrackRemoved delta=%d", delta.TrackRemoved)
	}
	if delta.TrackReactivated != 2 {
		t.Errorf("TrackReactivated delta=%d", delta.TrackReactivated)
	}
	if delta.KalmanFailures != 2 {
		t.Errorf("KalmanFailures delta=%d", delta.KalmanFailures)
	}
}

func TestTrackerMetrics_Delta_ActiveTracksReflect(t *testing.T) {
	first := TrackerMetrics{ActiveTracks: 3}
	second := TrackerMetrics{ActiveTracks: 5}
	delta := second.Delta(first)
	// ActiveTracks 是瞬时值，不是累计值，在 Delta 中直接反映当前值
	if delta.ActiveTracks != 5 {
		t.Errorf("expected ActiveTracks=5 (current), got %d", delta.ActiveTracks)
	}
}

func TestTrackerMetrics_Delta_MatchRatePreserved(t *testing.T) {
	first := TrackerMetrics{MatchRate: 0.5}
	second := TrackerMetrics{MatchRate: 0.8}
	delta := second.Delta(first)
	// MatchRate 是比率，在 Delta 中直接反映当前值
	if delta.MatchRate != 0.8 {
		t.Errorf("expected MatchRate=0.8, got %f", delta.MatchRate)
	}
}

// ─── TrackerSnapshot ──────────────────────────────────

func TestTrackerSnapshot_Empty(t *testing.T) {
	snap := TrackerSnapshot{}
	if len(snap.Active) != 0 || len(snap.Lost) != 0 {
		t.Error("expected empty snapshot")
	}
}

func TestTrackerSnapshot_ActiveTracks(t *testing.T) {
	snap := TrackerSnapshot{
		Active: []TrackInfo{
			{ID: 1, State: TrackTracked, Score: 0.9, VX: 0.5, VY: 0.3},
			{ID: 2, State: TrackTracked, Score: 0.85, VX: 0.1, VY: 0.2},
		},
	}
	if len(snap.Active) != 2 {
		t.Fatalf("expected 2 active tracks, got %d", len(snap.Active))
	}
	if snap.Active[0].ID != 1 || snap.Active[1].ID != 2 {
		t.Error("active track IDs mismatch")
	}
}

// ─── DebuggableTracker 接口 ────────────────────────────

func TestDebuggableTrackerInterface(t *testing.T) {
	bt := NewByteTracker(DefaultConfig())
	var dt DebuggableTracker = bt
	snap := dt.Snapshot()
	if snap.Active == nil {
		t.Error("expected non-nil Active slice")
	}
	if snap.Lost == nil {
		t.Error("expected non-nil Lost slice")
	}
}
