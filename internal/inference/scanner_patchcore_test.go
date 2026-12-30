package inference

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestInferModelConfigFromRMPDir_PatchCoreTaskPriority(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "patchcore",
		"model_version": "1.0.0",
		"runtime": "onnxruntime",
		"input_size": [256]
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("write manifest error = %v", err)
	}

	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.Type != "patchcore" {
		t.Fatalf("Type = %q, want %q", cfg.Type, "patchcore")
	}
	if cfg.Task != "anomaly" {
		t.Fatalf("Task = %q, want %q from registry metadata/fallback", cfg.Task, "anomaly")
	}
	if cfg.Segmentation {
		t.Fatal("Segmentation = true, want false")
	}
}

func TestInferModelConfigFromRMPDir_TaskPriority(t *testing.T) {
	t.Parallel()
	const registeredType = "scanner-routing-contract"
	RegisterPredictor(ModelMeta{
		Value:       registeredType,
		Label:       "Scanner Routing Contract",
		Task:        "anomaly",
		Description: "Test-only registered model type for scanner routing contract",
		Order:       9200,
	}, func(*config.ModelConfig) (vision.Predictor, error) {
		return nil, nil
	})

	tests := []struct {
		name             string
		manifestTask     string
		wantTask         string
		wantSegmentation bool
	}{
		{name: "manifest task wins", manifestTask: "depth", wantTask: "depth"},
		{name: "registry metadata wins over fallback", wantTask: "anomaly"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			manifest := `{"format_version":"1.0","model_type":"` + registeredType + `","model_version":"1.0.0","runtime":"onnxruntime"`
			if test.manifestTask != "" {
				manifest += `,"task":"` + test.manifestTask + `"`
			}
			manifest += `}`
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0644); err != nil {
				t.Fatalf("write manifest error = %v", err)
			}

			cfg := inferModelConfigFromRMPDir(dir)
			if cfg.Task != test.wantTask {
				t.Fatalf("Task = %q, want %q", cfg.Task, test.wantTask)
			}
			if cfg.Segmentation != test.wantSegmentation {
				t.Fatalf("Segmentation = %t, task = %q", cfg.Segmentation, cfg.Task)
			}
		})
	}
}
