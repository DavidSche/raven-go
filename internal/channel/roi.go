// Package channel — ROI 响应格式化逻辑
//
// 将 ROI 列表获取、坐标归一化等业务逻辑从 API Handler 下沉至 Service 层，
// 确保 Handler 仅保留参数校验与响应序列化职责。
package channel

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ErrChannelNotFound 表示通道在存储中不存在。
var ErrChannelNotFound = fmt.Errorf("channel not found")

// ──────────────────────────────────────────────────────────────────────────
// ROI 响应格式化（从 internal/pipeline/spatial.LineDef 解耦，仅依赖 types）
// ──────────────────────────────────────────────────────────────────────────

// FormatROIRegions 将 ROI 区域数据格式化为 API 响应结构，
// 包含坐标归一化转换（int → float64 / 10000.0）。
func FormatROIRegions(regions []*types.ROI) []map[string]any {
	result := make([]map[string]any, 0, len(regions))
	for _, r := range regions {
		points := make([][]float64, 0, len(r.Polygon))
		for _, pt := range r.Polygon {
			points = append(points, []float64{float64(pt.X) / 10000.0, float64(pt.Y) / 10000.0})
		}
		roiType := "polygon"
		if r.Type == "exclusion" {
			roiType = "exclusion"
		}
		result = append(result, map[string]any{
			"id":      r.ID,
			"name":    r.Name,
			"rule":    r.Type,
			"type":    roiType,
			"enabled": r.Enabled,
			"points":  points,
			"config":  r.Metadata,
			"isLine":  false,
		})
	}
	return result
}

// LineFormatData 是标线数据的精简表示，避免直接依赖 spatial.LineDef。
type LineFormatData struct {
	ID   string
	Name string
	X1   float64
	Y1   float64
	X2   float64
	Y2   float64
}

// FormatLineData 将标线数据格式化为 API 响应结构。
func FormatLineData(lines []LineFormatData) []map[string]any {
	result := make([]map[string]any, 0, len(lines))
	for _, l := range lines {
		result = append(result, map[string]any{
			"id":     l.ID,
			"name":   l.Name,
			"rule":   "crossing",
			"type":   "line",
			"points": [][]float64{{l.X1, l.Y1}, {l.X2, l.Y2}},
			"isLine": true,
		})
	}
	return result
}

// FormatROIPolygonsFromStore 从数据库存储的 ROI JSON 数据格式化为 API 响应结构。
// 当 Pipeline 不可用时使用此方法。
func FormatROIPolygonsFromStore(roiData json.RawMessage) ([]map[string]any, error) {
	var roiPolygons []types.ROIPolygonData
	if err := json.Unmarshal(roiData, &roiPolygons); err != nil {
		return nil, err
	}

	result := make([]map[string]any, 0, len(roiPolygons))
	for _, rp := range roiPolygons {
		roiType := rp.Type
		if roiType == "" {
			roiType = "polygon"
			if rp.Rule == "exclusion" {
				roiType = "exclusion"
			} else if rp.IsLine {
				roiType = "line"
			}
		}
		result = append(result, map[string]any{
			"id":     rp.ID,
			"name":   rp.Name,
			"rule":   rp.Rule,
			"type":   roiType,
			"points": rp.Points,
			"config": rp.Config,
			"isLine": rp.IsLine,
		})
	}
	return result, nil
}

// FormatPipelineROIData 从 Pipeline ROIManager 的原始数据格式化完整的 ROI 响应。
// 封装了 ROI 区域与标线的合并格式化，Handler 使用此函数替代内联格式化逻辑。
func FormatPipelineROIData(regions []*types.ROI, lineData []LineFormatData) []map[string]any {
	result := FormatROIRegions(regions)
	result = append(result, FormatLineData(lineData)...)
	return result
}

// ListChannelROIFromStore 从持久化存储中获取并格式化通道的 ROI 数据。
// 供 Handler 在 pipeline 不可用时作为降级路径调用。
// 当通道不存在时返回 ErrChannelNotFound。
func ListChannelROIFromStore(ctx context.Context, dataStore store.Store, channelID string) ([]map[string]any, error) {
	ch, err := dataStore.GetChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, ErrChannelNotFound
	}
	if ch.ROI == nil {
		return []map[string]any{}, nil
	}
	polygons, err := FormatROIPolygonsFromStore(ch.ROI)
	if err != nil {
		return nil, err
	}
	if polygons == nil {
		polygons = []map[string]any{}
	}
	return polygons, nil
}
