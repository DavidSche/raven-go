package tracker

import (
	"math"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/tracker/kalman"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 命名常量 ────────────────────────────────────────────
// 集中管理跟踪器中所有阈值和调参数值，便于测试验证和统一调优。
const (
	// sameTargetIoUThresh: sameTargetBoxes 中 IoU 判据阈值。
	// 超过此值认为两个框指向同一目标（不论中心距离）。
	sameTargetIoUThresh float32 = 0.6

	// 速度感知 centerRatio 分档阈值（单位 px/ms，即像素/毫秒）。
	// 基于 30fps 下典型人体运动速度标定：
	//   - 静止/慢速 (≤0.15 px/ms ≈ 5px/帧)：中心偏移小，用紧凑阈值
	//   - 中速 (0.15~0.4 px/ms ≈ 5~13px/帧)：正常走动，覆盖中等残影偏移
	//   - 快速 (0.4~1.0 px/ms ≈ 13~33px/帧)：快走/跑步，覆盖大幅度残影偏移
	//   - 超高速 (>1.0 px/ms ≈ >33px/帧)：冲刺/快速奔跑，覆盖极大分离的残影偏移
	speedSlowMax   float64 = 0.15
	speedMediumMax float64 = 0.4
	speedHighMax   float64 = 1.0

	// centerRatio 分档值：中心距离 < ratio * 平均尺寸 时视为同一目标。
	//   - 0.65：静止/慢速，避免误合并相邻独立目标（间距通常 > 0.65*尺寸）
	//   - 0.8：中速走动，覆盖运动残影中心偏移（通常 < 0.8*尺寸）
	//   - 1.0：快速运动，覆盖大幅度残影偏移
	//   - 1.2：超高速运动，覆盖极端分离的残影偏移（如跑步冲刺时检测器输出分离框）
	centerRatioStationary float32 = 0.65
	centerRatioMedium     float32 = 0.8
	centerRatioFast       float32 = 1.0
	centerRatioVeryFast   float32 = 1.2

	// preTrackNMSDefaultRatio: 无速度历史时（首帧/重置后）预跟踪 NMS 的默认 centerRatio。
	preTrackNMSDefaultRatio float32 = 0.8

	// minDedupRatio: tracked 内部去重的 centerRatio 下限。
	// 新建 track velocity=0 时 dynamicCenterRatio 返回 0.6，
	// 但走动残影中心偏移可能超过 0.6*refSize，强制下限 0.8 覆盖此场景。
	minDedupRatio float32 = 0.8

	// velocitySmoothingAlpha: 速度 EMA 平滑系数。
	// 值越大越偏向新观测，值越小越平滑。0.5 平衡响应性和稳定性。
	velocitySmoothingAlpha float64 = 0.5

	// classSpeedCacheAlpha: 类级速度缓存 EMA 平滑系数。
	// 比 velocitySmoothingAlpha 更平滑（0.3），因为类级聚合已降低噪声。
	classSpeedCacheAlpha float64 = 0.3

	// ─── 关联与去重参数 ───

	// iouSimilarityThresh: calcIouDistance 中 IoU 低于此值时切换到中心距离相似度。
	// 设为 0.1 意味着仅有微量重叠时使用标准 IoU 代价，低于此值才启用中心距离辅助关联。
	iouSimilarityThresh float32 = 0.1

	// duplicateCostThresh: removeDuplicateTracklets 中 IoU 代价低于此值（即 IoU > 0.85）
	// 时认为两条 track 指向同一目标。0.15 = 1 - 0.85。
	duplicateCostThresh float32 = 0.15

	// matchThreshRound2: 第二轮匹配（低置信度检测 vs 未匹配轨迹）的代价阈值。
	// 低于第一轮的 MatchThresh(0.8)，允许低置信度检测在更宽松的条件下关联。
	matchThreshRound2 float32 = 0.5

	// matchThreshRound3: 第三轮匹配（未匹配高置信度检测 vs 非活跃 tentative 轨迹）的代价阈值。
	// 介于第一轮和第二轮之间，平衡匹配灵敏度和误关联风险。
	matchThreshRound3 float32 = 0.7

	// maxHistoryLen: 每条 track 保存的历史框上限，用于轨迹可视化/回溯。
	maxHistoryLen = 100

	// defaultFrameDtMs: 帧间隔默认值（30fps ≈ 33ms），在 PTS 异常时作为 fallback。
	defaultFrameDtMs = 33.0

	// ─── 速度自适应输出混合参数 ───
	// Kalman 滤波器对快速移动目标存在固有滞后：
	//   预测步用旧速度外推 → 位置落后；更新步仅部分修正 → 输出仍在预测和检测之间。
	// 速度自适应混合根据目标当前速度动态调整 Kalman 框和检测框的权重：
	//   outputBox = (1-α) * kalmanBox + α * detectionBox
	// α 随速度增大，使快速移动时输出更贴近真实检测位置（减少滞后），
	// 静止时贴近 Kalman 平滑位置（减少抖动）。

	// outputBlendSpeedLow: 低于此速度时混合系数 = outputBlendAlphaLow（几乎纯 Kalman）。
	// 与 speedSlowMax 对齐（0.15 px/ms ≈ 5px/帧@30fps）。
	outputBlendSpeedLow float64 = 0.15

	// outputBlendSpeedHigh: 高于此速度时混合系数 = outputBlendAlphaHigh（大部分用检测）。
	// 与 speedMediumMax 对齐（0.4 px/ms ≈ 13px/帧@30fps）。
	outputBlendSpeedHigh float64 = 0.4

	// outputBlendAlphaLow: 低速时检测框权重（0.1 = 90% Kalman + 10% 检测）。
	// 保留少量检测权重避免极端情况下的纯 Kalman 漂移。
	outputBlendAlphaLow float32 = 0.1

	// outputBlendAlphaHigh: 高速时检测框权重（0.85 = 15% Kalman + 85% 检测）。
	// 保留少量 Kalman 权重避免检测器单帧噪声直接传递到输出。
	outputBlendAlphaHigh float32 = 0.85

	// ─── 超高速混合参数 ───
	// 超高速移动（speed > 1.0 px/ms ≈ >33px/帧@30fps）时，Kalman 预测严重滞后，
	// 即使 alpha=0.85 仍有明显偏差（实测 lagDist 可达 7+px）。
	// 此时几乎完全使用检测框，仅保留微量 Kalman 权重作为安全网。

	// outputBlendSpeedVeryHigh: 超过此速度时混合系数 = outputBlendAlphaVeryHigh。
	outputBlendSpeedVeryHigh float64 = 1.0

	// outputBlendAlphaVeryHigh: 超高速时检测框权重（0.95 = 5% Kalman + 95% 检测）。
	outputBlendAlphaVeryHigh float32 = 0.95

	// ─── 跨 class 抑制参数 ───
	// 检测器可能对同一目标同时输出不同 classID 的检测框（如 COCO person=0 和
	// 模型特定类别=58），导致同一目标产生两个不同 class 的 track。
	// 跨 class NMS 仅在 IoU 超过此阈值时抑制低分框，保守避免误杀不同目标。
	crossClassIoUThresh float32 = 0.6
)

// detectionToBox 将 types.Detection 转换为跟踪器内部 BoundingBox。
// 消除多处重复的 Box.Min/Max → X/Y/W/H 转换代码。
func detectionToBox(d *types.Detection) BoundingBox {
	return BoundingBox{
		X: float32(d.Box.Min.X),
		Y: float32(d.Box.Min.Y),
		W: float32(d.Box.Max.X - d.Box.Min.X),
		H: float32(d.Box.Max.Y - d.Box.Min.Y),
	}
}

// ByteTrackTracklet ByteTrack 轨迹
type ByteTrackTracklet struct {
	BaseTrack

	kf          *kalman.KalmanFilter8
	mean        kalman.Vec8
	cov         kalman.Matrix8
	isActivated bool

	// tentative 确认机制：需连续命中 minHits 次才激活输出
	minHits int

	// 速度估算
	vx float64
	vy float64

	// 历史记录
	history []types.BoundingBox
}

func newByteTrackTracklet(box BoundingBox, score float32, classID int, keyPoints []types.KeyPoint, kf *kalman.KalmanFilter8) *ByteTrackTracklet {
	return &ByteTrackTracklet{
		BaseTrack: BaseTrack{
			box:       box,
			state:     TrackNew,
			score:     score,
			classID:   classID,
			keyPoints: keyPoints,
		},
		kf:      kf,
		history: []types.BoundingBox{},
	}
}

func (t *ByteTrackTracklet) activate(frameID, trackID int, ts time.Time, minHits int) {
	if minHits < 1 {
		minHits = 1
	}
	t.minHits = minHits
	t.mean, t.cov = t.kf.Initiate(boxToXYAH(t.box))
	t.updateBox()
	t.trackID = trackID
	t.frameID = frameID
	t.startFrameID = frameID
	t.trackletLen = 1
	t.lastPTS = 0
	t.lastSeenTime = ts
	// tentative 确认机制：达到 minHits 才激活输出，否则保持 TrackNew
	if t.trackletLen >= minHits {
		t.state = TrackTracked
		t.isActivated = true
	} else {
		t.state = TrackNew
		t.isActivated = false
	}
}

func (t *ByteTrackTracklet) reActivate(newTrack *ByteTrackTracklet, frameID, newTrackID int, ts time.Time, metrics *MetricsAccumulator) {
	if t.kf == nil {
		// 防御：kf 缺失时直接采用检测框，跳过 Kalman 更新，避免 nil 解引用 panic。
		// 单临界区修复后理论上不会进入此分支，此处为兜底保护。
		t.box = newTrack.box
		if metrics != nil {
			metrics.IncKalmanFailure()
		}
	} else {
		t.kf.Update(&t.mean, &t.cov, boxToXYAH(newTrack.box))
		t.updateBox()
	}
	t.lastDetBox = newTrack.box
	t.state = TrackTracked
	t.isActivated = true
	t.score = newTrack.score
	t.keyPoints = newTrack.keyPoints
	if newTrackID >= 0 {
		t.trackID = newTrackID
	}
	t.frameID = frameID
	t.trackletLen = 0
	t.lastSeenTime = ts
	// 重置 lastPTS 为 0，使下一帧 updateVelocity 跳过速度计算。
	// 重激活前的 lastPTS 已过期（track 在 lost 中等待了多帧），
	// 用它计算速度会得到错误的大 dtMs 和接近 0 的速度。
	t.lastPTS = 0
	if metrics != nil {
		metrics.IncTrackReactivated()
	}
}

func (t *ByteTrackTracklet) predict() {
	if t.kf == nil {
		// 防御：kf 已释放时跳过预测，保留上一帧 box，避免 nil 解引用 panic。
		// 单临界区修复后 kf 不应再在受管轨迹上为 nil，此处为兜底保护。
		return
	}
	if t.state != TrackTracked {
		t.mean[7] = 0
	}
	t.kf.Predict(&t.mean, &t.cov)
}

func (t *ByteTrackTracklet) update(newTrack *ByteTrackTracklet, frameID int, pts time.Duration, ts time.Time, metrics *MetricsAccumulator) {
	// 保存上一帧的 PTS 和检测框，用于计算真实位移速度。
	// 必须在覆写 t.lastPTS 和 t.lastDetBox 之前保存。
	prevPTS := t.lastPTS
	prevDetBox := t.lastDetBox

	if t.kf == nil {
		// 防御：kf 缺失时直接采用检测框，跳过 Kalman 更新，避免 nil 解引用 panic。
		// 单临界区修复后理论上不会进入此分支，此处为兜底保护。
		t.box = newTrack.box
		if metrics != nil {
			metrics.IncKalmanFailure()
		}
	} else {
		ok := t.kf.Update(&t.mean, &t.cov, boxToXYAH(newTrack.box))
		if !ok {
			// Cholesky 失败：跳过本次更新，保留预测值
			if metrics != nil {
				metrics.IncKalmanFailure()
			}
		}
		t.updateBox()
	}
	t.lastDetBox = newTrack.box
	t.score = newTrack.score
	t.frameID = frameID
	t.trackletLen++
	t.lastPTS = pts
	t.lastSeenTime = ts
	t.keyPoints = newTrack.keyPoints
	// tentative 确认机制：累计连续命中次数，达到 minHits 才激活输出
	if !t.isActivated && t.trackletLen >= t.minHits {
		t.isActivated = true
	}
	if t.isActivated {
		t.state = TrackTracked
	}

	// 用真实检测位移计算速度（上一帧检测框 → 当前帧检测框），
	// 而非 Kalman 修正量（预测框→修正框，匀速时趋近 0）。
	t.updateVelocity(prevDetBox, newTrack.box, prevPTS, pts)

	newBox := t.box.ToTypesBox()
	t.history = append(t.history, newBox)
	if len(t.history) > maxHistoryLen {
		// m21: 使用 copy 释放底层数组头部，避免 re-slice (t.history[1:]) 持续
		// 持有底层数组头部导致内存无法回收。
		copy(t.history, t.history[1:])
		t.history = t.history[:len(t.history)-1]
	}
}

// releaseKF 释放关联的 KalmanFilter8 回对象池。
func (t *ByteTrackTracklet) releaseKF() {
	if t.kf != nil {
		kalman.ReleaseKalmanFilter8(t.kf)
		t.kf = nil
	}
}

func (t *ByteTrackTracklet) updateBox() {
	w := float32(t.mean[2] * t.mean[3])
	h := float32(t.mean[3])
	x := float32(t.mean[0]) - w/2
	y := float32(t.mean[1]) - h/2
	t.box = BoundingBox{X: x, Y: y, W: w, H: h}
}

// updateVelocity 根据相邻两帧的真实检测框位移计算速度（px/ms）。
// prevDetBox/curDetBox: 上一帧/当前帧的检测框（非 Kalman 框），
// prevPTS/curPTS: 上一帧/当前帧的 PTS。
// 用真实检测位移而非 Kalman 修正量，确保匀速运动时速度不为 0。
func (t *ByteTrackTracklet) updateVelocity(prevDetBox, curDetBox BoundingBox, prevPTS, curPTS time.Duration) {
	if prevPTS == 0 {
		// 首帧或重激活后无前序 PTS，跳过速度计算
		return
	}
	dtMs := (curPTS - prevPTS).Seconds() * 1000
	if dtMs <= 0 {
		dtMs = defaultFrameDtMs
	}
	dx := float64(curDetBox.X1() - prevDetBox.X1())
	dy := float64(curDetBox.Y1() - prevDetBox.Y1())
	rawVX := dx / dtMs
	rawVY := dy / dtMs
	t.vx = velocitySmoothingAlpha*rawVX + (1-velocitySmoothingAlpha)*t.vx
	t.vy = velocitySmoothingAlpha*rawVY + (1-velocitySmoothingAlpha)*t.vy
}

func boxToXYAH(b BoundingBox) kalman.Vec4 {
	return kalman.Vec4{
		float64(b.CX()),
		float64(b.CY()),
		float64(b.AspectRatio()),
		float64(b.H),
	}
}

// ─── ByteTracker ────────────────────────────────────────

// ByteTracker ByteTrack 跟踪器实现
type ByteTracker struct {
	cfg     Config
	matcher Matcher
	metrics MetricsAccumulator

	frameID      int
	trackIDCount int
	tracked      []*ByteTrackTracklet
	lost         []*ByteTrackTracklet
	removed      []*ByteTrackTracklet

	// classSpeedCache 存储每个 class 的历史平均速度（px/ms）。
	// 在每帧结束时从所有活跃 track 的速度更新，用于预跟踪 NMS 的速度感知：
	// 快速移动的目标使用更宽松的 centerRatio（覆盖更大残影偏移），
	// 静止目标使用更紧凑的 centerRatio（避免误合并相邻目标）。
	classSpeedCache map[int]float64

	mu  sync.RWMutex
	log *zap.SugaredLogger
}

// NewByteTracker 创建 ByteTrack 跟踪器
func NewByteTracker(cfg Config) *ByteTracker {
	return &ByteTracker{
		cfg:             cfg,
		matcher:         NewHungarianMatcher(),
		tracked:         make([]*ByteTrackTracklet, 0),
		lost:            make([]*ByteTrackTracklet, 0),
		removed:         make([]*ByteTrackTracklet, 0),
		classSpeedCache: make(map[int]float64),
		log:             logger.With(zap.String("component", "byte_tracker")),
	}
}

// nmsBySameTarget 对检测列表做 NMS，使用 sameTargetBoxes 判据（IoU 或中心距离）。
// 用于在跟踪前抑制检测器对同一目标输出的分离运动残影框（IoU 低但中心接近）。
// 同 class 间用 sameTargetBoxes（IoU + 中心距离）抑制；
// 跨 class 间仅当 IoU > crossClassIoUThresh 时抑制低分框（保守策略，避免误杀不同目标）。
// centerRatio 控制同 class 的中心距离阈值。
func nmsBySameTarget(dets []*types.Detection, centerRatio float32) []*types.Detection {
	if len(dets) <= 1 {
		return dets
	}
	sorted := make([]*types.Detection, len(dets))
	copy(sorted, dets)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Score > sorted[j].Score
	})
	suppressed := make([]bool, len(sorted))
	result := make([]*types.Detection, 0, len(sorted))
	for i, d := range sorted {
		if suppressed[i] {
			continue
		}
		result = append(result, d)
		boxI := detectionToBox(d)
		for j := i + 1; j < len(sorted); j++ {
			if suppressed[j] {
				continue
			}
			boxJ := detectionToBox(sorted[j])
			if d.ClassID == sorted[j].ClassID {
				// 同 class：用 sameTargetBoxes（IoU + 中心距离）
				if sameTargetBoxes(boxI, boxJ, centerRatio) {
					suppressed[j] = true
				}
			} else {
				// 跨 class：仅当 IoU 超过 crossClassIoUThresh 时抑制
				// 检测器可能对同一目标同时输出不同 classID 的框（如 person=0 和特定类=58）
				if computeIoU(boxI, boxJ) > crossClassIoUThresh {
					suppressed[j] = true
				}
			}
		}
	}
	return result
}

