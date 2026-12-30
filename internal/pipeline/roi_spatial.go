package pipeline

import (
	"image"

	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (m *ROIManager) IsPointInROI(normX, normY float64, roiID string) bool {
	// M8: 使用预计算的多边形缓存，避免每次 make + 转换
	m.mu.RLock()
	defer m.mu.RUnlock()

	polygon, ok := m.polygons[roiID]
	if !ok || len(polygon) < 3 {
		return false
	}

	return spatial.PointInPolygon(normX, normY, polygon)
}

func (m *ROIManager) GetRegionName(roiID string) string {
	roi := m.GetRegion(roiID)
	if roi != nil {
		return roi.Name
	}
	if line := m.GetLine(roiID); line != nil && line.Name != "" {
		return line.Name
	}
	return roiID
}

func (m *ROIManager) getROIPolygon(roiID string) []spatial.Point {
	// M8: 从缓存读取预计算的归一化多边形
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.polygons[roiID]
}

func (m *ROIManager) IsOverlapping(det *types.Detection, roiID string, frameWidth, frameHeight int) bool {
	roiPolygon := m.getROIPolygon(roiID)
	if roiPolygon == nil {
		return false
	}

	bbox := []float64{
		float64(det.Box.Min.X) / float64(frameWidth),
		float64(det.Box.Min.Y) / float64(frameHeight),
		float64(det.Box.Max.X) / float64(frameWidth),
		float64(det.Box.Max.Y) / float64(frameHeight),
	}

	var maskPolygon []spatial.Point
	if det.Mask != nil {
		maskPolygon = spatial.ExtractMaskPolygon(det.Mask, frameWidth, frameHeight)
	}

	return spatial.IsOverlapping(bbox, maskPolygon, roiPolygon, 0.95)
}

func (m *ROIManager) IsBoxInROI(box image.Rectangle, roiID string, frameWidth, frameHeight int) bool {
	centerX := float64(box.Min.X+box.Max.X) / 2.0 / float64(frameWidth)
	centerY := float64(box.Min.Y+box.Max.Y) / 2.0 / float64(frameHeight)
	return m.IsPointInROI(centerX, centerY, roiID)
}
