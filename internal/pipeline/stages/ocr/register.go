package ocr

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// Descriptor — single source of truth for this stage's metadata.
var Descriptor = core.ComponentDescriptor{
	Kind:               core.ComponentStage,
	Name:               core.StageOCR,
	Version:            "1.0.0",
	SchemaVersion:      1,
	Label:              "OCR",
	Description:        "Extracts and processes OCR text recognition results from detection attributes",
	Category:           string(core.CategoryProcessing),
	RequiresData:       []core.DataKey{core.DataDetections},
	ProvidesData:       nil,
	ProvidesCapability: []core.CapabilityID{"ocr", "text_recognition"},
	ConfigZero:         OCRConfig{},
	Stage:              &core.StageExt{},
}

func init() {
	core.RegisterComponentStage(Descriptor, newFromConfig)
}

func newFromConfig(sc core.StageConfig, deps core.StageDeps) core.PipelineStage {
	cfg, err := core.ParseConfig[OCRConfig](sc.Params)
	if err != nil {
		cfg = &OCRConfig{
			MinConf:  0.5,
			Language: "en",
		}
	}
	return NewOCRStage(cfg)
}
