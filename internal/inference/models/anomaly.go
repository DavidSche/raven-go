package models

import (
	"fmt"

	"github.com/DavidSche/raven-onnxruntime/vision/anomaly"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

func newAnomalyPredictor(cfg *config.ModelConfig) (anomaly.AnomalyPredictor, error) {
	rmpCfg, err := anomaly.LoadConfig(cfg.ModelPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load anomaly RMP: %w", err)
	}

	// Runtime resources are deployment concerns. All semantic thresholds,
	// score contracts, region policy, context policy and graph checks remain
	// immutable properties of the RMP.
	rmpCfg.OnnxRuntimeLibPath = cfg.OnnxLibPath
	rmpCfg.UseCuda = inference.ResolveUseCUDA(cfg)
	rmpCfg.UseCoreML = inference.ResolveUseCoreML(cfg)
	rmpCfg.NumThreads = cfg.NumThreads
	rmpCfg.ApiVersion = int(inference.ResolveApiVersion(cfg))

	// RMP remains the semantic default. These are explicit deployment opt-ins
	// for heatmap transport; absent pointers never mutate a frozen RMP contract.
	if cfg.OutputAnomalyMap != nil {
		rmpCfg.OutputAnomalyMap = *cfg.OutputAnomalyMap
	}
	if cfg.MapDownsample != nil {
		rmpCfg.MapDownsample = *cfg.MapDownsample
	}

	engine, err := anomaly.NewEngine(rmpCfg)
	if err != nil {
		return nil, err
	}
	return inference.NewAnomalyPredictorAdapter(engine, rmpCfg), nil
}

func init() {
	inference.RegisterAnomalyPredictor(
		inference.ModelMeta{
			Value:       "efficientad",
			Label:       "EfficientAD",
			Task:        "anomaly",
			Description: "EfficientAD image anomaly detection (anomalib-based export)",
			Order:       60,
		},
		newAnomalyPredictor,
		"efficient-ad",
	)
	inference.RegisterAnomalyPredictor(
		inference.ModelMeta{
			Value:       "padim",
			Label:       "PaDiM",
			Task:        "anomaly",
			Description: "PaDiM image anomaly detection (anomalib-based export)",
			Order:       61,
		},
		newAnomalyPredictor,
	)
	inference.RegisterAnomalyPredictor(
		inference.ModelMeta{
			Value:       "patchcore",
			Label:       "PatchCore",
			Task:        "anomaly",
			Description: "PatchCore image anomaly detection (anomalib-based RMP export)",
			Order:       62,
		},
		newAnomalyPredictor,
	)
}
