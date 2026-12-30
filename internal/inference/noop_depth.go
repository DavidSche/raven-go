package inference

import "image"

// NoopDepthEngine is a no-op depth engine used as a fallback when no depth model is available.
// It returns an empty DepthResult, allowing the pipeline to continue without depth estimation.
type NoopDepthEngine struct{}

// PredictDepth returns an empty DepthResult with zero dimensions.
func (e *NoopDepthEngine) PredictDepth(img image.Image) (*DepthResult, error) {
	bounds := img.Bounds()
	return &DepthResult{
		Depth:      nil,
		Confidence: nil,
		Width:      bounds.Dx(),
		Height:     bounds.Dy(),
		MinDepth:   0,
		MaxDepth:   0,
	}, nil
}

// Destroy is a no-op.
func (e *NoopDepthEngine) Destroy() {}
