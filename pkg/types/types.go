// Package types defines core data types.
package types

import (
	"image"
	"sync"
	"time"
)

// Detection is the generic rule/filter projection for detection-like outputs.
type Detection struct {
	ClassID        int             `json:"class_id"`
	ClassName      string          `json:"class_name"`
	Score          float32         `json:"score"`
	Box            image.Rectangle `json:"box"`
	Source         DetectionSource `json:"source,omitempty"`
	ScoreSemantics ScoreSemantics  `json:"score_semantics,omitempty"`
	TrackID        int             `json:"track_id,omitempty"`
	Mask           *image.Gray     `json:"mask,omitempty"`
	KeyPoints      []KeyPoint      `json:"keypoints,omitempty"`
	Corners        []Corner        `json:"corners,omitempty"`
	IsLive         bool            `json:"is_live,omitempty"`
	Attributes     map[string]any  `json:"attributes,omitempty"`
	ScenarioIDs    []string        `json:"scenario_ids,omitempty"`
}

func (d *Detection) GetBox() image.Rectangle       { return d.Box }
func (d *Detection) GetCorners() []Corner          { return d.Corners }
func (d *Detection) GetClassID() int               { return d.ClassID }
func (d *Detection) GetClassName() string          { return d.ClassName }
func (d *Detection) GetScore() float32             { return d.Score }
func (d *Detection) GetTrackID() int               { return d.TrackID }
func (d *Detection) GetScenarioIDs() []string      { return d.ScenarioIDs }
func (d *Detection) GetAttributes() map[string]any { return d.Attributes }
func (d *Detection) GetKeyPoints() []KeyPoint      { return d.KeyPoints }

type KeyPoint struct {
	X     int     `json:"x"`
	Y     int     `json:"y"`
	Score float32 `json:"score"`
}

type Corner struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type FrameData struct {
	ID        int64
	Data      []byte
	Width     int
	Height    int
	Timestamp time.Time
	Channels  int
}

type InferenceTask struct {
	ChannelID   string
	FrameID     int64
	ModelKey    string
	TaskType    string
	Frame       *FrameData
	Image       image.Image
	Timestamp   time.Time
	CaptureTime time.Time
	StreamPTS   time.Duration

	ROIOffset  image.Point
	IsROI      bool
	ROITrackID int

	// Anomaly context is populated only by SubmitAnomalyTask.
	AnomalyDeploymentBindingID      string
	AnomalyCameraID                 string
	AnomalyStreamID                 string
	AnomalyCaptureResolution        image.Point
	AnomalyDecodedResolution        image.Point
	AnomalyROIResolution            image.Point
	AnomalyROIPolicyHash            string
	AnomalyROIPolicyVersion         string
	AnomalyLightingProfile          string
	AnomalyEnvironment              string
	AnomalyFrameReceivedMonotonicNS int64
	AnomalyEnqueueMonotonicNS       int64
	AnomalyDecodeMonotonicNS        int64
	AnomalyTimeline                 *AnomalyFrameTimeline
}

type InferenceResult struct {
	ChannelID        string
	FrameID          int64
	ModelKey         string
	TaskType         string
	Detections       []*Detection
	ProcessTime      time.Duration
	Timestamp        time.Time
	FrameCaptureTime time.Time
	StreamPTS        time.Duration
	Error            error
	FrameWidth       int
	FrameHeight      int
	FPS              float64
	Events           []ROIEvent
	DrawConfig       map[string]any
	ActiveScenarios  []ScenarioInfo
	Anomaly          *AnomalySummary

	StageData map[string]any

	ROIOffset  image.Point
	IsROI      bool
	ROITrackID int
}

type ScenarioInfo struct {
	ID   string
	Name string
}

var inferenceResultPool = sync.Pool{
	New: func() any {
		return &InferenceResult{
			Detections: make([]*Detection, 0, 32),
		}
	},
}

func AcquireInferenceResult() *InferenceResult {
	r := inferenceResultPool.Get().(*InferenceResult)
	r.ChannelID = ""
	r.FrameID = 0
	r.ModelKey = ""
	r.TaskType = ""
	r.Detections = r.Detections[:0]
	r.ProcessTime = 0
	r.Timestamp = time.Time{}
	r.FrameCaptureTime = time.Time{}
	r.StreamPTS = 0
	r.Error = nil
	r.FrameWidth = 0
	r.FrameHeight = 0
	r.FPS = 0
	r.Events = nil
	r.DrawConfig = nil
	r.ActiveScenarios = nil
	r.StageData = nil
	r.Anomaly = nil
	r.ROIOffset = image.Point{}
	r.IsROI = false
	r.ROITrackID = 0
	return r
}

func ReleaseInferenceResult(r *InferenceResult) {
	if r == nil {
		return
	}
	clearDetectionSlice(r.Detections)
	for i := range r.Events {
		r.Events[i].Detection = nil
	}
	if r.Anomaly != nil {
		if cap(r.Anomaly.AnomalyMap) > 4096 {
			r.Anomaly.AnomalyMap = nil
		} else {
			clearAnomalyMap(r.Anomaly.AnomalyMap)
			r.Anomaly.AnomalyMap = r.Anomaly.AnomalyMap[:0]
		}
		r.Anomaly.Timeline = AnomalyFrameTimeline{}
	}
	r.Anomaly = nil
	r.ModelKey = ""
	if cap(r.Detections) > 128 {
		r.Detections = make([]*Detection, 0, 32)
	}
	r.Detections = r.Detections[:0]
	inferenceResultPool.Put(r)
}