// logNmsDiagnostics 记录预跟踪 NMS 的诊断信息：检测对的 IoU、中心距离、阈值、抑制决策。
// 同 class 和跨 class 检测对均记录，用于诊断"走动双框"问题的根因。
func (bt *ByteTracker) logNmsDiagnostics(original, after []*types.Detection, centerRatio float32) {
	// 构建 after 列表中检测框的快速查找集合（按指针地址）
	afterSet := make(map[*types.Detection]bool, len(after))
	for _, d := range after {
		afterSet[d] = true
	}

	for i := 0; i < len(original); i++ {
		for j := i + 1; j < len(original); j++ {
			sameClass := original[i].ClassID == original[j].ClassID
			boxI := detectionToBox(original[i])
			boxJ := detectionToBox(original[j])
			iou := computeIoU(boxI, boxJ)
			dx := boxI.CX() - boxJ.CX()
			dy := boxI.CY() - boxJ.CY()
			dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
			refSize := (boxI.W + boxI.H + boxJ.W + boxJ.H) / 4

			var sameTarget bool
			var threshold float32
			if sameClass {
				threshold = centerRatio * refSize
				sameTarget = sameTargetBoxes(boxI, boxJ, centerRatio)
			} else {
				threshold = crossClassIoUThresh
				sameTarget = iou > crossClassIoUThresh
			}
			// jSuppressed 确认低分框 j 是否确实被移除
			jSuppressed := sameTarget && !afterSet[original[j]]
			bt.log.Infow("pre-track NMS diagnostic",
				"frameID", bt.frameID,
				"classIDI", original[i].ClassID,
				"classIDJ", original[j].ClassID,
				"sameClass", sameClass,
				"scoreI", original[i].Score,
				"scoreJ", original[j].Score,
				"boxI", []float32{boxI.X, boxI.Y, boxI.W, boxI.H},
				"boxJ", []float32{boxJ.X, boxJ.Y, boxJ.W, boxJ.H},
				"iou", iou,
				"centerDist", dist,
				"refSize", refSize,
				"threshold", threshold,
				"centerRatio", centerRatio,
				"sameTarget", sameTarget,
				"jSuppressed", jSuppressed,
				"afterCount", len(after),
			)
		}
	}
}

