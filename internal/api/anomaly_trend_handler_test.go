package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/events"

	"github.com/gin-gonic/gin"
)

type trendEventBusStub struct{}

func (trendEventBusStub) Publish(*events.Event)                {}
func (trendEventBusStub) Subscribe(events.EventHandler) uint64 { return 1 }
func (trendEventBusStub) SubscribeWithFilter(events.EventHandler, events.EventFilter) uint64 {
	return 1
}
func (trendEventBusStub) Unsubscribe(uint64) {}
func (trendEventBusStub) Metrics() events.BusMetrics {
	return events.BusMetrics{}
}
func (trendEventBusStub) RecentEvents(int) []*events.Event { return nil }
func (trendEventBusStub) Stop()                            {}

func TestBuildAnomalyTrendResponseGroupsAndAggregatesAuditEvents(t *testing.T) {
	base := time.Date(2026, time.September, 27, 10, 30, 15, 0, time.UTC)
	identityAttrs := map[string]any{
		"model_artifact_hash":         "hash-a",
		"deployment_binding_id":       "deployment-a",
		"threshold":                   0.045,
		"threshold_version":           "thr-a",
		"decision_policy_version":     "policy-a",
		"region_policy_version":       "region-a",
		"rule_id":                     "anomaly_score",
		"rule_version":                "v1",
		"consecutive_frames":          3,
		"consecutive_frames_required": 3,
		"alert_cooldown_seconds":      30,
		"region_count":                2,
		"observe_only":                false,
	}
	scoreAttrs := make(map[string]any, len(identityAttrs)+1)
	for key, value := range identityAttrs {
		scoreAttrs[key] = value
	}
	scoreAttrs["anomaly_score"] = 0.12
	recoveryAttrs := make(map[string]any, len(identityAttrs)+1)
	for key, value := range identityAttrs {
		recoveryAttrs[key] = value
	}
	recoveryAttrs["anomaly_score"] = 0.08
	recoveryAttrs["recovery_frames"] = 2
	recoveryAttrs["recovery_frames_required"] = 2
	otherAttrs := make(map[string]any, len(identityAttrs)+1)
	for key, value := range identityAttrs {
		otherAttrs[key] = value
	}
	otherAttrs["model_artifact_hash"] = "hash-b"
	otherAttrs["anomaly_score"] = 0.22

	got := BuildAnomalyTrendResponse([]*events.Event{
		{Type: events.EventType("other"), Timestamp: base, Attributes: otherAttrs},
		{Type: events.EventType("anomaly_score"), Timestamp: base, Attributes: otherAttrs},
		{Type: events.EventType("anomaly_score"), Timestamp: base, Attributes: otherAttrs},
		{Type: events.EventType("anomaly_recovery"), Timestamp: base.Add(time.Second), Attributes: otherAttrs},
		{Type: events.EventType("anomaly_score"), Timestamp: base.Add(2 * time.Second), Attributes: scoreAttrs},
		{Type: events.EventType("anomaly_recovery"), Timestamp: base.Add(3 * time.Second), Attributes: recoveryAttrs},
		{Type: events.EventType("anomaly_score"), Timestamp: base.Add(90 * time.Second), Attributes: otherAttrs},
	}, 200, 60)

	if got.SchemaVersion != "anomaly-trend-v1" || got.Source != "event_bus_recent_events" {
		t.Fatalf("unexpected response contract: %+v", got)
	}
	if got.TotalAnomalyEvents != 4 || got.TotalRecoveryEvents != 2 {
		t.Fatalf("unexpected totals: anomalies=%d recoveries=%d", got.TotalAnomalyEvents, got.TotalRecoveryEvents)
	}
	if len(got.Series) != 4 {
		t.Fatalf("series count = %d, want 4 (score/recovery per identity)", len(got.Series))
	}

	seriesFor := func(hash, ruleType string) AnomalyTrendSeries {
		for _, series := range got.Series {
			if series.Identity.ModelArtifactHash == hash && series.Identity.RuleType == ruleType {
				return series
			}
		}
		t.Fatalf("missing trend series for %s/%s", hash, ruleType)
		return AnomalyTrendSeries{}
	}

	first := seriesFor("hash-a", "anomaly_recovery")
	if first.AnomalyEvents != 0 || first.RecoveryEvents != 1 || len(first.Buckets) != 1 {
		t.Fatalf("unexpected first identity aggregation: %+v", first)
	}
	if first.Identity.RuleID != "anomaly_score" || first.Identity.RuleVersion != "v1" {
		t.Fatalf("rule identity not propagated to trend series: %+v", first.Identity)
	}
	if first.Buckets[0].BucketStart != base.Truncate(time.Minute) {
		t.Fatalf("bucket start = %v, want %v", first.Buckets[0].BucketStart, base.Truncate(time.Minute))
	}

	scoreA := seriesFor("hash-a", "anomaly_score")
	if scoreA.AnomalyEvents != 1 || len(scoreA.Buckets) != 1 || scoreA.Buckets[0].ScoreLast == nil || *scoreA.Buckets[0].ScoreLast != 0.12 {
		t.Fatalf("unexpected hash-a score trend: %+v", scoreA)
	}

	scoreB := seriesFor("hash-b", "anomaly_score")
	if scoreB.AnomalyEvents != 3 || len(scoreB.Buckets) != 2 {
		t.Fatalf("unexpected hash-b score event counts: %+v", scoreB)
	}
	if scoreB.Buckets[0].AnomalyEvents != 2 || scoreB.Buckets[0].ScoreMin == nil || *scoreB.Buckets[0].ScoreMin != 0.22 {
		t.Fatalf("unexpected first score bucket: %+v", scoreB.Buckets[0])
	}
	if scoreB.Buckets[1].AnomalyEvents != 1 {
		t.Fatalf("unexpected second score bucket: %+v", scoreB.Buckets[1])
	}

	recoveryB := seriesFor("hash-b", "anomaly_recovery")
	if recoveryB.AnomalyEvents != 0 || recoveryB.RecoveryEvents != 1 {
		t.Fatalf("unexpected hash-b recovery event counts: %+v", recoveryB)
	}
}

