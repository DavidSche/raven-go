package simulation

import (
	"context"
	"image"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/types"
)

type anomalyDirectPredictor struct{}

func (anomalyDirectPredictor) Predict(image.Image, vision.Prompt) ([]vision.Detection, error) {
	return nil, types.ErrAnomalyDirectPredictUnsupported
}

func (anomalyDirectPredictor) Destroy() {}

func newAnomalySimulationManager(t *testing.T) *inference.Manager {
	t.Helper()
	inference.RegisterPredictor(inference.ModelMeta{
		Value: "anomaly-direct-predict-test",
		Task:  "anomaly",
	}, func(*config.ModelConfig) (vision.Predictor, error) {
		return anomalyDirectPredictor{}, nil
	})
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"anomaly-sim": {Type: "anomaly-direct-predict-test", Task: "anomaly", AnomalyContext: &config.AnomalyContextConfig{}},
	}
	mgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("new inference manager: %v", err)
	}
	return mgr
}

func TestSimulationService_RejectsAnomalyDirectPredict(t *testing.T) {
	svc := NewService(config.DefaultConfig(), newAnomalySimulationManager(t))

	if _, err := svc.Predict(image.NewRGBA(image.Rect(0, 0, 8, 8)), "anomaly-sim", SimulationConfig{}); err == nil {
		t.Fatal("simulation Predict accepted anomaly model")
	}
	if _, err := svc.pipelineExec.Execute(context.Background(), image.NewRGBA(image.Rect(0, 0, 8, 8)), 8, 8, SimulationPipelineConfig{ModelKey: "anomaly-sim"}); err == nil {
		t.Fatal("pipeline simulation accepted anomaly model")
	}
	for _, model := range svc.ListModels() {
		if model.Task == "anomaly" {
			t.Fatalf("ListModels exposed anomaly model %+v", model)
		}
	}
}
