package inference

import (
	"fmt"
	"image"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// AnomalyPrediction carries the frozen frame-level semantic result together
// with its rule-interface projection.
type AnomalyPrediction struct {
	Summary    *types.AnomalySummary
	Detections []*types.Detection
}

// AnomalyEngine extends Engine with the single-frame anomaly boundary.
type AnomalyEngine interface {
	Engine
	PredictAnomaly(img image.Image, ctx anomaly.AnomalyRuntimeContext) (*anomaly.AnomalyResult, error)
}

type AnomalyWarmupEngine interface {
	WarmupAnomaly(modelCfg *config.ModelConfig) error
}

type AnomalyTaskPredictor interface {
	PredictAnomalyTask(task *types.InferenceTask) (*AnomalyPrediction, error)
}

// AnomalyBatchEngine is intentionally unimplemented by anomaly v1.
type AnomalyBatchEngine interface {
	AnomalyEngine
	PredictAnomalyBatch(items []anomaly.AnomalyBatchItem) ([]*anomaly.AnomalyResult, error)
}

type anomalyEngineAdapter struct {
	predictor anomaly.AnomalyPredictor
	config    anomaly.Config
}

func NewAnomalyPredictorAdapter(predictor anomaly.AnomalyPredictor, cfg anomaly.Config) AnomalyEngine {
	return &anomalyEngineAdapter{predictor: predictor, config: cfg}
}

func (a *anomalyEngineAdapter) Predict(image.Image) ([]*types.Detection, error) {
	return nil, types.ErrAnomalyDirectPredictUnsupported
}

func (a *anomalyEngineAdapter) PredictAnomalyTask(task *types.InferenceTask) (*AnomalyPrediction, error) {
	runtimeCtx, err := newAnomalyRuntimeContext(task)
	if err != nil {
		return nil, err
	}
	result, err := a.predictor.PredictAnomaly(task.Image, runtimeCtx)
	if err != nil {
		return nil, err
	}
	return newAnomalyPrediction(task, result, a.config), nil
}

func (a *anomalyEngineAdapter) PredictAnomaly(img image.Image, ctx anomaly.AnomalyRuntimeContext) (*anomaly.AnomalyResult, error) {
	if a.predictor == nil {
		return nil, fmt.Errorf("anomaly predictor is not initialized")
	}
	return a.predictor.PredictAnomaly(img, ctx)
}

func (a *anomalyEngineAdapter) WarmupAnomaly(modelCfg *config.ModelConfig) error {
	if modelCfg == nil {
		return fmt.Errorf("anomaly warmup failed: model config is nil")
	}
	if modelCfg.AnomalyContext == nil {
		return fmt.Errorf("%w: anomaly_context is required for warmup", types.ErrAnomalyDirectPredictUnsupported)
	}
	decoded := a.config.CalibrationContext.DecodedResolution
	if decoded.X <= 0 || decoded.Y <= 0 {
		return fmt.Errorf("anomaly warmup failed: invalid calibrated decoded resolution %v", decoded)
	}
	img := image.NewRGBA(image.Rect(0, 0, decoded.X, decoded.Y))
	ctx := anomaly.AnomalyRuntimeContext{
		DeploymentBindingID:      modelCfg.AnomalyContext.DeploymentBindingID,
		CameraID:                 a.config.CalibrationContext.CameraID,
		StreamID:                 modelCfg.AnomalyContext.StreamID,
		CaptureResolution:        a.config.CalibrationContext.CaptureResolution,
		DecodedResolution:        decoded,
		ROIResolution:            decoded,
		ROIPolicyHash:            a.config.CalibrationContext.ROIPolicyHash,
		ROIPolicyVersion:         a.config.CalibrationContext.ROIPolicyVersion,
		LightingProfile:          a.config.CalibrationContext.LightingProfile,
		Environment:              a.config.CalibrationContext.Environment,
		FrameReceivedMonotonicNS: 1,
		DecodeMonotonicNS:        1,
	}
	_, err := a.predictor.PredictAnomaly(img, ctx)
	return err
}

func (a *anomalyEngineAdapter) Destroy() {
	if a.predictor != nil {
		a.predictor.Destroy()
	}
}

func (a *anomalyEngineAdapter) MaxBatchSupport() int { return 1 }

func newAnomalyRuntimeContext(task *types.InferenceTask) (anomaly.AnomalyRuntimeContext, error) {
	if task == nil {
		return anomaly.AnomalyRuntimeContext{}, fmt.Errorf("anomaly task is nil")
	}
	if task.Image == nil {
		return anomaly.AnomalyRuntimeContext{}, fmt.Errorf("anomaly image is nil")
	}
	if task.AnomalyFrameReceivedMonotonicNS == 0 || task.AnomalyDecodeMonotonicNS == 0 {
		return anomaly.AnomalyRuntimeContext{}, fmt.Errorf("%w: frame received and decode monotonic timestamps are required", types.ErrAnomalyDirectPredictUnsupported)
	}
	return anomaly.AnomalyRuntimeContext{
		DeploymentBindingID:      task.AnomalyDeploymentBindingID,
		CameraID:                 task.AnomalyCameraID,
		StreamID:                 task.AnomalyStreamID,
		CaptureResolution:        task.AnomalyCaptureResolution,
		DecodedResolution:        task.AnomalyDecodedResolution,
		ROIResolution:            task.AnomalyROIResolution,
		ROIPolicyHash:            task.AnomalyROIPolicyHash,
		ROIPolicyVersion:         task.AnomalyROIPolicyVersion,
		LightingProfile:          task.AnomalyLightingProfile,
		Environment:              task.AnomalyEnvironment,
		FrameReceivedMonotonicNS: uint64(task.AnomalyFrameReceivedMonotonicNS),
		DecodeMonotonicNS:        uint64(task.AnomalyDecodeMonotonicNS),
	}, nil
}

func newAnomalyPrediction(task *types.InferenceTask, result *anomaly.AnomalyResult, cfg anomaly.Config) *AnomalyPrediction {
	summary := &types.AnomalySummary{
		Score:                 result.Score,
		ScoreSemantics:        types.ScoreSemantics(result.ScoreSemantics),
		IsAnomalous:           result.IsAnomalous,
		Threshold:             cfg.ScoreThreshold,
		ThresholdVersion:      result.ThresholdVersion,
		ModelArtifactHash:     cfg.ModelSpec,
		DeploymentBindingID:   task.AnomalyDeploymentBindingID,
		RegionPolicyVersion:   result.RegionPolicyVersion,
		DecisionPolicyVersion: result.DecisionPolicyVersion,
		ObserveOnly:           result.ObserveOnly,
		RegionCount:           len(result.Regions),
		MapSourceWidth:        result.MapSourceWidth,
		MapSourceHeight:       result.MapSourceHeight,
		MapDownsample:         result.MapDownsample,
		AnomalyMap:            append([]float32(nil), result.AnomalyMap...),
		Timeline:              types.AnomalyFrameTimeline{FrameID: task.FrameID, CaptureTime: task.CaptureTime, StreamPTS: task.StreamPTS},
	}
	if len(result.AnomalyMap) > 0 {
		summary.MapWidth = result.MapWidth
		summary.MapHeight = result.MapHeight
	}

	prediction := &AnomalyPrediction{
		Summary:    summary,
		Detections: make([]*types.Detection, 0, len(result.Regions)),
	}

	for i := range result.Regions {
		region := result.Regions[i]
		traceID := fmt.Sprintf("%s:%s:%s:%d:%d",
			task.AnomalyDeploymentBindingID,
			task.AnomalyCameraID,
			task.AnomalyStreamID,
			task.FrameID,
			i,
		)
		det := &types.Detection{
			ClassID:        0,
			ClassName:      "anomaly",
			Score:          region.PeakScore,
			Box:            region.Box,
			Source:         types.DetectionSourceAnomaly,
			ScoreSemantics: types.ScoreSemanticsAnomalyPeak,
			Attributes: map[string]any{
				"region_trace_id":   traceID,
				"anomaly_mean":      region.MeanScore,
				"anomaly_area":      region.Area,
				"anomaly_coverage":  region.Coverage,
				"region_index":      i,
				"threshold_version": result.ThresholdVersion,
			},
		}
		prediction.Detections = append(prediction.Detections, det)
	}

	summary.ProjectionStats = types.AnomalyProjectionStats{
		DetectedRegionCount:  len(result.Regions),
		ProjectedRegionCount: len(prediction.Detections),
	}
	return prediction
}
