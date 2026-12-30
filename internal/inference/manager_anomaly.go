package inference

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// SubmitAnomalyTask is the only production admission path for anomaly models.
// The caller supplies the complete frame and deployment context; inference
// never reconstructs context from mutable channel state.
func (m *Manager) SubmitAnomalyTask(req *types.AnomalyTaskRequest) error {
	err := m.submitAnomalyTask(req)
	if err != nil {
		metrics.RecordAnomalyTaskRejected(anomalyRejectionReason(err))
	}
	return err
}

func (m *Manager) submitAnomalyTask(req *types.AnomalyTaskRequest) error {
	if req == nil {
		return fmt.Errorf("anomaly task request is nil")
	}
	if req.Image == nil {
		return fmt.Errorf("%w: image is nil", types.ErrAnomalyDirectPredictUnsupported)
	}
	if req.ChannelID == "" || req.FrameID <= 0 || req.Context.DeploymentBindingID == "" || req.Context.StreamID == "" {
		return fmt.Errorf("%w: channel, frame, deployment binding and stream IDs are required", types.ErrAnomalyDirectPredictUnsupported)
	}
	if req.IsROI || req.ROIOffset != (image.Point{}) {
		return fmt.Errorf("%w: anomaly v1 accepts full-frame tasks only", types.ErrAnomalyDirectPredictUnsupported)
	}
	if req.FrameReceivedMonotonicNS == 0 || req.DecodeMonotonicNS == 0 {
		return fmt.Errorf("%w: frame received and decode monotonic timestamps are required", types.ErrAnomalyDirectPredictUnsupported)
	}
	if req.Context.ROIPolicyHash == "" || req.Context.ROIPolicyVersion == "" {
		return fmt.Errorf("%w: ROI policy identity is required", types.ErrAnomalyDirectPredictUnsupported)
	}

	modelKey := req.ModelKey
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	modelCfg, err := m.GetModelConfig(modelKey)
	if err != nil {
		return fmt.Errorf("anomaly model %s not found: %w", modelKey, err)
	}
	if modelCfg.Task != "anomaly" {
		return fmt.Errorf("model %s has task %q, expected anomaly", modelKey, modelCfg.Task)
	}

	bounds := req.Image.Bounds().Size()
	if bounds.X <= 0 || bounds.Y <= 0 {
		return fmt.Errorf("%w: image has non-positive bounds", types.ErrAnomalyDirectPredictUnsupported)
	}
	if req.Context.DecodedResolution != bounds || req.Context.ROIResolution != bounds {
		return fmt.Errorf("%w: decoded/ROI resolution must equal image bounds %v (got decoded=%v roi=%v)",
			types.ErrAnomalyDirectPredictUnsupported, bounds, req.Context.DecodedResolution, req.Context.ROIResolution)
	}
	if req.Context.CaptureResolution.X <= 0 || req.Context.CaptureResolution.Y <= 0 {
		return fmt.Errorf("%w: capture resolution is required", types.ErrAnomalyDirectPredictUnsupported)
	}

	task := &types.InferenceTask{
		ChannelID:                       req.ChannelID,
		FrameID:                         req.FrameID,
		ModelKey:                        modelKey,
		TaskType:                        "anomaly",
		Image:                           req.Image,
		Timestamp:                       time.Now(),
		CaptureTime:                     req.CaptureTime,
		StreamPTS:                       req.StreamPTS,
		AnomalyDeploymentBindingID:      req.Context.DeploymentBindingID,
		AnomalyCameraID:                 req.Context.CameraID,
		AnomalyStreamID:                 req.Context.StreamID,
		AnomalyCaptureResolution:        req.Context.CaptureResolution,
		AnomalyDecodedResolution:        req.Context.DecodedResolution,
		AnomalyROIResolution:            req.Context.ROIResolution,
		AnomalyROIPolicyHash:            req.Context.ROIPolicyHash,
		AnomalyROIPolicyVersion:         req.Context.ROIPolicyVersion,
		AnomalyLightingProfile:          req.Context.LightingProfile,
		AnomalyEnvironment:              req.Context.Environment,
		AnomalyFrameReceivedMonotonicNS: req.FrameReceivedMonotonicNS,
		AnomalyEnqueueMonotonicNS:       monotonicNow(),
		AnomalyDecodeMonotonicNS:        req.DecodeMonotonicNS,
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()
	if !exists {
		return fmt.Errorf("anomaly model %s not loaded", modelKey)
	}

	if m.scheduler != nil {
		m.scheduler.Push(&scheduler.ScheduledTask{
			InferenceTask: task,
			ModelKey:      modelKey,
		})
		return nil
	}

	return pool.Next().Submit(task)
}

func anomalyRejectionReason(err error) string {
	if err == nil {
		return "none"
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "request is nil"):
		return "nil_request"
	case strings.Contains(message, "image is nil"):
		return "nil_image"
	case strings.Contains(message, "IDs are required"):
		return "incomplete_context"
	case strings.Contains(message, "full-frame"):
		return "roi_unsupported"
	case strings.Contains(message, "monotonic"):
		return "missing_clock"
	case strings.Contains(message, "ROI policy identity"):
		return "missing_roi_policy"
	case strings.Contains(message, "not found"):
		return "model_not_found"
	case strings.Contains(message, "expected anomaly"):
		return "model_not_anomaly"
	case strings.Contains(message, "image bounds"):
		return "geometry_mismatch"
	case strings.Contains(message, "capture resolution"):
		return "missing_capture_resolution"
	case strings.Contains(message, "not loaded"):
		return "model_not_loaded"
	case strings.Contains(message, "queue full"):
		return "queue_full"
	default:
		return "unknown"
	}
}
