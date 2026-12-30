package stages

import (
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// DepthStage performs monocular depth estimation on each frame.
type DepthStage struct {
	EngineProvider core.DepthEngineProvider
	ModelKey       string
	Log            *zap.SugaredLogger
	ProcessCount   uint64
	TotalProcessMs int64
}

func NewDepthStage(provider core.DepthEngineProvider, modelKey string) *DepthStage {
	return &DepthStage{
		EngineProvider: provider,
		ModelKey:       modelKey,
		Log:            logger.With(zap.String("stage", "depth")),
	}
}

func (s *DepthStage) Name() string { return core.StageDepth }

func (s *DepthStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return ctx.FrameImage != nil
}

func (s *DepthStage) Process(ctx *core.PipelineContext) error {
	start := time.Now()

	engine := s.EngineProvider.GetDepthEngine(s.ModelKey)
	if engine == nil {
		ctx.AddError(fmt.Errorf("depth engine not found: %s", s.ModelKey))
		return nil
	}

	result, err := engine.PredictDepth(ctx.FrameImage)
	if err != nil {
		ctx.AddError(fmt.Errorf("depth estimation failed: %w", err))
		return nil
	}

	depthCtx := &core.DepthContext{
		DepthMap: result.Depth,
		Width:    result.Width,
		Height:   result.Height,
		MinDepth: result.MinDepth,
		MaxDepth: result.MaxDepth,
		ModelKey: s.ModelKey,
	}

	core.SetStageData(ctx, string(core.DataDepth), depthCtx)
	ctx.DepthCtx = depthCtx

	elapsed := time.Since(start)
	s.ProcessCount++
	s.TotalProcessMs += elapsed.Milliseconds()

	if s.ProcessCount%60 == 0 {
		s.Log.Infow("depth stage stats",
			"modelKey", s.ModelKey,
			"avgMs", s.TotalProcessMs/int64(s.ProcessCount),
			"lastMs", elapsed.Milliseconds(),
		)
	}

	return nil
}
