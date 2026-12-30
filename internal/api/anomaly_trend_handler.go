package api

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/DavidSche/raven-go/pkg/events"

	"github.com/gin-gonic/gin"
)

const anomalyTrendSchemaVersion = "anomaly-trend-v1"

const anomalyTrendEvidenceBoundary = "trends summarize recently published anomaly_score and anomaly_recovery audit events; " +
	"observe-only frames and non-event frames are not included and this is not per-frame score history or drift diagnosis"

// AnomalyTrendIdentity is the audit grouping used to prevent mixing score
// semantics across model artifacts, decision policies, or deployments.
type AnomalyTrendIdentity struct {
	ChannelID             string  `json:"channel_id"`
	ModelArtifactHash     string  `json:"model_artifact_hash"`
	DeploymentBindingID   string  `json:"deployment_binding_id"`
	ThresholdVersion      string  `json:"threshold_version"`
	DecisionPolicyVersion string  `json:"decision_policy_version"`
	RegionPolicyVersion   string  `json:"region_policy_version"`
	RuleType              string  `json:"rule_type"`
	RuleID                string  `json:"rule_id"`
	RuleVersion           string  `json:"rule_version"`
	Threshold             float64 `json:"threshold"`
}

// AnomalyTrendBucket is one fixed-duration aggregate.
type AnomalyTrendBucket struct {
	BucketStart    time.Time `json:"bucket_start"`
	AnomalyEvents  int       `json:"anomaly_events"`
	RecoveryEvents int       `json:"recovery_events"`
	ScoreMin       *float64  `json:"score_min,omitempty"`
	ScoreMax       *float64  `json:"score_max,omitempty"`
	ScoreMean      *float64  `json:"score_mean,omitempty"`
	ScoreLast      *float64  `json:"score_last,omitempty"`
	scoreCount     int
}

// AnomalyTrendSeries contains all sampled buckets for one audit identity.
type AnomalyTrendSeries struct {
	Identity          AnomalyTrendIdentity `json:"identity"`
	AnomalyEvents     int                  `json:"anomaly_events"`
	RecoveryEvents    int                  `json:"recovery_events"`
	InvalidScoreEvent int                  `json:"invalid_score_events"`
	Buckets           []AnomalyTrendBucket `json:"buckets"`
	bucketMap         map[time.Time]*AnomalyTrendBucket
}

// AnomalyTrendResponse explicitly marks the limited telemetry source so callers
// do not treat the recent event ring as immutable qualification history.
type AnomalyTrendResponse struct {
	SchemaVersion       string               `json:"schema_version"`
	GeneratedAt         time.Time            `json:"generated_at"`
	Source              string               `json:"source"`
	EvidenceBoundary    string               `json:"evidence_boundary"`
	BucketSeconds       int64                `json:"bucket_seconds"`
	EventLimit          int                  `json:"event_limit"`
	TotalAnomalyEvents  int                  `json:"total_anomaly_events"`
	TotalRecoveryEvents int                  `json:"total_recovery_events"`
	TotalInvalidScore   int                  `json:"total_invalid_score_events"`
	Series              []AnomalyTrendSeries `json:"series"`
}

func (h *Handler) AnomalyTrend(c *gin.Context) {
	if h.eventBus == nil {
		RespondOK(c, emptyAnomalyTrendResponse())
		return
	}

	limit, bucketSeconds, ok := parseAnomalyTrendQuery(c)
	if !ok {
		return
	}

	// RecentEvents is bounded by the bus itself; requesting more cannot create
	// the impression of a complete long-term history.
	anomalyEvents := h.eventBus.RecentEvents(limit)
	events := make([]*events.Event, 0, len(anomalyEvents))
	scenarioID := c.Query("scenario_id")
	channelID := c.Query("channel_id")
	for _, event := range anomalyEvents {
		if event == nil {
			continue
		}
		if scenarioID != "" && event.ScenarioID != scenarioID {
			continue
		}
		if channelID != "" && event.ChannelID != channelID {
			continue
		}
		events = append(events, event)
	}

	RespondOK(c, BuildAnomalyTrendResponse(events, limit, bucketSeconds))
}

func parseAnomalyTrendQuery(c *gin.Context) (int, int64, bool) {
	limit := 200
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			RespondError(c, http.StatusBadRequest, "INVALID_LIMIT", "limit must be between 1 and 200")
			return 0, 0, false
		}
		limit = parsed
	}

	bucketSeconds := int64(60)
	if raw := c.Query("bucket_seconds"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 || parsed > 86400 {
			RespondError(c, http.StatusBadRequest, "INVALID_BUCKET", "bucket_seconds must be between 1 and 86400")
			return 0, 0, false
		}
		bucketSeconds = parsed
	}
	return limit, bucketSeconds, true
}

func emptyAnomalyTrendResponse() AnomalyTrendResponse {
	return AnomalyTrendResponse{
		SchemaVersion:    anomalyTrendSchemaVersion,
		GeneratedAt:      time.Now().UTC(),
		Source:           "event_bus_recent_events",
		EvidenceBoundary: anomalyTrendEvidenceBoundary,
		BucketSeconds:    60,
		EventLimit:       200,
		Series:           []AnomalyTrendSeries{},
	}
}

