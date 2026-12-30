// Package scenario provides the scenario management layer.
package scenario

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// InferenceService abstracts the inference manager capabilities used by
// scenario.Manager, ChannelRuntime, and TaskPipeline.
type InferenceService interface {
	SubmitTaskWithModel(channelID string, frameID int64, img image.Image, modelKey string, taskType string, captureTime time.Time, streamPTS time.Duration) error
	SubmitROITask(channelID string, frameID int64, img image.Image, modelKey string, taskType string, captureTime time.Time, streamPTS time.Duration, roiOffset image.Point, roiTrackID int) error
	SubmitAnomalyTask(req *types.AnomalyTaskRequest) error
	RegisterChannelCallbackWithID(channelID string, callbackID string, callback func(*types.InferenceResult), modelKey string)
	UnregisterChannelCallbackByID(channelID string, callbackID string, modelKey string)
	RegisterSchedulerChannel(channelID string)
	UnregisterSchedulerChannel(channelID string)
	GetLoadController() *scheduler.LoadController
	GetModelConfig(modelKey string) (*config.ModelConfig, error)
	ListModels() []string
}
