package pipeline

import (
	"encoding/json"
	"fmt"
	"image"
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/pipeline/spatial"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type ROIGroup struct {
	ScenarioID string
	Regions    map[string]*types.ROI
	Lines      map[string]*spatial.LineDef
}

type ROIManager struct {
	groups  map[string]*ROIGroup
	regions map[string]*types.ROI
	lines   map[string]*spatial.LineDef
	spatial *spatial.SpatialIndex
	// M8: 预计算归一化多边形缓存，避免热路径每次 make + 转换
	polygons map[string][]spatial.Point
	onChange func([]ROIPolygonData)
	mu       sync.RWMutex
	log      *zap.SugaredLogger
}

func NewROIManager(onChange func([]ROIPolygonData)) *ROIManager {
	return &ROIManager{
		groups:   make(map[string]*ROIGroup),
		regions:  make(map[string]*types.ROI),
		lines:    make(map[string]*spatial.LineDef),
		spatial:  spatial.NewSpatialIndex(10000, 10000),
		polygons: make(map[string][]spatial.Point),
		onChange: onChange,
		log: logger.With(
			zap.String("component", "roi_manager"),
		),
	}
}

func (m *ROIManager) AddRegion(roi *types.ROI) {
	m.mu.Lock()
	m.regions[roi.ID] = roi
	m.rebuildSpatialIndexLocked()
	m.mu.Unlock()
}

func (m *ROIManager) RemoveRegion(id string) {
	m.mu.Lock()
	delete(m.regions, id)
	for _, group := range m.groups {
		delete(group.Regions, id)
	}
	m.rebuildSpatialIndexLocked()
	m.mu.Unlock()
}

func (m *ROIManager) AttachGroup(scenarioID string, regions []*types.ROI, lines []*spatial.LineDef) {
	m.mu.Lock()
	group := &ROIGroup{
		ScenarioID: scenarioID,
		Regions:    make(map[string]*types.ROI),
		Lines:      make(map[string]*spatial.LineDef),
	}
	for _, roi := range regions {
		group.Regions[roi.ID] = roi
		m.regions[roi.ID] = roi
	}
	for _, line := range lines {
		group.Lines[line.ID] = line
		m.lines[line.ID] = line
	}
	m.groups[scenarioID] = group
	m.rebuildSpatialIndexLocked()
	m.mu.Unlock()

	m.log.Infow("ROI group attached", "scenarioID", scenarioID, "regionCount", len(regions), "lineCount", len(lines))
}

func (m *ROIManager) DetachGroup(scenarioID string) {
	m.mu.Lock()
	group, exists := m.groups[scenarioID]
	if !exists {
		m.mu.Unlock()
		return
	}
	for id := range group.Regions {
		delete(m.regions, id)
	}
	for id := range group.Lines {
		delete(m.lines, id)
	}
	delete(m.groups, scenarioID)
	m.rebuildSpatialIndexLocked()
	m.mu.Unlock()

	m.log.Infow("ROI group detached", "scenarioID", scenarioID, "regionCount", len(group.Regions), "lineCount", len(group.Lines))
}

func (m *ROIManager) rebuildSpatialIndexLocked() {
	allRegions := make([]*types.ROI, 0, len(m.regions))
	// M8: 重建归一化多边形缓存
	m.polygons = make(map[string][]spatial.Point, len(m.regions))
	for _, roi := range m.regions {
		allRegions = append(allRegions, roi)
		if len(roi.Polygon) >= 3 {
			polygon := make([]spatial.Point, len(roi.Polygon))
			for i, p := range roi.Polygon {
				polygon[i] = spatial.Point{X: float64(p.X) / 10000, Y: float64(p.Y) / 10000}
			}
			m.polygons[roi.ID] = polygon
		}
	}
	m.spatial.Rebuild(allRegions)
}

func (m *ROIManager) GetRegion(id string) *types.ROI {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.regions[id]
}

func (m *ROIManager) GetScenarioIDByRegion(regionID string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, group := range m.groups {
		if _, ok := group.Regions[regionID]; ok {
			return group.ScenarioID
		}
	}
	return ""
}

func (m *ROIManager) GetRegionsByScenario(scenarioID string) []*types.ROI {
	m.mu.RLock()
	defer m.mu.RUnlock()
	group, ok := m.groups[scenarioID]
	if !ok {
		return nil
	}
	regions := make([]*types.ROI, 0, len(group.Regions))
	for _, roi := range group.Regions {
		regions = append(regions, roi)
	}
	return regions
}

