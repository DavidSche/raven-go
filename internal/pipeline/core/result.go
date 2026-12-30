package core

import (
	"time"

	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

// PipelineResult provides read-only access to pipeline execution results.
type PipelineResult struct {
	ctx *PipelineContext
}

// NewPipelineResult creates a PipelineResult wrapping the given context.
func NewPipelineResult(ctx *PipelineContext) *PipelineResult {
	return &PipelineResult{ctx: ctx}
}

func (r *PipelineResult) ChannelID() string    { return r.ctx.ChannelID }
func (r *PipelineResult) FrameID() int64       { return r.ctx.FrameID }
func (r *PipelineResult) Timestamp() time.Time { return r.ctx.Timestamp }
func (r *PipelineResult) FPS() float64         { return r.ctx.FPS }
func (r *PipelineResult) LagMs() float64       { return r.ctx.InferenceLagMs }
func (r *PipelineResult) HasErrors() bool      { return r.ctx.HasErrors() }
func (r *PipelineResult) FrameWidth() int      { return r.ctx.FrameWidth }
func (r *PipelineResult) FrameHeight() int     { return r.ctx.FrameHeight }

func (r *PipelineResult) Detections() []*types.Detection {
	if len(r.ctx.Detections) == 0 {
		return nil
	}
	cp := make([]*types.Detection, len(r.ctx.Detections))
	copy(cp, r.ctx.Detections)
	return cp
}

func (r *PipelineResult) DrawConfig() map[string]any {
	if r.ctx.DrawConfig == nil {
		return nil
	}
	cp := make(map[string]any, len(r.ctx.DrawConfig))
	for k, v := range r.ctx.DrawConfig {
		cp[k] = v
	}
	return cp
}

func (r *PipelineResult) Result() *types.InferenceResult { return r.ctx.Result }

func (r *PipelineResult) Events() []*events.Event {
	if len(r.ctx.Events) == 0 {
		return nil
	}
	evts := make([]*events.Event, len(r.ctx.Events))
	copy(evts, r.ctx.Events)
	return evts
}

func (r *PipelineResult) ForEachEvent(fn func(*events.Event)) {
	for _, evt := range r.ctx.Events {
		fn(evt)
	}
}
