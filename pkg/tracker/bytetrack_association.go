package tracker

import "math"

// ─── 内部方法 ────────────────────────────────────────

func (bt *ByteTracker) calcIouDistance(aTracks, bTracks []*ByteTrackTracklet) [][]float32 {
	if len(aTracks) == 0 || len(bTracks) == 0 {
		return nil
	}

	ious := make([][]float32, len(aTracks))
	for i := range ious {
		ious[i] = make([]float32, len(bTracks))
	}

	for i, a := range aTracks {
		for j, b := range bTracks {
			iou := computeIoU(a.box, b.box)
			if iou > iouSimilarityThresh {
				// 有重叠：标准 IoU 代价
				ious[i][j] = 1 - iou
			} else if a.classID == b.classID {
				// P2: 低重叠且同类 — 用中心距离相似度辅助关联（快速移动场景），
				// 让卡尔曼预测滞后导致的分离框仍能在阈值内匹配。
				// cost ∈ [0.5, 1]，距离越近代价越低。
				ious[i][j] = 1 - centerSimilarity(a.box, b.box)*0.5
			} else {
				ious[i][j] = 1
			}
		}
	}

	return ious
}

// centerSimilarity 计算两个框基于中心点距离的相似度，归一化到 [0,1]。
// 距离越近相似度越高。用两个框的平均半周长归一化，适应不同尺度目标。
func centerSimilarity(a, b BoundingBox) float32 {
	dx := a.CX() - b.CX()
	dy := a.CY() - b.CY()
	dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
	refSize := (a.W + a.H + b.W + b.H) / 4
	if refSize <= 0 {
		return 0
	}
	normDist := dist / refSize
	if normDist >= 1 {
		return 0
	}
	return 1 - normDist
}