func (m *ROIManager) GetAllRegions() []*types.ROI {
	m.mu.RLock()
	defer m.mu.RUnlock()

	regions := make([]*types.ROI, 0, len(m.regions))
	for _, roi := range m.regions {
		regions = append(regions, roi)
	}
	return regions
}

func (m *ROIManager) SetPolygons(polygons []ROIPolygonData) {
	m.mu.Lock()

	// Preserve existing groups (attached by scenarios via AttachGroup)
	// Only reset regions and lines; groups track scenario-to-ROI associations
	m.regions = make(map[string]*types.ROI)
	m.lines = make(map[string]*spatial.LineDef)

	for _, p := range polygons {
		if p.ID == "" {
			continue
		}
		if p.IsLine && len(p.Points) >= 2 {
			x1, y1 := p.Points[0][0], p.Points[0][1]
			x2, y2 := p.Points[1][0], p.Points[1][1]
			m.lines[p.ID] = &spatial.LineDef{
				ID:   p.ID,
				Name: p.Name,
				X1:   x1, Y1: y1,
				X2: x2, Y2: y2,
			}
			continue
		}
		if len(p.Points) < 3 {
			continue
		}
		points := make([]image.Point, 0, len(p.Points))
		for _, pt := range p.Points {
			if len(pt) >= 2 {
				points = append(points, image.Point{
					X: int(pt[0] * 10000),
					Y: int(pt[1] * 10000),
				})
			}
		}
		if len(points) < 3 {
			continue
		}

		m.regions[p.ID] = &types.ROI{
			ID:       p.ID,
			Name:     p.Name,
			Type:     p.Rule,
			Polygon:  points,
			Enabled:  true,
			Metadata: p.Config,
		}
	}

	// Re-add group-owned regions and lines that were registered via AttachGroup
	for _, group := range m.groups {
		for id, roi := range group.Regions {
			if _, exists := m.regions[id]; !exists {
				m.regions[id] = roi
			}
		}
		for id, line := range group.Lines {
			if _, exists := m.lines[id]; !exists {
				m.lines[id] = line
			}
		}
	}

	m.rebuildSpatialIndexLocked()
	m.mu.Unlock()

	if m.onChange != nil {
		m.onChange(polygons)
	}

	m.log.Infow("roi regions updated", "regionCount", len(polygons), "totalRegions", len(m.regions), "totalLines", len(m.lines))
}

func (m *ROIManager) Clear() {
	m.mu.Lock()
	m.regions = make(map[string]*types.ROI)
	m.lines = make(map[string]*spatial.LineDef)
	m.groups = make(map[string]*ROIGroup)
	m.polygons = make(map[string][]spatial.Point) // M8: 清理多边形缓存
	m.spatial.Clear()
	m.mu.Unlock()

	if m.onChange != nil {
		m.onChange(nil)
	}

	m.log.Infow("roi regions cleared")
}

type SpatialAssetPoint = types.SpatialAssetPoint
type SpatialAssetDef = types.SpatialAssetDef
type LineData = types.LineData
type ROIPolygonData = types.ROIPolygonData

// m2: removed empty init() body (only comment, no statements).

func (m *ROIManager) LoadFromSpatialAssets(assets []SpatialAssetDef) {
	polygons := make([]ROIPolygonData, 0, len(assets))
	for _, asset := range assets {
		points := make([][]float64, 0, len(asset.Points))
		for _, pt := range asset.Points {
			points = append(points, []float64{pt.X, pt.Y})
		}

		configMap := make(map[string]any)
		for k, v := range asset.Metadata {
			configMap[k] = v
		}
		configMap["asset_id"] = asset.ID
		configMap["asset_type"] = asset.Type

		isLine := asset.Type == "line"
		if isLine && len(points) < 2 {
			continue
		}
		if !isLine && len(points) < 3 {
			continue
		}

		polygons = append(polygons, ROIPolygonData{
			ID:     asset.ID,
			Name:   asset.Name,
			Rule:   "dsl",
			Type:   asset.Type,
			Points: points,
			Config: configMap,
			IsLine: isLine,
		})
	}

	if len(polygons) > 0 {
		m.SetPolygons(polygons)
		m.log.Infow("spatial assets loaded into ROIManager", "assetCount", len(polygons))
	}
}

