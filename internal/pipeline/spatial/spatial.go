// Package spatial provides geometry, spatial indexing, and line crossing utilities
// for the pipeline system.
//
// Dependency direction: spatial → (none, pure computation + pkg/types)
package spatial

import (
	"image"
	"sync"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// m9: 网格空间索引的默认单元格大小，避免硬编码 10000 散落多处。
const defaultCellSize = 10000

// ─── Geometry ────────────────────────────────────────────────────────────

// Point is a 2D point with float64 coordinates.
type Point struct {
	X, Y float64
}

// PointInPolygon tests whether point (x,y) is inside the polygon.
func PointInPolygon(x, y float64, polygon []Point) bool {
	n := len(polygon)
	if n < 3 {
		return false
	}

	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		if ((polygon[i].Y > y) != (polygon[j].Y > y)) &&
			(x < (polygon[j].X-polygon[i].X)*(y-polygon[i].Y)/(polygon[j].Y-polygon[i].Y)+polygon[i].X) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func orientation(p, q, r Point) int {
	val := (q.Y-p.Y)*(r.X-q.X) - (q.X-p.X)*(r.Y-q.Y)
	if val < -1e-9 {
		return 2
	} else if val > 1e-9 {
		return 1
	}
	return 0
}

func onSegment(p, q, r Point) bool {
	return q.X >= min(p.X, r.X) && q.X <= max(p.X, r.X) &&
		q.Y >= min(p.Y, r.Y) && q.Y <= max(p.Y, r.Y)
}

func linesIntersect(p1, q1, p2, q2 Point) bool {
	o1 := orientation(p1, q1, p2)
	o2 := orientation(p1, q1, q2)
	o3 := orientation(p2, q2, p1)
	o4 := orientation(p2, q2, q1)

	if o1 != o2 && o3 != o4 {
		return true
	}

	if o1 == 0 && onSegment(p1, p2, q1) {
		return true
	}
	if o2 == 0 && onSegment(p1, q2, q1) {
		return true
	}
	if o3 == 0 && onSegment(p2, p1, q2) {
		return true
	}
	if o4 == 0 && onSegment(p2, q1, q2) {
		return true
	}

	return false
}

// BboxIntersectsPolygon tests whether a bounding box intersects a polygon.
func BboxIntersectsPolygon(bbox []float64, polygon []Point, shrinkFactor float64) bool {
	x1, y1, x2, y2 := bbox[0], bbox[1], bbox[2], bbox[3]

	if shrinkFactor > 0.5 && shrinkFactor < 1.0 {
		bw, bh := x2-x1, y2-y1
		dx, dy := bw*(1-shrinkFactor)/2, bh*(1-shrinkFactor)/2
		x1 += dx
		y1 += dy
		x2 -= dx
		y2 -= dy
	}

	for _, pt := range polygon {
		if pt.X >= x1 && pt.X <= x2 && pt.Y >= y1 && pt.Y <= y2 {
			return true
		}
	}

	corners := []Point{
		{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2},
	}
	for _, cp := range corners {
		if PointInPolygon(cp.X, cp.Y, polygon) {
			return true
		}
	}

	bboxEdges := [][2]Point{
		{corners[0], corners[1]},
		{corners[1], corners[2]},
		{corners[2], corners[3]},
		{corners[3], corners[0]},
	}

	n := len(polygon)
	for i := 0; i < n; i++ {
		polyEdge := [2]Point{polygon[i], polygon[(i+1)%n]}
		for _, bboxEdge := range bboxEdges {
			if linesIntersect(polyEdge[0], polyEdge[1], bboxEdge[0], bboxEdge[1]) {
				return true
			}
		}
	}

	return false
}

func polygonIntersectsPolygon(poly1, poly2 []Point) bool {
	if len(poly1) < 3 || len(poly2) < 3 {
		return false
	}

	for _, pt := range poly1 {
		if PointInPolygon(pt.X, pt.Y, poly2) {
			return true
		}
	}

	for _, pt := range poly2 {
		if PointInPolygon(pt.X, pt.Y, poly1) {
			return true
		}
	}

	n1, n2 := len(poly1), len(poly2)
	for i := 0; i < n1; i++ {
		p1 := poly1[i]
		q1 := poly1[(i+1)%n1]
		for j := 0; j < n2; j++ {
			p2 := poly2[j]
			q2 := poly2[(j+1)%n2]
			if linesIntersect(p1, q1, p2, q2) {
				return true
			}
		}
	}

	return false
}

// IsOverlapping tests whether a detection (bbox + mask) overlaps with an ROI polygon.
func IsOverlapping(bbox []float64, maskPolygon []Point, roiPolygon []Point, shrinkFactor float64) bool {
	if len(maskPolygon) >= 3 {
		return polygonIntersectsPolygon(maskPolygon, roiPolygon)
	}

	if len(bbox) == 4 {
		return BboxIntersectsPolygon(bbox, roiPolygon, shrinkFactor)
	}

	return false
}

// ─── Line Definition ─────────────────────────────────────────────────────

// LineDef defines a line segment for crossing detection.
type LineDef struct {
	ID     string
	Name   string
	X1, Y1 float64
	X2, Y2 float64
}

// GetID returns the line ID.
func (l *LineDef) GetID() string { return l.ID }

// Direction determines the crossing direction relative to the line.
func (l *LineDef) Direction(prevX, prevY, currX, currY float64) string {
	if !SegmentsIntersect(prevX, prevY, currX, currY, l.X1, l.Y1, l.X2, l.Y2) {
		return ""
	}
	cross := (currX-prevX)*(l.Y2-l.Y1) - (currY-prevY)*(l.X2-l.X1)
	if cross > 0 {
		return "forward"
	}
	return "backward"
}

// SegmentsIntersect tests whether two line segments intersect.
func SegmentsIntersect(x1, y1, x2, y2, x3, y3, x4, y4 float64) bool {
	p1 := Point{x1, y1}
	q1 := Point{x2, y2}
	p2 := Point{x3, y3}
	q2 := Point{x4, y4}

	o1 := orientation(p1, q1, p2)
	o2 := orientation(p1, q1, q2)
	o3 := orientation(p2, q2, p1)
	o4 := orientation(p2, q2, q1)

	if o1 != o2 && o3 != o4 {
		return true
	}

	// Handle collinear overlap and touching endpoints.
	if o1 == 0 && onSegment(p1, p2, q1) {
		return true
	}
	if o2 == 0 && onSegment(p1, q2, q1) {
		return true
	}
	if o3 == 0 && onSegment(p2, p1, q2) {
		return true
	}
	if o4 == 0 && onSegment(p2, q1, q2) {
		return true
	}

	return false
}

// m3: removed unused crossProduct helper.

// ─── Spatial Index ───────────────────────────────────────────────────────

// SpatialIndex provides a grid-based spatial index for ROI lookups.
type SpatialIndex struct {
	gridWidth  int
	gridHeight int
	cells      map[gridKey][]*types.ROI
	mu         sync.RWMutex
}

type gridKey struct {
	gx int
	gy int
}

// NewSpatialIndex creates a new spatial index for the given frame dimensions.
func NewSpatialIndex(frameWidth, frameHeight int) *SpatialIndex {
	// m9: 使用包级常量 defaultCellSize。
	cellSize := defaultCellSize
	gw := frameWidth/cellSize + 1
	gh := frameHeight/cellSize + 1
	return &SpatialIndex{
		gridWidth:  gw,
		gridHeight: gh,
		cells:      make(map[gridKey][]*types.ROI),
	}
}

// Rebuild rebuilds the spatial index from the given ROIs.
func (si *SpatialIndex) Rebuild(rois []*types.ROI) {
	si.mu.Lock()
	defer si.mu.Unlock()

	si.cells = make(map[gridKey][]*types.ROI)

	for _, roi := range rois {
		if roi == nil || len(roi.Polygon) < 3 {
			continue
		}

		minX, minY, maxX, maxY := boundingBox(roi.Polygon)

		// m9: 使用包级常量 defaultCellSize 替代硬编码 10000。
		gxMin := minX / (defaultCellSize/si.gridWidth + 1)
		gyMin := minY / (defaultCellSize/si.gridHeight + 1)
		gxMax := maxX / (defaultCellSize/si.gridWidth + 1)
		gyMax := maxY / (defaultCellSize/si.gridHeight + 1)

		for gx := gxMin; gx <= gxMax; gx++ {
			for gy := gyMin; gy <= gyMax; gy++ {
				key := gridKey{gx: gx, gy: gy}
				si.cells[key] = append(si.cells[key], roi)
			}
		}
	}
}

// Query returns ROIs that may contain the given point.
func (si *SpatialIndex) Query(x, y int) []*types.ROI {
	si.mu.RLock()
	defer si.mu.RUnlock()

	// m9: 使用包级常量 defaultCellSize 替代硬编码 10000。
	gx := x / (defaultCellSize/si.gridWidth + 1)
	gy := y / (defaultCellSize/si.gridHeight + 1)

	key := gridKey{gx: gx, gy: gy}
	rois := si.cells[key]

	seen := make(map[string]bool)
	result := make([]*types.ROI, 0, len(rois))
	for _, roi := range rois {
		if !seen[roi.ID] {
			seen[roi.ID] = true
			result = append(result, roi)
		}
	}
	return result
}

// Clear removes all entries from the spatial index.
func (si *SpatialIndex) Clear() {
	si.mu.Lock()
	defer si.mu.Unlock()
	si.cells = make(map[gridKey][]*types.ROI)
}

func boundingBox(polygon []image.Point) (minX, minY, maxX, maxY int) {
	if len(polygon) == 0 {
		return 0, 0, 0, 0
	}
	minX = polygon[0].X
	minY = polygon[0].Y
	maxX = polygon[0].X
	maxY = polygon[0].Y

	for _, p := range polygon[1:] {
		if p.X < minX {
			minX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	return
}

// ─── Mask Polygon ────────────────────────────────────────────────────────

// ExtractMaskPolygon extracts a simplified polygon from a segmentation mask.
func ExtractMaskPolygon(mask *image.Gray, frameWidth, frameHeight int) []Point {
	if mask == nil {
		return nil
	}

	bounds := mask.Bounds()
	maskW := bounds.Dx()
	maskH := bounds.Dy()

	contour := utils.FindContour(mask)
	if len(contour) < 3 {
		return nil
	}

	simplified := utils.DouglasPeucker(contour, 1.0)

	scaleX := float64(frameWidth) / float64(maskW)
	scaleY := float64(frameHeight) / float64(maskH)

	polygon := make([]Point, len(simplified))
	for i, pt := range simplified {
		polygon[i].X = float64(pt.X) * scaleX / float64(frameWidth)
		polygon[i].Y = float64(pt.Y) * scaleY / float64(frameHeight)
	}

	return polygon
}