// computeIoU 计算两个边界框的 IoU
func computeIoU(a, b BoundingBox) float32 {
	iw := minF32(a.X2(), b.X2()) - maxF32(a.X1(), b.X1())
	if iw <= 0 {
		return 0
	}
	ih := minF32(a.Y2(), b.Y2()) - maxF32(a.Y1(), b.Y1())
	if ih <= 0 {
		return 0
	}
	inter := iw * ih
	area1 := a.Area()
	area2 := b.Area()
	union := area1 + area2 - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func minF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// ─── 辅助函数 ────────────────────────────────────────

func jointTracklets(a, b []*ByteTrackTracklet) []*ByteTrackTracklet {
	exists := make(map[int]bool)
	res := make([]*ByteTrackTracklet, 0, len(a)+len(b))
	for _, t := range a {
		exists[t.trackID] = true
		res = append(res, t)
	}
	for _, t := range b {
		if !exists[t.trackID] {
			exists[t.trackID] = true
			res = append(res, t)
		}
	}
	return res
}

func subTracklets(a, b []*ByteTrackTracklet) []*ByteTrackTracklet {
	m := make(map[int]*ByteTrackTracklet, len(a))
	for _, t := range a {
		m[t.trackID] = t
	}
	for _, t := range b {
		delete(m, t.trackID)
	}
	res := make([]*ByteTrackTracklet, 0, len(m))
	for _, t := range m {
		res = append(res, t)
	}
	return res
}

func removeDuplicateTracklets(a, b []*ByteTrackTracklet, aRes, bRes *[]*ByteTrackTracklet) {
	if len(a) == 0 || len(b) == 0 {
		*aRes = append(*aRes, a...)
		*bRes = append(*bRes, b...)
		return
	}

	ious := make([][]float32, len(a))
	for i := range ious {
		ious[i] = make([]float32, len(b))
		for j := range ious[i] {
			ious[i][j] = 1 - computeIoU(a[i].box, b[j].box)
		}
	}

	var overlapping [][2]int
	for i := range ious {
		for j := range ious[i] {
			if ious[i][j] < duplicateCostThresh {
				overlapping = append(overlapping, [2]int{i, j})
			}
		}
	}

	aOverlapping := make([]bool, len(a))
	bOverlapping := make([]bool, len(b))
	for _, combo := range overlapping {
		timep := a[combo[0]].frameID - a[combo[0]].startFrameID
		timeq := b[combo[1]].frameID - b[combo[1]].startFrameID
		if timep > timeq {
			bOverlapping[combo[1]] = true
		} else {
			aOverlapping[combo[0]] = true
		}
	}

	for i, ok := range aOverlapping {
		if !ok {
			*aRes = append(*aRes, a[i])
		} else {
			// 被丢弃的年轻重复 track：标记移除并释放 kf 回池，避免 KF 池泄漏
			// （历史实现仅从结果中剔除而不 releaseKF，长时间运行导致 kf 对象累积泄漏）。
			a[i].MarkRemoved()
			a[i].releaseKF()
		}
	}
	for i, ok := range bOverlapping {
		if !ok {
			*bRes = append(*bRes, b[i])
		} else {
			b[i].MarkRemoved()
			b[i].releaseKF()
		}
	}
}

// sameTargetBoxes 判断两个同类框是否指向同一目标。
// IoU 在快速移动/框分离时会失效（检测器对运动目标常输出分离的“运动残影”框，
// IoU 可能 < 0.6 而中心仍接近），故补充中心距离归一化判据：
// 中心距离 < centerRatio * 平均尺寸 时视为同一目标。
// centerRatio=0.6 经验值：覆盖同目标运动残影（中心差通常 < 0.4 框尺寸），
// 同时降低对真实相邻目标的误合并（相邻目标中心距通常 > 0.6 框尺寸）。
func sameTargetBoxes(a, b BoundingBox, centerRatio float32) bool {
	if computeIoU(a, b) > sameTargetIoUThresh {
		return true
	}
	dx := a.CX() - b.CX()
	dy := a.CY() - b.CY()
	dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
	refSize := (a.W + a.H + b.W + b.H) / 4
	if refSize <= 0 {
		return false
	}
	return dist < centerRatio*refSize
}

// matchedDetRef 记录本轮已匹配到 track 的检测框，用于抑制同一目标的重复未匹配检测。
type matchedDetRef struct {
	box     BoundingBox
	score   float32
	classID int
	vx      float64
	vy      float64
}

// centerRatioForSpeed 根据速度大小（px/ms）返回合适的 centerRatio。
// 静止/慢速：0.65（紧凑，避免误合并相邻目标）；
// 中速：0.8（覆盖走动残影偏移）；
// 快速：1.0（覆盖大幅度残影偏移）；
// 超高速：1.2（覆盖极端分离的残影偏移，如冲刺时检测器输出分离框）。
func centerRatioForSpeed(speed float64) float32 {
	if speed > speedHighMax {
		return centerRatioVeryFast
	} else if speed > speedMediumMax {
		return centerRatioFast
	} else if speed > speedSlowMax {
		return centerRatioMedium
	}
	return centerRatioStationary
}

// speedAdaptiveBlendAlpha 根据目标速度计算输出框的检测权重 α。
// α=0 → 纯 Kalman 框（最大平滑），α=1 → 纯检测框（最大响应）。
// 低速时 α 小（偏好平滑），高速时 α 大（偏好响应，减少滞后）。
// 超高速时 α 接近 1（几乎纯检测），因 Kalman 预测严重滞后无法跟上。
// 分两段线性插值：[outputBlendSpeedLow, outputBlendSpeedHigh] 和 [outputBlendSpeedHigh, outputBlendSpeedVeryHigh]。
func speedAdaptiveBlendAlpha(speed float64) float32 {
	if speed <= outputBlendSpeedLow {
		return outputBlendAlphaLow
	}
	if speed >= outputBlendSpeedVeryHigh {
		return outputBlendAlphaVeryHigh
	}
	if speed >= outputBlendSpeedHigh {
		// 第二段插值：高速 → 超高速
		t := float32((speed - outputBlendSpeedHigh) / (outputBlendSpeedVeryHigh - outputBlendSpeedHigh))
		return outputBlendAlphaHigh + t*(outputBlendAlphaVeryHigh-outputBlendAlphaHigh)
	}
	// 第一段插值：低速 → 高速
	t := float32((speed - outputBlendSpeedLow) / (outputBlendSpeedHigh - outputBlendSpeedLow))
	return outputBlendAlphaLow + t*(outputBlendAlphaHigh-outputBlendAlphaLow)
}

// blendBoxes 线性混合两个 BoundingBox：result = (1-α)*kalman + α*detection。
// α=0 返回 kalmanBox，α=1 返回 detectionBox。
func blendBoxes(kalmanBox, detectionBox BoundingBox, alpha float32) BoundingBox {
	return BoundingBox{
		X: kalmanBox.X*(1-alpha) + detectionBox.X*alpha,
		Y: kalmanBox.Y*(1-alpha) + detectionBox.Y*alpha,
		W: kalmanBox.W*(1-alpha) + detectionBox.W*alpha,
		H: kalmanBox.H*(1-alpha) + detectionBox.H*alpha,
	}
}

// dynamicCenterRatio 根据目标的平移速度 (vx, vy in px/ms) 动态计算 centerRatio 阈值。
// 内部调用 centerRatioForSpeed，保持向后兼容。
func dynamicCenterRatio(vx, vy float64) float32 {
	speed := math.Sqrt(vx*vx + vy*vy)
	return centerRatioForSpeed(speed)
}

// speedAwareCenterRatio 根据历史速度缓存计算预跟踪 NMS 的 centerRatio。
// 预跟踪 NMS 在检测阶段执行，此时无法知道每个检测框对应哪个 track，
// 故取所有 class 中的最大速度来决定 ratio：若任何目标在快速移动，使用更宽的阈值
// 确保其运动残影被抑制。无历史数据时使用默认值 preTrackNMSDefaultRatio。
func (bt *ByteTracker) speedAwareCenterRatio() float32 {
	if len(bt.classSpeedCache) == 0 {
		return preTrackNMSDefaultRatio
	}
	maxSpeed := 0.0
	for _, speed := range bt.classSpeedCache {
		if speed > maxSpeed {
			maxSpeed = speed
		}
	}
	return centerRatioForSpeed(maxSpeed)
}

// updateClassSpeedCache 在每帧结束时从所有活跃 track 的速度更新类级速度缓存。
// 对同类 track 的速度取平均后做 EMA 平滑，兼顾响应性和稳定性。
func (bt *ByteTracker) updateClassSpeedCache() {
	if len(bt.tracked) == 0 {
		return
	}
	classSpeeds := make(map[int][]float64)
	for _, t := range bt.tracked {
		if !t.isActivated {
			continue
		}
		speed := math.Sqrt(t.vx*t.vx + t.vy*t.vy)
		classSpeeds[t.classID] = append(classSpeeds[t.classID], speed)
	}
	for classID, speeds := range classSpeeds {
		sum := 0.0
		for _, s := range speeds {
			sum += s
		}
		avgSpeed := sum / float64(len(speeds))
		if old, ok := bt.classSpeedCache[classID]; ok {
			bt.classSpeedCache[classID] = classSpeedCacheAlpha*avgSpeed + (1-classSpeedCacheAlpha)*old
		} else {
			bt.classSpeedCache[classID] = avgSpeed
		}
	}
}

// isDuplicateOfMatched 判断候选检测是否为某已匹配检测的重复（同一目标的运动残影）。
// 同 class 用 sameTargetBoxes（IoU + 中心距离）；
// 跨 class 仅当 IoU > crossClassIoUThresh 时视为重复（保守策略）。
// 仅当已匹配检测分数不低于候选时才把候选视为重复（保留高分，抑制低分残影），
// 避免误杀真实出现的高分新目标。
func isDuplicateOfMatched(box BoundingBox, classID int, score float32, refs []matchedDetRef) bool {
	for _, r := range refs {
		if r.score < score {
			continue
		}
		if r.classID == classID {
			// 同 class：用动态 centerRatio + sameTargetBoxes
			ratio := dynamicCenterRatio(r.vx, r.vy)
			if sameTargetBoxes(box, r.box, ratio) {
				return true
			}
		} else {
			// 跨 class：仅当 IoU 超过 crossClassIoUThresh 时视为重复
			if computeIoU(box, r.box) > crossClassIoUThresh {
				return true
			}
		}
	}
	return false
}

// dedupTrackedInternal 对 tracked 列表内部去重。
// 移除的重叠 track 会被 releaseKF 并标记 Removed，避免 KF 池泄漏。
// 用于抑制同一目标被检测器重复检测而产生的两个并行 track（P1）。
// 同 class 判据为 sameTargetBoxes：IoU>0.6 或中心距离 < centerRatio*平均尺寸。
// 跨 class 判据为 IoU > crossClassIoUThresh（保守策略，仅高度重叠时跨 class 去重）。
// 动态 centerRatio 确保快速移动时分离的“运动残影”框也能被合并（P2，IoU 此时失效）。
// P6: 对新建 track（velocity=0）强制使用 minDedupRatio=0.8 作为下限，
// 防止新建 ghost track 因速度未积累而 ratio 过紧导致合并失败。
func dedupTrackedInternal(tracked []*ByteTrackTracklet, metrics *MetricsAccumulator) []*ByteTrackTracklet {
	if len(tracked) <= 1 {
		return tracked
	}
	removed := make([]bool, len(tracked))
	for i := 0; i < len(tracked); i++ {
		if removed[i] {
			continue
		}
		for j := i + 1; j < len(tracked); j++ {
			if removed[j] {
				continue
			}
			sameClass := tracked[i].classID == tracked[j].classID
			if sameClass {
				// 同 class：用动态 centerRatio + sameTargetBoxes
				ratioI := dynamicCenterRatio(tracked[i].vx, tracked[i].vy)
				ratioJ := dynamicCenterRatio(tracked[j].vx, tracked[j].vy)
				ratio := ratioI
				if ratioJ > ratio {
					ratio = ratioJ
				}
				// P6: 新建 track velocity=0 时 dynamicCenterRatio 返回 0.65，
				// 但走动残影的中心偏移可能超过 0.65*refSize，强制下限 0.8 覆盖此场景。
				if ratio < minDedupRatio {
					ratio = minDedupRatio
				}
				if !sameTargetBoxes(tracked[i].box, tracked[j].box, ratio) {
					continue
				}
			} else {
				// 跨 class：仅当 IoU 超过 crossClassIoUThresh 时去重
				if computeIoU(tracked[i].box, tracked[j].box) <= crossClassIoUThresh {
					continue
				}
			}
			// 保留 score 高的；score 相同时保留年龄长的（startFrameID 小）
			keepI := true
			if tracked[i].score < tracked[j].score {
				keepI = false
			} else if tracked[i].score == tracked[j].score &&
				tracked[i].startFrameID > tracked[j].startFrameID {
				keepI = false
			}
			if keepI {
				removed[j] = true
			} else {
				removed[i] = true
				break
			}
		}
	}
	res := make([]*ByteTrackTracklet, 0, len(tracked))
	for i, t := range tracked {
		if !removed[i] {
			res = append(res, t)
		} else {
			t.MarkRemoved()
			t.releaseKF()
			if metrics != nil {
				metrics.IncTrackRemoved()
			}
		}
	}
	return res
}
