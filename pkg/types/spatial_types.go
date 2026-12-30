// Package types 提供系统中使用的共享数据类型，包括空间资产、ROI 多边形定义等。
package types

// ROIPolygonData 表示一个 ROI 多边形数据的 JSON 序列化格式。
type ROIPolygonData struct {
	ID     string         `json:"id"`
	Points [][]float64    `json:"points"`
	Rule   string         `json:"rule"`
	Name   string         `json:"name"`
	Type   string         `json:"type,omitempty"`
	Config map[string]any `json:"config"`
	IsLine bool           `json:"isLine"`
}

// SpatialAssetPoint 表示空间资产中的一个点。
type SpatialAssetPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// SpatialAssetDef 表示一个空间资产（ROI 区域或标线）的定义。
type SpatialAssetDef struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Type     string              `json:"type"`
	Points   []SpatialAssetPoint `json:"points"`
	Metadata map[string]any      `json:"metadata,omitempty"`
}

// LineData 表示一条标线数据。
type LineData struct {
	ID string  `json:"id"`
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}