func clearDetectionSlice(dets []*Detection) {
	for i := range dets {
		if dets[i] != nil {
			dets[i].Mask = nil
			dets[i].KeyPoints = nil
			dets[i].Corners = nil
			dets[i].Attributes = nil
			dets[i].ScenarioIDs = nil
		}
		dets[i] = nil
	}
}

func clearAnomalyMap(values []float32) {
	for i := range values {
		values[i] = 0
	}
}

type BoundingBox struct {
	X1, Y1 int
	X2, Y2 int
}

func (b BoundingBox) ToRect() image.Rectangle { return image.Rect(b.X1, b.Y1, b.X2, b.Y2) }
func (b BoundingBox) Center() (int, int)      { return (b.X1 + b.X2) / 2, (b.Y1 + b.Y2) / 2 }
func (b BoundingBox) Area() int               { return (b.X2 - b.X1) * (b.Y2 - b.Y1) }

func (b BoundingBox) IoU(other BoundingBox) float32 {
	interX1 := max(b.X1, other.X1)
	interY1 := max(b.Y1, other.Y1)
	interX2 := min(b.X2, other.X2)
	interY2 := min(b.Y2, other.Y2)

	if interX2 <= interX1 || interY2 <= interY1 {
		return 0
	}

	interArea := (interX2 - interX1) * (interY2 - interY1)
	area1 := b.Area()
	area2 := other.Area()
	unionArea := area1 + area2 - interArea

	return float32(interArea) / float32(unionArea)
}

type Track struct {
	ID          int
	ClassID     int
	Box         BoundingBox
	Hits        int
	Age         int
	LastSeen    time.Time
	LastPTS     time.Duration
	History     []BoundingBox
	IsLive      bool
	Attribute   map[string]any
	VX          float64
	VY          float64
	CaptureTime time.Time
}

type ROI struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Polygon  []image.Point  `json:"polygon"`
	Rules    []ROIRule      `json:"rules,omitempty"`
	Enabled  bool           `json:"enabled"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

func (r *ROI) GetID() string    { return r.ID }
func (r *ROI) GetName() string  { return r.Name }
func (r *ROI) GetEnabled() bool { return r.Enabled }

type ROIRule struct {
	Name    string                      `json:"name"`
	Type    string                      `json:"type"`
	Params  map[string]any              `json:"params,omitempty"`
	Enabled bool                        `json:"enabled"`
	Trigger func(*Detection, *ROI) bool `json:"-"`
}

type ROIEvent struct {
	ChannelID  string         `json:"channelId"`
	ROI        *ROI           `json:"roi,omitempty"`
	Detection  *Detection     `json:"detection,omitempty"`
	EventType  string         `json:"eventType"`
	Timestamp  time.Time      `json:"timestamp"`
	Priority   string         `json:"priority,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
	ScenarioID string         `json:"scenarioId,omitempty"`
}

type ChannelStatus struct {
	ID         string        `json:"id"`
	Source     string        `json:"source"`
	State      string        `json:"state"`
	Health     string        `json:"health"`
	FPS        float64       `json:"fps"`
	FrameCount int64         `json:"frameCount"`
	DropCount  int64         `json:"dropCount"`
	LastFrame  time.Time     `json:"lastFrame"`
	Uptime     time.Duration `json:"uptime"`
	Error      string        `json:"error,omitempty"`
	Online     bool          `json:"online"`
}

type Stats struct {
	Channels     map[string]*ChannelStatus `json:"channels"`
	TotalFPS     float64                   `json:"totalFPS"`
	TotalFrames  int64                     `json:"totalFrames"`
	TotalDrops   int64                     `json:"totalDrops"`
	InferenceFPS float64                   `json:"inferenceFPS"`
	AvgLatency   float64                   `json:"avgLatency"`
	QueueSize    int                       `json:"queueSize"`
	Uptime       time.Duration             `json:"uptime"`
}

type OverlayData struct {
	Detections  []*Detection
	FrameID     int64
	Timestamp   time.Time
	ExpireAt    time.Time
	FPS         float64
	FrameWidth  int
	FrameHeight int
	DrawConfig  map[string]any
}

type OverlayCache struct {
	mu       sync.RWMutex
	overlays map[string]*OverlayData
	hits     int64
	misses   int64
}

func NewOverlayCache() *OverlayCache {
	return &OverlayCache{
		overlays: make(map[string]*OverlayData),
	}
}

func (c *OverlayCache) Set(channelID string, overlay *OverlayData) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.overlays[channelID] = overlay
}

func (c *OverlayCache) Get(channelID string) *OverlayData {
	c.mu.RLock()
	data := c.overlays[channelID]
	c.mu.RUnlock()

	if data == nil {
		return nil
	}
	if !data.ExpireAt.IsZero() && time.Now().After(data.ExpireAt) {
		c.mu.Lock()
		c.misses++
		if d := c.overlays[channelID]; d != nil && !d.ExpireAt.IsZero() && time.Now().After(d.ExpireAt) {
			delete(c.overlays, channelID)
		}
		c.mu.Unlock()
		return nil
	}

	c.mu.Lock()
	c.hits++
	c.mu.Unlock()
	return data
}

func (c *OverlayCache) HitRatio() float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	total := c.hits + c.misses
	if total == 0 {
		return 0
	}
	return float64(c.hits) / float64(total)
}

func (c *OverlayCache) Stats() (hits, misses int64, ratio float64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hits, c.misses, c.HitRatio()
}

func (c *OverlayCache) Delete(channelID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.overlays, channelID)
}