// BuildAnomalyTrendResponse is exported for deterministic contract tests. It
// only consumes completed audit events and preserves an ascending time order.
func BuildAnomalyTrendResponse(items []*events.Event, eventLimit int, bucketSeconds int64) AnomalyTrendResponse {
	response := emptyAnomalyTrendResponse()
	response.GeneratedAt = time.Now().UTC()
	response.BucketSeconds = bucketSeconds
	response.EventLimit = eventLimit
	response.Series = []AnomalyTrendSeries{}

	seriesByIndex := make(map[string]int)
	for _, event := range items {
		if event == nil {
			continue
		}
		ruleType, isTrendEvent := anomalyTrendRuleType(event.Type)
		if !isTrendEvent {
			continue
		}

		identity := anomalyTrendIdentity(event, ruleType)
		key := anomalyTrendIdentityKey(identity)
		index, ok := seriesByIndex[key]
		if !ok {
			index = len(response.Series)
			seriesByIndex[key] = index
			response.Series = append(response.Series, AnomalyTrendSeries{
				Identity: identity,
				Buckets:  []AnomalyTrendBucket{},
			})
		}
		series := &response.Series[index]
		bucketStart := event.Timestamp.UTC().Truncate(time.Duration(bucketSeconds) * time.Second)
		bucket := series.bucketFor(bucketStart)

		score, valid := anomalyTrendScore(event)
		if !valid {
			series.InvalidScoreEvent++
			response.TotalInvalidScore++
		} else {
			bucket.observeScore(score)
		}
		if event.Type == events.EventType("anomaly_score") {
			series.AnomalyEvents++
			response.TotalAnomalyEvents++
			bucket.AnomalyEvents++
		} else {
			series.RecoveryEvents++
			response.TotalRecoveryEvents++
			bucket.RecoveryEvents++
		}
	}

	for index := range response.Series {
		response.Series[index].finalizeBuckets()
	}
	sort.Slice(response.Series, func(left, right int) bool {
		return anomalyTrendIdentityKey(response.Series[left].Identity) <
			anomalyTrendIdentityKey(response.Series[right].Identity)
	})
	return response
}

func (s *AnomalyTrendSeries) bucketFor(start time.Time) *AnomalyTrendBucket {
	bucket, ok := s.bucketMap[start]
	if !ok {
		bucket = &AnomalyTrendBucket{BucketStart: start}
		if s.bucketMap == nil {
			s.bucketMap = make(map[time.Time]*AnomalyTrendBucket)
		}
		s.bucketMap[start] = bucket
	}
	return bucket
}

func (b *AnomalyTrendBucket) observeScore(score float64) {
	if b.ScoreMin == nil || score < *b.ScoreMin {
		minScore := score
		b.ScoreMin = &minScore
	}
	if b.ScoreMax == nil || score > *b.ScoreMax {
		maxScore := score
		b.ScoreMax = &maxScore
	}
	if b.ScoreLast == nil {
		lastScore := score
		b.ScoreLast = &lastScore
	}
	if b.ScoreMean == nil {
		meanScore := score
		b.ScoreMean = &meanScore
	} else {
		newMean := (*b.ScoreMean*float64(b.scoreCount) + score) / float64(b.scoreCount+1)
		b.ScoreMean = &newMean
	}
	b.scoreCount++
}

func (s *AnomalyTrendSeries) finalizeBuckets() {
	buckets := make([]AnomalyTrendBucket, 0, len(s.bucketMap))
	for _, bucket := range s.bucketMap {
		buckets = append(buckets, *bucket)
	}
	sort.Slice(buckets, func(left, right int) bool {
		return buckets[left].BucketStart.Before(buckets[right].BucketStart)
	})
	s.Buckets = buckets
}

func anomalyTrendRuleType(eventType events.EventType) (string, bool) {
	switch eventType {
	case events.EventType("anomaly_score"):
		return "anomaly_score", true
	case events.EventType("anomaly_recovery"):
		return "anomaly_recovery", true
	default:
		return "", false
	}
}

func anomalyTrendIdentity(event *events.Event, ruleType string) AnomalyTrendIdentity {
	attrs := event.Attributes
	return AnomalyTrendIdentity{
		ChannelID:             event.ChannelID,
		ModelArtifactHash:     anomalyTrendString(attrs, "model_artifact_hash"),
		DeploymentBindingID:   anomalyTrendString(attrs, "deployment_binding_id"),
		ThresholdVersion:      anomalyTrendString(attrs, "threshold_version"),
		DecisionPolicyVersion: anomalyTrendString(attrs, "decision_policy_version"),
		RegionPolicyVersion:   anomalyTrendString(attrs, "region_policy_version"),
		RuleType:              ruleType,
		RuleID:                anomalyTrendString(attrs, "rule_id"),
		RuleVersion:           anomalyTrendString(attrs, "rule_version"),
		Threshold:             anomalyTrendFloat(attrs, "threshold"),
	}
}

func anomalyTrendIdentityKey(identity AnomalyTrendIdentity) string {
	return identity.ChannelID + "\x1f" + identity.ModelArtifactHash + "\x1f" +
		identity.DeploymentBindingID + "\x1f" + identity.ThresholdVersion + "\x1f" +
		identity.DecisionPolicyVersion + "\x1f" + identity.RegionPolicyVersion + "\x1f" +
		identity.RuleType + "\x1f" + identity.RuleID + "\x1f" + identity.RuleVersion
}

func anomalyTrendScore(event *events.Event) (float64, bool) {
	if event.Attributes == nil {
		return 0, false
	}
	if _, ok := event.Attributes["anomaly_score"]; !ok {
		return 0, false
	}
	score := anomalyTrendFloat(event.Attributes, "anomaly_score")
	return score, score >= 0
}

func anomalyTrendString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	if value, ok := attrs[key].(string); ok {
		return value
	}
	return ""
}

func anomalyTrendFloat(attrs map[string]any, key string) float64 {
	if attrs == nil {
		return 0
	}
	switch value := attrs[key].(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	case int:
		return float64(value)
	case int64:
		return float64(value)
	default:
		return 0
	}
}
