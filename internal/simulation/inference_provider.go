package simulation

import (
	"image"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// ─── SimInferenceManager ─────────────────────────────────────────────────
//
// SimInferenceManager 实现 core.InferenceManager 接口，为仿真提供
// DetectROI 能力。生产环境中 DetectROI 会裁剪 ROI 区域并调用专门的模型
// 进行推理（如 OCR/Pose/Segmentation）。在仿真中，它返回模拟的检测结果。

// SimInferenceManager 实现 core.InferenceManager，返回模拟的 ROI 检测结果。
type SimInferenceManager struct{}

// NewSimInferenceManager 创建 SimInferenceManager。
func NewSimInferenceManager() *SimInferenceManager {
	return &SimInferenceManager{}
}

// DetectROI 返回模拟的 ROI 检测结果。
//
// 根据 taskType 返回差异化的模拟数据：
//   - detect: 模拟检测框
//   - ocr: 模拟文本识别
//   - pose: 模拟关键点
//   - segmentation: 模拟分割掩码
func (m *SimInferenceManager) DetectROI(img image.Image, modelKey string, taskType string) ([]*core.DetectedRegionRef, error) {
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, nil
	}

	label := "simulated_object"
	switch taskType {
	case "ocr":
		label = "simulated_text"
	case "pose":
		label = "simulated_pose"
	case "segmentation":
		label = "simulated_mask"
	}

	return []*core.DetectedRegionRef{
		{
			Label:      label,
			Box:        bounds,
			Score:      0.85,
			TrackID:    1,
			SourceTask: taskType,
		},
	}, nil
}
