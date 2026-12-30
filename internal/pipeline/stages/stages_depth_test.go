package stages

import (
	"errors"
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// mockDepthEngine returns a fixed depth result.
type mockDepthEngine struct{}

func (m *mockDepthEngine) PredictDepth(img image.Image) (*core.DepthResult, error) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	depths := make([]float32, w*h)
	for i := range depths {
		depths[i] = 5.0
	}
	return &core.DepthResult{
		Depth:    depths,
		Width:    w,
		Height:   h,
		MinDepth: 0,
		MaxDepth: 10,
	}, nil
}

// mockDepthEngineFail returns an error.
type mockDepthEngineFail struct{}

func (m *mockDepthEngineFail) PredictDepth(_ image.Image) (*core.DepthResult, error) {
	return nil, errors.New("engine failed")
}

// mockDepthProvider returns a depth engine by key.
type mockDepthProvider struct {
	engine core.DepthEngine
}

func (m *mockDepthProvider) GetDepthEngine(_ string) core.DepthEngine {
	return m.engine
}

func TestDepthStage_Name(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: &mockDepthEngine{}}, "test_model")
	if s.Name() != core.StageDepth {
		t.Errorf("Name() = %s, want %s", s.Name(), core.StageDepth)
	}
}

func TestDepthStage_ShouldProcess(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: &mockDepthEngine{}}, "test_model")

	// No frame image → false
	ctx := core.NewPipelineContext()
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false without FrameImage")
	}

	// With frame image → true
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 100, 100))
	if !s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be true with FrameImage")
	}
}

func TestDepthStage_Process(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: &mockDepthEngine{}}, "test_model")

	ctx := core.NewPipelineContext()
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 50, 50))

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process failed: %v", err)
	}

	// DepthCtx should be set on context
	if ctx.DepthCtx == nil {
		t.Fatal("DepthCtx should be set after Process")
	}
	if ctx.DepthCtx.Width != 50 || ctx.DepthCtx.Height != 50 {
		t.Errorf("depth dimensions = %dx%d, want 50x50", ctx.DepthCtx.Width, ctx.DepthCtx.Height)
	}
	if ctx.DepthCtx.MinDepth != 0 || ctx.DepthCtx.MaxDepth != 10 {
		t.Errorf("depth range = [%f, %f], want [0, 10]", ctx.DepthCtx.MinDepth, ctx.DepthCtx.MaxDepth)
	}

	// StageData should also contain depth
	data := core.GetStageData[core.DepthContext](ctx, string(core.DataDepth))
	if data == nil {
		t.Fatal("expected DepthContext in StageData")
	}
}

func TestDepthStage_Process_NilEngine(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: nil}, "unknown_model")

	ctx := core.NewPipelineContext()
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 50, 50))

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process should not return error for missing engine: %v", err)
	}
	if !ctx.HasErrors() {
		t.Error("context should have error for missing engine")
	}
}

func TestDepthStage_Process_EngineError(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: &mockDepthEngineFail{}}, "failing_model")

	ctx := core.NewPipelineContext()
	ctx.FrameImage = image.NewRGBA(image.Rect(0, 0, 50, 50))

	if err := s.Process(ctx); err != nil {
		t.Fatalf("Process should not return error for engine failure: %v", err)
	}
	if !ctx.HasErrors() {
		t.Error("context should have error for engine failure")
	}
}

func TestDepthStage_Process_NoFrame(t *testing.T) {
	s := NewDepthStage(&mockDepthProvider{engine: &mockDepthEngine{}}, "test_model")

	ctx := core.NewPipelineContext() // no FrameImage

	// ShouldProcess guards against nil FrameImage — verify the guard
	if s.ShouldProcess(ctx) {
		t.Error("ShouldProcess should be false without FrameImage")
	}
}
