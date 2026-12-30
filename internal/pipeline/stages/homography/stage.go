package homography

import (
	"fmt"
	"math"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// HomographyConfig — 单应性变换参数
type HomographyConfig struct {
	SrcPointsRef string  `json:"src_points_ref" title:"Source Points (image)" desc:"Spatial asset with calibrated points in the video frame" raven_ref:"asset" raven_asset_kind:"calibration" required:"true"`
	EmaAlpha     float64 `json:"ema_alpha" title:"EMA Smooth Alpha" default:"0.2" minimum:"0.01" maximum:"1.0" raven_step:"0.05" desc:"Position smoothing factor (lower = smoother)"`
	Scale        int     `json:"scale" title:"Miniature Scale (px/m)" default:"40" minimum:"10" maximum:"200"`
	CourtWidthM  float64 `json:"court_width_m" title:"Court Width (m)" default:"10.97" minimum:"1.0" maximum:"200.0"`
	CourtHeightM float64 `json:"court_height_m" title:"Court Height (m)" default:"23.77" minimum:"1.0" maximum:"200.0"`
}

// DefaultHomographyConfig returns the default config.
func DefaultHomographyConfig() *HomographyConfig {
	cfg, _ := core.ParseConfig[HomographyConfig](map[string]any{
		"ema_alpha":      0.2,
		"scale":          40,
		"court_width_m":  10.97,
		"court_height_m": 23.77,
	})
	return cfg
}

// Mat3x3 — 3x3 矩阵（行优先存储）
type Mat3x3 [9]float64

// At returns the element at row i, column j.
func (m *Mat3x3) At(i, j int) float64 {
	return m[i*3+j]
}

// Set sets the element at row i, column j.
func (m *Mat3x3) Set(i, j int, v float64) {
	m[i*3+j] = v
}

// WorldPosition — 世界坐标位置
type WorldPosition struct {
	TrackID    int
	XMeters    float64 // 世界坐标 X（米）
	YMeters    float64 // 世界坐标 Y（米）
	SmoothX    float64 // EMA 平滑后 X
	SmoothY    float64 // EMA 平滑后 Y
	LastUpdate time.Time
}

// HomographyResult — StageData 中的单应性变换结果
type HomographyResult struct {
	Positions map[int]*WorldPosition // trackID → world position
	HMatrix   *Mat3x3                // 3x3 单应性矩阵
	Scale     int
	MapWidth  int // 缩略图宽度（像素）
	MapHeight int // 缩略图高度（像素）
}

// HomographyStage — 单应性变换 + 坐标映射 + EMA 平滑
//
// 算法来源：field_homograph.ipynb
//   - DLT 单应性矩阵 H：将像素 (x,y) 映射到世界坐标 (mx,my)
//   - 坐标变换：[mx, my, 1]^T = H × [x, y, 1]^T，归一化 w
//   - EMA 平滑：smooth = alpha * current + (1-alpha) * previous
//   - 缩略图渲染：世界坐标 × scale → 像素坐标
type HomographyStage struct {
	Cfg         *HomographyConfig
	HMatrix     *Mat3x3                // 3x3 单应性矩阵
	Smoothed    map[int]*WorldPosition // trackID → 平滑后位置
	Log         *zap.SugaredLogger
	MatrixBuilt bool
}

func NewHomographyStage(cfg *HomographyConfig) *HomographyStage {
	if cfg == nil {
		cfg = DefaultHomographyConfig()
	}
	return &HomographyStage{
		Cfg:      cfg,
		Smoothed: make(map[int]*WorldPosition),
		Log:      logger.With(zap.String("stage", "homography")),
	}
}

func (s *HomographyStage) Name() string { return core.StageHomography }

func (s *HomographyStage) ShouldProcess(ctx *core.PipelineContext) bool {
	return len(ctx.Detections) > 0 && s.MatrixBuilt
}

func (s *HomographyStage) Process(ctx *core.PipelineContext) error {
	alpha := s.Cfg.EmaAlpha

	for _, det := range ctx.Detections {
		if det.TrackID <= 0 {
			continue
		}

		// 使用检测框底部中心点作为脚部位置（更准确的地面投影）
		footX := float64(det.Box.Min.X+det.Box.Max.X) / 2.0
		footY := float64(det.Box.Max.Y) // 底部中心

		// 单应性变换：像素 → 世界坐标
		worldX, worldY := s.transformPoint(footX, footY)
		if math.IsNaN(worldX) || math.IsNaN(worldY) {
			continue
		}

		// EMA 平滑
		wp, exists := s.Smoothed[det.TrackID]
		if !exists {
			wp = &WorldPosition{
				TrackID:    det.TrackID,
				XMeters:    worldX,
				YMeters:    worldY,
				LastUpdate: ctx.Timestamp,
			}
			s.Smoothed[det.TrackID] = wp
		} else {
			wp.SmoothX = alpha*worldX + (1-alpha)*wp.SmoothX
			wp.SmoothY = alpha*worldY + (1-alpha)*wp.SmoothY
			wp.XMeters = worldX
			wp.YMeters = worldY
			wp.LastUpdate = ctx.Timestamp
		}

		// 写入 Detection 属性
		if det.Attributes == nil {
			det.Attributes = make(map[string]any)
		}
		det.Attributes["world_x"] = math.Round(wp.SmoothX*100) / 100
		det.Attributes["world_y"] = math.Round(wp.SmoothY*100) / 100
	}

	// 清理过期 Track（30秒无更新）
	cutoff := ctx.Timestamp.Add(-30 * time.Second)
	for id, wp := range s.Smoothed {
		if wp.LastUpdate.Before(cutoff) {
			delete(s.Smoothed, id)
		}
	}

	// 写入 StageData
	pad := 2.5 // 世界坐标边距（米）
	scale := s.Cfg.Scale
	mapW := int((s.Cfg.CourtWidthM + 2*pad) * float64(scale))
	mapH := int((s.Cfg.CourtHeightM + 2*pad) * float64(scale))

	// C5: 深拷贝 Smoothed map + WorldPosition 指针后写入 StageData，
	// 避免下游跨帧使用时被本 Stage 下一帧原地修改（SmoothX/SmoothY 累加）篡改
	positionsCopy := make(map[int]*WorldPosition, len(s.Smoothed))
	for id, wp := range s.Smoothed {
		wpCopy := *wp
		positionsCopy[id] = &wpCopy
	}
	result := &HomographyResult{
		Positions: positionsCopy,
		HMatrix:   s.HMatrix,
		Scale:     scale,
		MapWidth:  mapW,
		MapHeight: mapH,
	}
	core.SetStageData(ctx, string(core.DataWorldPositions), result)

	if ctx.FrameID%100 == 0 && len(s.Smoothed) > 0 {
		s.Log.Debugw("homography stats",
			"activeTracks", len(s.Smoothed),
			"alpha", alpha,
		)
	}

	return nil
}

// transformPoint — 使用单应性矩阵将像素坐标变换为世界坐标
// 数学公式：[mx, my, w]^T = H × [x, y, 1]^T，归一化：mx/w, my/w
func (s *HomographyStage) transformPoint(px, py float64) (float64, float64) {
	if s.HMatrix == nil {
		return math.NaN(), math.NaN()
	}

	h := s.HMatrix
	wx := h.At(0, 0)*px + h.At(0, 1)*py + h.At(0, 2)
	wy := h.At(1, 0)*px + h.At(1, 1)*py + h.At(1, 2)
	w := h.At(2, 0)*px + h.At(2, 1)*py + h.At(2, 2)

	if math.Abs(w) < 1e-10 {
		return math.NaN(), math.NaN()
	}

	return wx / w, wy / w
}

// SetHomographyMatrix — 设置单应性矩阵（从校准资产加载后调用）
// srcPts 和 dstPts 长度必须相同且 >= 4
// 使用 DLT (Direct Linear Transform) + Jacobi SVD 计算
func (s *HomographyStage) SetHomographyMatrix(srcPts, dstPts []struct{ X, Y float64 }) error {
	n := len(srcPts)
	if n < 4 || n != len(dstPts) {
		return fmt.Errorf("need at least 4 point correspondences, got %d", n)
	}

	// 构建 2n × 9 矩阵 A
	rows := 2 * n
	A := make([][]float64, rows)
	for i := range A {
		A[i] = make([]float64, 9)
	}

	for i := 0; i < n; i++ {
		sx, sy := srcPts[i].X, srcPts[i].Y
		dx, dy := dstPts[i].X, dstPts[i].Y

		// 第一行：[-sx, -sy, -1, 0, 0, 0, dx*sx, dx*sy, dx]
		A[2*i][0] = -sx
		A[2*i][1] = -sy
		A[2*i][2] = -1
		A[2*i][3] = 0
		A[2*i][4] = 0
		A[2*i][5] = 0
		A[2*i][6] = dx * sx
		A[2*i][7] = dx * sy
		A[2*i][8] = dx

		// 第二行：[0, 0, 0, -sx, -sy, -1, dy*sx, dy*sy, dy]
		A[2*i+1][0] = 0
		A[2*i+1][1] = 0
		A[2*i+1][2] = 0
		A[2*i+1][3] = -sx
		A[2*i+1][4] = -sy
		A[2*i+1][5] = -1
		A[2*i+1][6] = dy * sx
		A[2*i+1][7] = dy * sy
		A[2*i+1][8] = dy
	}

	// 计算 A^T A 的最小特征值对应的特征向量
	// A^T A 是 9×9 对称矩阵
	ata := matMulATB(A, 9)

	// 使用 Jacobi 特征值分解求最小特征值对应的特征向量
	h, err := jacobiEigenvectorMin(ata, 9)
	if err != nil {
		return fmt.Errorf("homography DLT failed: %w", err)
	}

	s.HMatrix = &Mat3x3{h[0], h[1], h[2], h[3], h[4], h[5], h[6], h[7], h[8]}
	s.MatrixBuilt = true

	s.Log.Infow("homography matrix built",
		"points", n,
		"matrix", fmt.Sprintf("[%.4f %.4f %.4f; %.4f %.4f %.4f; %.4f %.4f %.4f]",
			h[0], h[1], h[2], h[3], h[4], h[5], h[6], h[7], h[8]),
	)

	return nil
}

// matMulATB computes A^T × A for an m×n matrix A, returning n×n result
func matMulATB(A [][]float64, n int) [][]float64 {
	result := make([][]float64, n)
	for i := range result {
		result[i] = make([]float64, n)
	}

	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			sum := 0.0
			for _, row := range A {
				sum += row[i] * row[j]
			}
			result[i][j] = sum
		}
	}
	return result
}