func TestBuildAnomalyTrendResponseCountsMissingScoreAsInvalid(t *testing.T) {
	got := BuildAnomalyTrendResponse([]*events.Event{
		{Type: events.EventType("anomaly_score"), Timestamp: time.Now().UTC(), Attributes: nil},
	}, 200, 60)

	if got.TotalAnomalyEvents != 1 || got.TotalInvalidScore != 1 {
		t.Fatalf("totals anomalies=%d invalid=%d, want 1/1", got.TotalAnomalyEvents, got.TotalInvalidScore)
	}
	if len(got.Series) != 1 || got.Series[0].InvalidScoreEvent != 1 {
		t.Fatalf("unexpected series: %+v", got.Series)
	}
}
func TestAnomalyTrendHandlerUsesEmptyContractWhenBusUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(&config.Config{}, nil, nil, nil, nil, nil, nil)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/events/anomaly-trend", nil)

	handler.AnomalyTrend(c)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var envelope struct {
		Data AnomalyTrendResponse `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if envelope.Data.SchemaVersion != "anomaly-trend-v1" || envelope.Data.EventLimit != 200 || envelope.Data.Series == nil {
		t.Fatalf("unexpected empty trend response: %+v", envelope.Data)
	}
	if envelope.Data.EvidenceBoundary == "" {
		t.Fatal("empty response must retain evidence boundary")
	}
}

func TestAnomalyTrendHandlerWithEventBusStub(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := NewHandler(&config.Config{}, nil, nil, nil, nil, trendEventBusStub{}, nil)
	router.GET("/api/v1/events/anomaly-trend", handler.AnomalyTrend)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/events/anomaly-trend?limit=50&bucket_seconds=300", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/events/anomaly-trend?limit=0", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/events/anomaly-trend?bucket_seconds=86401", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid bucket status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}
