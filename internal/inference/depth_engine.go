package inference

import "image"

// DepthResult holds the depth estimation result.
// Contract-aligned with raven-onnxruntime/vision/depth_anything3.DepthResult.
type DepthResult struct {
	// Depth is the depth map (H×W), larger values indicate closer distance.
	Depth []float32
	// Confidence is the depth confidence map (H×W), optional (empty if model doesn't output confidence).
	Confidence []float32
	// Width of the depth map (aligned with original frame).
	Width int
	// Height of the depth map (aligned with original frame).
	Height int
	// MinDepth is the minimum depth value in the current frame (for proximity normalization).
	MinDepth float32
	// MaxDepth is the maximum depth value in the current frame (for proximity normalization).
	MaxDepth float32
}

// DepthEngine is the interface for depth estimation engines.
// Implementations wrap raven-onnxruntime depth model engines (e.g., depth_anything3).
type DepthEngine interface {
	// PredictDepth performs depth estimation on a single image.
	PredictDepth(img image.Image) (*DepthResult, error)
	// Destroy releases all resources held by the engine.
	Destroy()
}