// jacobiEigenvectorMin — Jacobi 迭代法求对称矩阵最小特征值对应的特征向量
func jacobiEigenvectorMin(M [][]float64, n int) ([]float64, error) {
	// 复制矩阵
	V := make([][]float64, n)
	for i := range V {
		V[i] = make([]float64, n)
		V[i][i] = 1.0
	}

	A := make([][]float64, n)
	for i := range A {
		A[i] = make([]float64, n)
		copy(A[i], M[i])
	}

	maxIter := 1000
	tol := 1e-10

	for iter := 0; iter < maxIter; iter++ {
		// 找最大非对角元素
		maxVal := 0.0
		p, q := 0, 1
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if math.Abs(A[i][j]) > maxVal {
					maxVal = math.Abs(A[i][j])
					p, q = i, j
				}
			}
		}

		if maxVal < tol {
			break
		}

		// 计算 Jacobi 旋转角
		app, aqq, apq := A[p][p], A[q][q], A[p][q]
		theta := 0.0
		if math.Abs(app-aqq) < 1e-15 {
			theta = math.Pi / 4
		} else {
			theta = 0.5 * math.Atan2(2*apq, app-aqq)
		}

		c := math.Cos(theta)
		s := math.Sin(theta)

		// 更新 A
		for i := 0; i < n; i++ {
			if i == p || i == q {
				continue
			}
			aip := A[i][p]
			aiq := A[i][q]
			A[i][p] = c*aip + s*aiq
			A[p][i] = A[i][p]
			A[i][q] = -s*aip + c*aiq
			A[q][i] = A[i][q]
		}

		A[p][p] = c*c*app + 2*s*c*apq + s*s*aqq
		A[q][q] = s*s*app - 2*s*c*apq + c*c*aqq
		A[p][q] = 0
		A[q][p] = 0

		// 更新 V
		for i := 0; i < n; i++ {
			vip := V[i][p]
			viq := V[i][q]
			V[i][p] = c*vip + s*viq
			V[i][q] = -s*vip + c*viq
		}
	}

	// 找最小特征值
	minVal := A[0][0]
	minIdx := 0
	for i := 1; i < n; i++ {
		if A[i][i] < minVal {
			minVal = A[i][i]
			minIdx = i
		}
	}

	// 返回对应特征向量
	vec := make([]float64, n)
	for i := 0; i < n; i++ {
		vec[i] = V[i][minIdx]
	}

	return vec, nil
}

// Ensure HomographyStage implements PipelineStage
var _ core.PipelineStage = (*HomographyStage)(nil)

// m7: removed pseudo-use `var _ = func() {...}` guard for HomographyResult
// and unused import guard (`var _ = time.Since`). `time` import retained (used elsewhere).