// Update 更新跟踪状态
func (bt *ByteTracker) Update(ctx *FrameContext, detections []*types.Detection) []*types.Detection {
	// 持锁覆盖整个 Update（单临界区 + defer）。
	// 历史实现分两段临界区（Lock@448→Unlock@512，Lock@576→Unlock@844），中间留出
	// “无锁匹配窗口”。该窗口允许并发 Reset()（停止通道时调用）对 pool 中引用的
	// tracklet 执行 releaseKF() 置 kf=nil，随后 reActivate/update 对 nil kf 解引用
	// 触发 panic；且第二段无 defer，panic 后 bt.mu 永不释放，worker 阻塞、画面静止、
	// 停止通道卡死。合并为单临界区后：calcIouDistance/matcher.Match/updateClassSpeedCache
	// 均不获取 bt.mu，持锁期间无自死锁风险；同时彻底消除与 Reset 的数据竞争。
	bt.mu.Lock()
	defer bt.mu.Unlock()
	bt.frameID++
	pts := ctx.PTS
	ts := ctx.Timestamp
	if ts.IsZero() {
		ts = time.Now()
	}

	// P6: 预跟踪 NMS — 在检测框进入跟踪流程前，用中心距离判据抑制同一目标的运动残影框。
	// 检测器在目标快速移动时常输出分离的"运动残影"检测框（IoU 低但中心接近），
	// 若不抑制会为每个残影框创建独立 track，导致"移动目标出现多个框"。
	// centerRatio 根据历史速度动态调整：快速目标用更宽阈值覆盖大偏移，静止用紧凑阈值避免误合并。
	nmsRatio := bt.speedAwareCenterRatio()
	originalDets := detections
	detections = nmsBySameTarget(detections, nmsRatio)

	// 诊断日志：当有 2+ 同类检测时，记录 NMS 前后的检测框坐标和抑制决策
	if len(originalDets) >= 2 && bt.frameID%30 == 0 {
		bt.logNmsDiagnostics(originalDets, detections, nmsRatio)
	}

	stdWeightPos := bt.cfg.StdWeightPosition
	if stdWeightPos <= 0 {
		stdWeightPos = 1.0 / 20
	}
	stdWeightVel := bt.cfg.StdWeightVelocity
	if stdWeightVel <= 0 {
		stdWeightVel = 1.0 / 160
	}

	// 分离高/低置信度检测
	var detHigh, detLow []*ByteTrackTracklet
	for _, det := range detections {
		rect := detectionToBox(det)
		// M18: 从对象池获取 KalmanFilter8，避免热路径每检测堆分配（含 8×8 矩阵初始化）。
		// 移除的 tracklet 在 MarkRemoved 后立即 Release 回池，Reset 时释放全部。
		kf := kalman.AcquireKalmanFilter8(stdWeightPos, stdWeightVel)
		strack := newByteTrackTracklet(rect, det.Score, det.ClassID, det.KeyPoints, kf)
		if det.Score >= bt.cfg.TrackThresh {
			detHigh = append(detHigh, strack)
		} else {
			detLow = append(detLow, strack)
		}
	}

	// 分离活跃/非活跃轨迹
	var active, nonActive []*ByteTrackTracklet
	for _, t := range bt.tracked {
		if !t.isActivated {
			nonActive = append(nonActive, t)
		} else {
			active = append(active, t)
		}
	}

	pool := jointTracklets(active, bt.lost)

	// 预测
	for _, t := range pool {
		t.predict()
	}

	// ── 第一轮：高置信度检测 vs 活跃+丢失轨迹 ──
	// bt.mu 由 Update 顶部 defer 统一释放，此处不再手动 Unlock，
	// 保证匹配期间 pool 中的 tracklet 仍受锁保护（消除与并发 Reset 的竞争）。
	costMatrix1 := bt.calcIouDistance(pool, detHigh)

	var matches1 [][2]int
	var unmatchTrack1, unmatchDet1 []int
	if len(pool) == 0 {
		// No existing tracks — all detections are unmatched
		for i := range detHigh {
			unmatchDet1 = append(unmatchDet1, i)
		}
	} else if len(detHigh) == 0 {
		// No detections — all tracks are unmatched
		for i := range pool {
			unmatchTrack1 = append(unmatchTrack1, i)
		}
	} else {
		matches1, unmatchTrack1, unmatchDet1 = bt.matcher.Match(costMatrix1, bt.cfg.MatchThresh)
	}

	// 构建第二轮输入
	var remainTracked []*ByteTrackTracklet
	for _, idx := range unmatchDet1 {
		if idx < len(detHigh) {
			remainTracked = append(remainTracked, detHigh[idx])
		}
	}
	var remainDet []*ByteTrackTracklet
	for _, idx := range unmatchTrack1 {
		if idx < len(pool) && pool[idx].state == TrackTracked {
			remainDet = append(remainDet, pool[idx])
		}
	}

	// ── 第二轮：低置信度检测 vs 未匹配的跟踪轨迹 ──
	var matches2 [][2]int
	var unmatchTrack2 []int
	if len(remainDet) > 0 && len(detLow) > 0 {
		costMatrix2 := bt.calcIouDistance(remainDet, detLow)
		matches2, unmatchTrack2, _ = bt.matcher.Match(costMatrix2, matchThreshRound2)
	} else if len(remainDet) > 0 {
		unmatchTrack2 = make([]int, len(remainDet))
		for i := range unmatchTrack2 {
			unmatchTrack2[i] = i
		}
	}

	// ── 第三轮：未匹配的高置信度检测 vs 非活跃轨迹 ──
	var matches3 [][2]int
	var unmatchUnconfirmed, unmatchDet3 []int
	if len(nonActive) > 0 && len(remainTracked) > 0 {
		costMatrix3 := bt.calcIouDistance(nonActive, remainTracked)
		matches3, unmatchUnconfirmed, unmatchDet3 = bt.matcher.Match(costMatrix3, matchThreshRound3)
	} else if len(nonActive) > 0 {
		unmatchUnconfirmed = make([]int, len(nonActive))
		for i := range unmatchUnconfirmed {
			unmatchUnconfirmed[i] = i
		}
	} else if len(remainTracked) > 0 {
		unmatchDet3 = make([]int, len(remainTracked))
		for i := range unmatchDet3 {
			unmatchDet3[i] = i
		}
	}

	// ── 应用结果 ──
	// bt.mu 自 Update 顶部一直持有，无需再次 Lock。
	currentTracked := make([]*ByteTrackTracklet, 0, len(matches1))
	refindStracks := make([]*ByteTrackTracklet, 0, len(matches1))

	// 第一轮匹配
	for _, m := range matches1 {
		if m[0] >= len(pool) || m[1] >= len(detHigh) {
			continue
		}
		track := pool[m[0]]
		det := detHigh[m[1]]
		if track.state == TrackTracked {
			track.update(det, bt.frameID, pts, ts, &bt.metrics)
			bt.metrics.IncMatch()
			currentTracked = append(currentTracked, track)
		} else {
			track.reActivate(det, bt.frameID, -1, ts, &bt.metrics)
			bt.metrics.IncMatch()
			refindStracks = append(refindStracks, track)
		}
	}

	// 第二轮匹配
	var currentLost []*ByteTrackTracklet
	for _, m := range matches2 {
		if m[0] >= len(remainDet) || m[1] >= len(detLow) {
			continue
		}
		track := remainDet[m[0]]
		det := detLow[m[1]]
		if track.state == TrackTracked {
			track.update(det, bt.frameID, pts, ts, &bt.metrics)
			bt.metrics.IncMatch()
			currentTracked = append(currentTracked, track)
		} else {
			track.reActivate(det, bt.frameID, -1, ts, &bt.metrics)
			bt.metrics.IncMatch()
			refindStracks = append(refindStracks, track)
		}
	}

	for _, idx := range unmatchTrack2 {
		if idx < len(remainDet) {
			track := remainDet[idx]
			if track.state != TrackLost {
				track.MarkLost()
				bt.metrics.IncMiss()
				currentLost = append(currentLost, track)
			}
		}
	}

	// 第三轮匹配
	var currentRemoved []*ByteTrackTracklet
	for _, m := range matches3 {
		if m[0] >= len(nonActive) || m[1] >= len(remainTracked) {
			continue
		}
		nonActive[m[0]].update(remainTracked[m[1]], bt.frameID, pts, ts, &bt.metrics)
		bt.metrics.IncMatch()
		currentTracked = append(currentTracked, nonActive[m[0]])
	}

	for _, idx := range unmatchUnconfirmed {
		if idx < len(nonActive) {
			track := nonActive[idx]
			track.MarkRemoved()
			track.releaseKF()
			bt.metrics.IncTrackRemoved()
			currentRemoved = append(currentRemoved, track)
		}
	}

	// P5: 收集本轮已匹配 track 的检测框，用于抑制同一目标的重复未匹配检测。
	// 快速移动时检测器可能对同一目标输出多个分离框（运动残影），NMS 因 IoU 低无法抑制，
	// 若不处理会为每个残影框创建独立 track，导致“移动目标出现两个接近的目标框”。
	// 在创建新 track 前，若候选检测落在某已匹配同类检测附近（sameTargetBoxes），
	// 视为同一目标的重复检测并抑制，从源头避免同一目标分裂为两个并行 track。
	matchedRefs := make([]matchedDetRef, 0, len(currentTracked)+len(refindStracks))
	collectRef := func(t *ByteTrackTracklet) {
		b := t.lastDetBox
		if b.W <= 0 || b.H <= 0 {
			b = t.box
		}
		matchedRefs = append(matchedRefs, matchedDetRef{
			box:     b,
			score:   t.score,
			classID: t.classID,
			vx:      t.vx,
			vy:      t.vy,
		})
	}
	for _, t := range currentTracked {
		collectRef(t)
	}
	for _, t := range refindStracks {
		collectRef(t)
	}

	// 新轨迹初始化
	for _, idx := range unmatchDet3 {
		if idx >= len(remainTracked) {
			continue
		}
		track := remainTracked[idx]
		if track.score < bt.cfg.HighThresh {
			continue
		}
		// P5: 抑制已被某已匹配同类检测覆盖的重复检测（同目标运动残影）
		if isDuplicateOfMatched(track.box, track.classID, track.score, matchedRefs) {
			track.MarkRemoved()
			track.releaseKF()
			bt.metrics.IncTrackRemoved()
			currentRemoved = append(currentRemoved, track)
			continue
		}
		bt.trackIDCount++
		track.activate(bt.frameID, bt.trackIDCount, ts, bt.cfg.MinConsecutiveFrames)
		track.lastPTS = pts
		bt.metrics.IncTrackCreated()
		currentTracked = append(currentTracked, track)
	}

	// 超时移除
	maxTimeLost := int(float32(bt.cfg.FrameRate)/30.0*float32(bt.cfg.TrackBuffer) + 0.5)
	if maxTimeLost < 1 {
		maxTimeLost = 1
	}
	for _, t := range bt.lost {
		if bt.frameID-t.frameID > maxTimeLost {
			// M18 defensive guard: 跳过已被重激活的 tracklet，防止未来代码变更引入 nil kf crash。
			// 当前 reActivate() 会更新 t.frameID = bt.frameID，使上面的条件不会触发，
			// 但 guard 作为防御性编程保留，以防 reActivate 行为变更。
			if t.state == TrackTracked {
				continue
			}
			t.MarkRemoved()
			t.releaseKF()
			bt.metrics.IncTrackRemoved()
			bt.metrics.AddTrackLife(bt.frameID - t.startFrameID)
			currentRemoved = append(currentRemoved, t)
		}
	}

	bt.tracked = jointTracklets(currentTracked, refindStracks)
	// M18: 从 bt.lost 中同时排除旧已移除（bt.removed）和新移除（currentRemoved）的 tracklet，
	// 防止已 release KF 的 tracklet 在下一帧被 predict() 因 nil kf 崩溃。
	allRemoved := jointTracklets(bt.removed, currentRemoved)
	bt.lost = subTracklets(
		jointTracklets(subTracklets(bt.lost, bt.tracked), currentLost),
		allRemoved,
	)
	// M18 内存修复：bt.removed 只保留当前帧移除的 tracklet，而非累计全部历史移除。
	// 已移除 tracklet 已在移除当帧从 bt.lost 剔除，且不可能重新进入 lost 池
	// （currentLost 仅来自 pool=active+lost，不包含已移除 tracklet），因此无需保留历史，
	// 避免长时间运行（8h+ @30fps）时内存无界增长。
	// 注意语义变化：Metrics().RemovedTracks 由“累计移除数”变为“最近一帧移除数”，
	// 累计值仍由 MetricsAccumulator.TrackRemoved（IncTrackRemoved）计数器提供。
	bt.removed = currentRemoved

	// 去重
	var trackedOut, lostOut []*ByteTrackTracklet
	removeDuplicateTracklets(bt.tracked, bt.lost, &trackedOut, &lostOut)
	bt.tracked = trackedOut
	bt.lost = lostOut

	// P1: tracked 内部去重 — 抑制同目标产生的重复 track（IoU>0.6 且同 class）
	bt.tracked = dedupTrackedInternal(bt.tracked, &bt.metrics)

	// 生成输出
	// 速度自适应混合：根据目标速度动态混合 Kalman 平滑框和原始检测框。
	// Kalman 框平滑但快速移动时存在滞后（预测速度收敛慢 → 外推位置落后），
	// 检测框响应快但静止时存在抖动。速度越高越偏向检测框，速度越低越偏向 Kalman 框。
	result := make([]*types.Detection, 0, len(bt.tracked))
	for _, t := range bt.tracked {
		if t.isActivated {
			detBox := t.box
			if detBox.W > 0 && detBox.H > 0 && t.lastDetBox.W > 0 && t.lastDetBox.H > 0 {
				speed := math.Sqrt(t.vx*t.vx + t.vy*t.vy)
				alpha := speedAdaptiveBlendAlpha(speed)
				detBox = blendBoxes(t.box, t.lastDetBox, alpha)
			} else if detBox.W <= 0 || detBox.H <= 0 {
				detBox = t.lastDetBox
			}
			det := &types.Detection{
				ClassID:   t.classID,
				ClassName: types.GetClassName(t.classID),
				Score:     t.score,
				TrackID:   t.trackID,
				Box:       detBox.ToTypesBox().ToRect(),
				KeyPoints: t.keyPoints,
			}
			result = append(result, det)
		}
	}

	// 诊断日志：当输出 2+ track 时，记录 track 框坐标和距离（用于诊断"走动双框"）
	if len(result) >= 2 && bt.frameID%30 == 0 {
		for i := 0; i < len(result); i++ {
			for j := i + 1; j < len(result); j++ {
				boxI := detectionToBox(result[i])
				boxJ := detectionToBox(result[j])
				dx := boxI.CX() - boxJ.CX()
				dy := boxI.CY() - boxJ.CY()
				dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
				refSize := (boxI.W + boxI.H + boxJ.W + boxJ.H) / 4
				iou := computeIoU(boxI, boxJ)
				bt.log.Infow("output dual-track diagnostic",
					"frameID", bt.frameID,
					"classIDI", result[i].ClassID,
					"classIDJ", result[j].ClassID,
					"sameClass", result[i].ClassID == result[j].ClassID,
					"trackI", result[i].TrackID,
					"trackJ", result[j].TrackID,
					"scoreI", result[i].Score,
					"scoreJ", result[j].Score,
					"boxI", []float32{boxI.X, boxI.Y, boxI.W, boxI.H},
					"boxJ", []float32{boxJ.X, boxJ.Y, boxJ.W, boxJ.H},
					"iou", iou,
					"centerDist", dist,
					"refSize", refSize,
					"threshold_0.8", 0.8*refSize,
					"crossClassIoU", crossClassIoUThresh,
					"sameTarget_0.8", sameTargetBoxes(boxI, boxJ, 0.8),
					"sameTarget_1.0", sameTargetBoxes(boxI, boxJ, 1.0),
					"sameTarget_1.2", sameTargetBoxes(boxI, boxJ, 1.2),
					"crossClassSuppressed", result[i].ClassID != result[j].ClassID && iou > crossClassIoUThresh,
				)
			}
		}
	}

	// 诊断日志：记录 Kalman 框 vs 检测框的偏差和混合参数（用于诊断"移动滞后"问题）
	if len(bt.tracked) > 0 && bt.frameID%30 == 0 {
		for _, t := range bt.tracked {
			if !t.isActivated || t.lastDetBox.W <= 0 || t.box.W <= 0 {
				continue
			}
			speed := math.Sqrt(t.vx*t.vx + t.vy*t.vy)
			kalmanCX := t.box.CX()
			detCX := t.lastDetBox.CX()
			kalmanCY := t.box.CY()
			detCY := t.lastDetBox.CY()
			lagX := detCX - kalmanCX
			lagY := detCY - kalmanCY
			lagDist := float32(math.Sqrt(float64(lagX*lagX + lagY*lagY)))
			alpha := speedAdaptiveBlendAlpha(speed)
			bt.log.Infow("output blend diagnostic",
				"frameID", bt.frameID,
				"trackID", t.trackID,
				"classID", t.classID,
				"speed", speed,
				"alpha", alpha,
				"kalmanBox", []float32{t.box.X, t.box.Y, t.box.W, t.box.H},
				"detBox", []float32{t.lastDetBox.X, t.lastDetBox.Y, t.lastDetBox.W, t.lastDetBox.H},
				"lagX", lagX,
				"lagY", lagY,
				"lagDist", lagDist,
			)
		}
	}

	if len(detections) > 0 && bt.frameID%100 == 0 {
		bt.log.Debugw("tracker stats",
			"frameID", bt.frameID,
			"input", len(detections),
			"tracked", len(bt.tracked),
			"lost", len(bt.lost),
			"output", len(result),
		)
	}

	// 更新类级速度缓存，供下一帧预跟踪 NMS 速度感知使用
	bt.updateClassSpeedCache()

	// bt.mu 由 Update 顶部 defer 释放
	return result
}

