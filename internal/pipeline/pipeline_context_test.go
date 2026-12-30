package pipeline

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

func TestStageData_SetAndGet(t *testing.T) {
	ctx := core.NewPipelineContext()

	// Test setting and getting typed data
	depthCtx := &core.DepthContext{
		DepthMap: []float32{1.0, 2.0, 3.0},
		Width:    3,
		Height:   1,
		MinDepth: 1.0,
		MaxDepth: 3.0,
		ModelKey: "test_model",
	}

	core.SetStageData(ctx, "depth", depthCtx)

	got := core.GetStageData[core.DepthContext](ctx, "depth")
	if got == nil {
		t.Fatal("expected non-nil result from GetStageData")
	}
	if got.ModelKey != "test_model" {
		t.Errorf("expected ModelKey=test_model, got %s", got.ModelKey)
	}
	if got.Width != 3 {
		t.Errorf("expected Width=3, got %d", got.Width)
	}
}

func TestStageData_MissingKey(t *testing.T) {
	ctx := core.NewPipelineContext()

	got := core.GetStageData[core.DepthContext](ctx, "nonexistent")
	if got != nil {
		t.Error("expected nil for missing key")
	}
}

func TestStageData_WrongType(t *testing.T) {
	ctx := core.NewPipelineContext()

	// Store a DepthContext under key "depth"
	core.SetStageData(ctx, "depth", &core.DepthContext{ModelKey: "m1"})

	// Try to read it as a different type
	type WrongType struct{ Foo string }
	got := core.GetStageData[WrongType](ctx, "depth")
	if got != nil {
		t.Error("expected nil when type doesn't match")
	}
}

func TestStageData_MultipleTypes(t *testing.T) {
	ctx := core.NewPipelineContext()

	// Store different types under different keys
	core.SetStageData(ctx, "depth", &core.DepthContext{ModelKey: "da3"})
	core.SetStageData(ctx, "roi", &core.ROIContext{FrameID: 42})

	depth := core.GetStageData[core.DepthContext](ctx, "depth")
	if depth == nil || depth.ModelKey != "da3" {
		t.Error("depth data not found or wrong value")
	}

	roi := core.GetStageData[core.ROIContext](ctx, "roi")
	if roi == nil || roi.FrameID != 42 {
		t.Error("roi data not found or wrong value")
	}
}

func TestStageFactory_Registry(t *testing.T) {
	RegisterBuiltins()

	// Verify built-in stages are registered
	expectedStages := []string{
		core.StageTracker,
		core.StageRuleEngine,
		core.StageFilter,
		core.StageMotionCompensation,
		core.StageOverlay,
		core.StageDepth,
		core.StageProximity,
	}

	for _, name := range expectedStages {
		factory, ok := core.GetComponentStageFactory(name)
		if !ok {
			t.Errorf("expected factory for stage %q to be registered", name)
		}
		if factory == nil {
			t.Errorf("factory for stage %q is nil", name)
		}
	}
}

func TestStageFactory_UnknownStage(t *testing.T) {
	RegisterBuiltins()
	_, ok := core.GetComponentStageFactory("nonexistent_stage")
	if ok {
		t.Error("expected no factory for unknown stage name")
	}
}

func TestBuildStagesFromRegistry_DisabledStage(t *testing.T) {
	RegisterBuiltins()
	deps := core.StageDeps{}
	stageConfigs := []core.StageConfig{
		{Name: "tracker", Enabled: false},
		{Name: "nonexistent", Enabled: true},
	}
	stages := make([]core.PipelineStage, 0, len(stageConfigs))
	for _, sc := range stageConfigs {
		if !sc.Enabled {
			stages = append(stages, newDisabledStage(sc.Name))
			continue
		}
		factory, ok := core.GetComponentStageFactory(sc.Name)
		if !ok {
			stages = append(stages, newDisabledStage(sc.Name))
			continue
		}
		if stage := factory(sc, deps); stage != nil {
			stages = append(stages, stage)
		}
	}

	if len(stages) != 2 {
		t.Fatalf("expected 2 stages, got %d", len(stages))
	}
	// Both should be disabled stages
	if stages[0].ShouldProcess(nil) {
		t.Error("disabled stage should not process")
	}
	if stages[1].ShouldProcess(nil) {
		t.Error("unknown stage should be disabled")
	}
}
