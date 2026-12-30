// Package stages defines data types for inter-stage communication.
//
// These types are used by the AIDataBus, ROI stages, and scenario layer.
// They are intentionally kept in a separate package so that future stage
// implementations can import them without creating a circular dependency
// on the root pipeline package.
//
// Dependency direction: stages → (none, pure data types)
package stages

import (
	"fmt"
	"image"
	"time"
)

// StageData is the envelope for data published to the AIDataBus.
type StageData struct {
	ChannelID string
	TaskType  string
	FrameID   int64
	Timestamp time.Time
	StreamPTS time.Duration

	Objects []*DetectedObject
	Regions []*DetectedRegion
	Texts   []*OCRText

	Metadata map[string]string
}

// DetectedObject represents a detected object in a frame.
type DetectedObject struct {
	Label   string
	Box     image.Rectangle
	Score   float32
	TrackID int64
}

// DetectedRegion represents a detected region within an ROI crop.
type DetectedRegion struct {
	Label      string
	Box        image.Rectangle
	Score      float32
	TrackID    int64
	SourceTask string
}

// OCRText represents an OCR detection result.
type OCRText struct {
	Text  string
	Box   image.Rectangle
	Score float32
}

// Validate checks that the StageData has required fields.
func (data *StageData) Validate() error {
	if data == nil {
		return fmt.Errorf("StageData is nil")
	}
	if data.ChannelID == "" {
		return fmt.Errorf("StageData.ChannelID is empty")
	}
	if data.TaskType == "" {
		return fmt.Errorf("StageData.TaskType is empty")
	}
	if data.Metadata != nil {
		for k, v := range data.Metadata {
			if len(k) > 64 {
				return fmt.Errorf("Metadata key too long: %s", k)
			}
			if len(v) > 1024 {
				return fmt.Errorf("Metadata[%s] value too long: %d bytes", k, len(v))
			}
		}
	}
	return nil
}

// StageDataFromRegions creates a StageData from detected regions.
func StageDataFromRegions(channelID string, taskType string, frameID int64, streamPTS time.Duration, regions []*DetectedRegion) *StageData {
	return &StageData{
		ChannelID: channelID,
		TaskType:  taskType,
		FrameID:   frameID,
		Timestamp: time.Now(),
		StreamPTS: streamPTS,
		Regions:   regions,
	}
}