// Reset 重置跟踪器
func (bt *ByteTracker) Reset() {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	bt.frameID = 0
	bt.trackIDCount = 0
	// M18: 重置前释放所有 tracklet 的 KalmanFilter8 回对象池，避免累积泄漏。
	for _, t := range bt.tracked {
		t.releaseKF()
	}
	for _, t := range bt.lost {
		t.releaseKF()
	}
	for _, t := range bt.removed {
		t.releaseKF()
	}
	bt.tracked = make([]*ByteTrackTracklet, 0)
	bt.lost = make([]*ByteTrackTracklet, 0)
	bt.removed = make([]*ByteTrackTracklet, 0)
	bt.classSpeedCache = make(map[int]float64)
	bt.metrics = MetricsAccumulator{}
}

// Metrics 获取运行时指标
// 注意：RemovedTracks 为最近一帧移除的轨迹数（bt.removed 仅保留当前帧），
// 累计移除总数请使用 TrackRemoved（MetricsAccumulator.IncTrackRemoved 计数器）。
func (bt *ByteTracker) Metrics() TrackerMetrics {
	bt.mu.RLock()
	defer bt.mu.RUnlock()
	return bt.metrics.Snapshot(len(bt.tracked), len(bt.lost), len(bt.removed))
}

// FrameID 获取当前帧ID
func (bt *ByteTracker) FrameID() int {
	bt.mu.RLock()
	defer bt.mu.RUnlock()
	return bt.frameID
}