func (m *ROIManager) SpatialAssetsToROI(assets []SpatialAssetDef) []*types.ROI {
	result := make([]*types.ROI, 0, len(assets))
	for _, asset := range assets {
		if asset.Type == "line" || len(asset.Points) < 3 {
			continue
		}

		points := make([]image.Point, 0, len(asset.Points))
		for _, pt := range asset.Points {
			points = append(points, image.Point{
				X: int(pt.X * 10000),
				Y: int(pt.Y * 10000),
			})
		}
		if len(points) < 3 {
			continue
		}

		result = append(result, &types.ROI{
			ID:       asset.ID,
			Name:     asset.Name,
			Type:     asset.Type,
			Polygon:  points,
			Enabled:  true,
			Metadata: asset.Metadata,
		})
	}
	return result
}

func (m *ROIManager) SpatialAssetsToLines(assets []SpatialAssetDef) []*spatial.LineDef {
	result := make([]*spatial.LineDef, 0, len(assets))
	for _, asset := range assets {
		if asset.Type != "line" || len(asset.Points) < 2 {
			continue
		}
		result = append(result, &spatial.LineDef{
			ID:   asset.ID,
			Name: asset.Name,
			X1:   asset.Points[0].X,
			Y1:   asset.Points[0].Y,
			X2:   asset.Points[1].X,
			Y2:   asset.Points[1].Y,
		})
	}
	return result
}

func (m *ROIManager) HasRules() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.regions) > 0 || len(m.lines) > 0
}

func (m *ROIManager) GetAllLines() []*spatial.LineDef {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*spatial.LineDef, 0, len(m.lines))
	for _, l := range m.lines {
		result = append(result, l)
	}
	return result
}

func (m *ROIManager) SetLines(lines []LineData) {
	m.mu.Lock()
	m.lines = make(map[string]*spatial.LineDef)
	for _, l := range lines {
		m.lines[l.ID] = &spatial.LineDef{
			ID: l.ID,
			X1: l.X1, Y1: l.Y1,
			X2: l.X2, Y2: l.Y2,
		}
	}
	m.mu.Unlock()
}

func (m *ROIManager) AddLine(line LineData) {
	m.mu.Lock()
	m.lines[line.ID] = &spatial.LineDef{
		ID: line.ID,
		X1: line.X1, Y1: line.Y1,
		X2: line.X2, Y2: line.Y2,
	}
	m.mu.Unlock()
}

func (m *ROIManager) GetLine(id string) *spatial.LineDef {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lines[id]
}

// GetLineRef 返回线段定义的值拷贝，满足 core.ROIManagerRef 接口。
// M2: 消除 DSLRuleAdapter 对 *ROIManager 具体类型的运行时类型断言。
func (m *ROIManager) GetLineRef(id string) core.LineDefRef {
	line := m.GetLine(id)
	if line == nil {
		return core.LineDefRef{}
	}
	return core.LineDefRef{
		ID:   line.ID,
		Name: line.Name,
		X1:   line.X1,
		Y1:   line.Y1,
		X2:   line.X2,
		Y2:   line.Y2,
	}
}

func (m *ROIManager) GetAllRegionsAsROIRegion() []dsl.ROIRegion {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]dsl.ROIRegion, 0, len(m.regions))
	for _, r := range m.regions {
		result = append(result, r)
	}
	return result
}

func (m *ROIManager) GetAllLinesAsROILine() []dsl.ROILine {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]dsl.ROILine, 0, len(m.lines))
	for _, l := range m.lines {
		result = append(result, l)
	}
	return result
}

func dslRuleFromConfig(p ROIPolygonData, roiMgr core.ROIManagerRef) (core.Rule, error) {
	dslDefBytes, err := json.Marshal(p.Config)
	if err != nil {
		return nil, fmt.Errorf("marshal dsl config failed: %w", err)
	}

	var dslDef dsl.DSLRuleDef
	if err := json.Unmarshal(dslDefBytes, &dslDef); err != nil {
		return nil, fmt.Errorf("unmarshal dsl config failed: %w", err)
	}

	if dslDef.ID == "" {
		dslDef.ID = fmt.Sprintf("dsl_%s", p.ID)
	}
	if !dslDef.Enabled {
		dslDef.Enabled = true
	}

	// roiMgr is guaranteed to implement dsl.ROIProvider at runtime
	// since the only implementation is *ROIManager.
	dslProvider, ok := roiMgr.(dsl.ROIProvider)
	if !ok {
		return nil, fmt.Errorf("roiMgr does not implement dsl.ROIProvider")
	}

	dslRule, err := dsl.NewDSLRule(&dslDef, dslProvider)
	if err != nil {
		return nil, err
	}

	return NewDSLRuleAdapter(dslRule, roiMgr), nil
}
