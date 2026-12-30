package config

import "testing"

func pointerToBool(value bool) *bool {
	return &value
}

func pointerToInt(value int) *int {
	return &value
}

func TestValidateAnomalyMapRuntimeOptIns(t *testing.T) {
	tests := []struct {
		name          string
		task          string
		outputMap     *bool
		mapDownsample *int
		wantError     bool
	}{
		{name: "nil follows rmp", task: "anomaly"},
		{name: "explicit disabled without downsample", task: "anomaly", outputMap: pointerToBool(false)},
		{name: "enabled with downsample", task: "anomaly", outputMap: pointerToBool(true), mapDownsample: pointerToInt(8)},
		{name: "downsample below range", task: "anomaly", outputMap: pointerToBool(true), mapDownsample: pointerToInt(0), wantError: true},
		{name: "downsample above range", task: "anomaly", outputMap: pointerToBool(true), mapDownsample: pointerToInt(17), wantError: true},
		{name: "disabled with downsample", task: "anomaly", outputMap: pointerToBool(false), mapDownsample: pointerToInt(8), wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := DefaultConfig()
			model := ModelConfig{
				ModelPath:        "config.go",
				Task:             test.task,
				OutputAnomalyMap: test.outputMap,
				MapDownsample:    test.mapDownsample,
			}
			if test.task == "anomaly" {
				model.AnomalyContext = &AnomalyContextConfig{}
			}
			cfg.AI.Models["anomaly"] = model

			err := cfg.Validate()
			if (err != nil) != test.wantError {
				t.Fatalf("Validate() error = %v, wantError %v", err, test.wantError)
			}
		})
	}
}
