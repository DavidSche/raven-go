package dsl

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

type ROIProvider interface {
	GetAllRegionsAsROIRegion() []ROIRegion
	GetAllLinesAsROILine() []ROILine
	IsPointInROI(normX, normY float64, roiID string) bool
	GetRegionName(roiID string) string
}

type ROIRegion interface {
	GetID() string
	GetName() string
	GetEnabled() bool
}

type SimpleROIRegion struct {
	ID      string
	Name    string
	Enabled bool
}

func (r *SimpleROIRegion) GetID() string    { return r.ID }
func (r *SimpleROIRegion) GetName() string  { return r.Name }
func (r *SimpleROIRegion) GetEnabled() bool { return r.Enabled }

type ROILine interface {
	GetID() string
	Direction(prevX, prevY, currX, currY float64) string
}

type TimelineStore interface {
	QueryTemporal(channelID string, centerPTS time.Duration, window time.Duration) *TemporalResult
	LatestModelResult(channelID string, modelKey string) *ModelResult
}

type ModelResult struct {
	ModelKey    string
	FrameID     int64
	Detections  []*types.Detection
	ProcessTime time.Duration
	StreamPTS   time.Duration
}

type TemporalResult struct {
	DetectResult *ModelResult
	SegResult    *ModelResult
	OCRResult    *ModelResult
	PoseResult   *ModelResult
}

type RuleContext struct {
	ChannelID     string
	FrameID       int64
	StreamPTS     time.Duration
	Frame         image.Image
	Timestamp     time.Time
	TimelineStore TimelineStore
}

type RuleEvent struct {
	EventType  string
	ROI        ROIRegion
	Detection  *types.Detection
	TrackID    int
	Duration   time.Duration
	Attributes map[string]any
}