// Snapshot 实现 DebuggableTracker 接口
func (bt *ByteTracker) Snapshot() TrackerSnapshot {
	bt.mu.RLock()
	defer bt.mu.RUnlock()

	snap := TrackerSnapshot{
		Active: make([]TrackInfo, 0, len(bt.tracked)),
		Lost:   make([]TrackInfo, 0, len(bt.lost)),
	}

	for _, t := range bt.tracked {
		if t.isActivated {
			snap.Active = append(snap.Active, TrackInfo{
				ID:              t.trackID,
				ClassID:         t.classID,
				Box:             t.box,
				State:           t.state,
				Age:             t.age,
				Hits:            t.trackletLen,
				ConsecutiveHits: t.trackletLen,
				TimeSinceUpdate: bt.frameID - t.frameID,
				LastPTS:         t.lastPTS,
				LastSeen:        t.lastSeenTime,
				Score:           t.score,
				VX:              t.vx,
				VY:              t.vy,
			})
		}
	}
	for _, t := range bt.lost {
		snap.Lost = append(snap.Lost, TrackInfo{
			ID:              t.trackID,
			ClassID:         t.classID,
			Box:             t.box,
			State:           t.state,
			Age:             bt.frameID - t.frameID,
			Hits:            t.trackletLen,
			ConsecutiveHits: t.trackletLen,
			TimeSinceUpdate: bt.frameID - t.frameID,
			LastPTS:         t.lastPTS,
			LastSeen:        t.lastSeenTime,
			Score:           t.score,
			VX:              t.vx,
			VY:              t.vy,
		})
	}

	return snap
}
