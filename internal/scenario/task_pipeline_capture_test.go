package scenario

import (
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
)

func TestSubmitAnomalyFrameSeparatesCaptureAndDecodedResolution(t *testing.T) {
	model := &config.ModelConfig{
		Task: "anomaly",
		AnomalyContext: &config.AnomalyContextConfig{
			DeploymentBindingID: "binding-1",
			CameraID:            "camera-1",
			StreamID:            "stream-1",
			ROIPolicyHash:       "hash-1",
			ROIPolicyVersion:    "v1",
		},
	}
	cfg := minimalPipelineCfg()
	cfg.AI.Models = map[string]config.ModelConfig{"anomaly-model": *model}
	models := map[string]*config.ModelConfig{"anomaly-model": model}
	svc := &fakeInferenceService{models: models}
	tp := NewTaskPipeline("anomaly", "capture-channel", "anomaly-model", cfg)

	frame := channel.NewFrame(nil, image.NewRGBA(image.Rect(0, 0, 256, 256)), 7, 256, 256)
	frame.CaptureWidth = 1024
	frame.CaptureHeight = 768
	if err := tp.submitAnomalyFrame(svc, frame, time.Unix(1, 0)); err != nil {
		t.Fatalf("submitAnomalyFrame() error = %v", err)
	}

	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(svc.anomalyRequests) != 1 {
		t.Fatalf("anomaly request count = %d, want 1", len(svc.anomalyRequests))
	}
	req := svc.anomalyRequests[0]
	if req.Context.CaptureResolution != (image.Point{X: 1024, Y: 768}) {
		t.Fatalf("capture resolution = %v, want 1024x768", req.Context.CaptureResolution)
	}
	if req.Context.DecodedResolution != (image.Point{X: 256, Y: 256}) {
		t.Fatalf("decoded resolution = %v, want 256x256", req.Context.DecodedResolution)
	}
	if req.Context.ROIResolution != req.Context.DecodedResolution {
		t.Fatalf("full-frame ROI resolution = %v, want decoded %v", req.Context.ROIResolution, req.Context.DecodedResolution)
	}
}
