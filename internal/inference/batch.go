package inference

import (
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// processBatchWithEngine submits tasks to a batch engine. When true is
// returned, every task (including nil-image tasks) has been sent. When false
// is returned, no task has been sent and the caller must fall back to the
// single-frame path.
func (w *Worker) processBatchWithEngine(engine BatchEngine, tasks []*types.InferenceTask) bool {
	images := make([]image.Image, 0, len(tasks))
	validTasks := make([]*types.InferenceTask, 0, len(tasks))
	nilImageTasks := make([]*types.InferenceTask, 0)

	for _, task := range tasks {
		if task.Image == nil && task.Frame == nil {
			nilImageTasks = append(nilImageTasks, task)
			continue
		}
		if task.Image != nil {
			images = append(images, task.Image)
			validTasks = append(validTasks, task)
		}
	}

	if len(validTasks) <= 1 {
		return false
	}

	start := time.Now()
	results, err := w.safePredictBatch(engine, images)
	elapsed := time.Since(start)
	if err != nil {
		if shouldDisableBatchInference(err) {
			w.batchDisabled = true
			w.log.Warnw("batch inference disabled for current worker",
				"reason", "model only supports fixed batch=1",
				"batchSize", len(validTasks),
				"error", err,
			)
		}
		w.log.Warnw("batch inference prediction failed",
			"batchSize", len(validTasks),
			"error", err,
		)
		return false
	}
	if len(results) != len(validTasks) {
		w.log.Warnw("batch inference result size mismatch",
			"batchSize", len(validTasks),
			"resultSize", len(results),
		)
		return false
	}

	for _, task := range nilImageTasks {
		w.log.Warnw("empty frame in batch inference task", "channelID", task.ChannelID, "frameID", task.FrameID)
		r := types.AcquireInferenceResult()
		r.ChannelID = task.ChannelID
		r.FrameID = task.FrameID
		r.ModelKey = task.ModelKey
		r.TaskType = task.TaskType
		r.StreamPTS = task.StreamPTS
		r.Error = fmt.Errorf("empty frame")
		r.Timestamp = time.Now()
		w.sendResult(r)
	}

	perItemElapsed := elapsed / time.Duration(len(validTasks))
	for i, task := range validTasks {
		detections := results[i]
		w.frameCount++

		if w.frameCount%w.logInterval == 0 {
			w.log.Debugw("batch inference result",
				"channelID", task.ChannelID,
				"frameID", task.FrameID,
				"batchSize", len(validTasks),
				"detectionCount", len(detections),
				"elapsed", perItemElapsed.String(),
				"batchElapsed", elapsed.String(),
			)
		}

		bounds := task.Image.Bounds()
		r := types.AcquireInferenceResult()
		r.ChannelID = task.ChannelID
		r.FrameID = task.FrameID
		r.ModelKey = task.ModelKey
		r.TaskType = task.TaskType
		r.Detections = detections
		r.ProcessTime = perItemElapsed
		r.Timestamp = time.Now()
		r.FrameCaptureTime = task.CaptureTime
		r.StreamPTS = task.StreamPTS
		r.FrameWidth = bounds.Dx()
		r.FrameHeight = bounds.Dy()
		r.ROIOffset = task.ROIOffset
		r.IsROI = task.IsROI
		r.ROITrackID = task.ROITrackID
		w.sendResult(r)
	}

	return true
}
