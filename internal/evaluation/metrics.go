// Package evaluation 提供模型精度验证框架。
//
// 目标（对应代码审查报告 §6.4 P1-6）：
//   - 在标注数据集上运行 ONNX 模型推理，计算 mAP / precision / recall / F1
//   - 支持与参考指标（如 PyTorch 原模型预计算结果）对齐比对，输出 mAP 差异
//
// 设计原则：
//   - InferFunc 解耦推理路径（生产 Manager / 仿真 Service 均可适配）
//   - VOC 风格 mAP（全点插值），单 IoU 阈值
//   - 数据集格式：YOLO（images/ + labels/，归一化 cx cy w h）
package evaluation

import "math"

// Box 归一化边界框（x1y1x2y2 ∈ [0,1]）。
type Box struct {
	X1, Y1, X2, Y2 float64
}

// GroundTruth 单条标注真值。
type GroundTruth struct {
	ClassID int
	Box     Box
}

// Detection 单条检测结果（用于评估，不含图像索引——由 Evaluator 注入）。
type Detection struct {
	ClassID int
	Score   float64
	Box     Box
}

// IoU 计算两个归一化边界框的交并比。
func IoU(a, b Box) float64 {
	ix1 := math.Max(a.X1, b.X1)
	iy1 := math.Max(a.Y1, b.Y1)
	ix2 := math.Min(a.X2, b.X2)
	iy2 := math.Min(a.Y2, b.Y2)
	if ix2 <= ix1 || iy2 <= iy1 {
		return 0
	}
	inter := (ix2 - ix1) * (iy2 - iy1)
	areaA := (a.X2 - a.X1) * (a.Y2 - a.Y1)
	areaB := (b.X2 - b.X1) * (b.Y2 - b.Y1)
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

// scoredDet 带图像索引的检测（评估内部使用）。
type scoredDet struct {
	Detection
	ImageIndex int
}

// classResult 单类别的匹配结果。
type classResult struct {
	AP         float64
	TP, FP, FN int
	NumGT      int
	NumDet     int
}

// evaluateClass 对单个类别执行 greedy 匹配并计算 AP。
//
// 流程（VOC 风格）：
//  1. 将该类别的所有检测按置信度降序排列
//  2. 逐个匹配：在检测所属图像中寻找 IoU 最大且未匹配的 GT
//  3. IoU ≥ threshold → TP（标记 GT 已匹配）；否则 → FP
//  4. 全点插值计算 AP
//
// gtsByImage 按图像索引分组该类别的 GT 框。
func evaluateClass(dets []scoredDet, gtsByImage map[int][]Box, iouThreshold float64, totalGT int) classResult {
	res := classResult{NumGT: totalGT, NumDet: len(dets)}
	if totalGT == 0 && len(dets) == 0 {
		return res
	}

	// 按置信度降序排序（稳定排序保持同分检测的原始顺序）
	sortDetsByScore(dets)

	// 每张图像的 GT 匹配标记
	matched := make(map[int][]bool, len(gtsByImage))
	for imgIdx, gts := range gtsByImage {
		matched[imgIdx] = make([]bool, len(gts))
	}

	// 逐检测匹配
	tp := 0
	fp := 0
	precisions := make([]float64, 0, len(dets))
	recalls := make([]float64, 0, len(dets))

	for _, d := range dets {
		gts := gtsByImage[d.ImageIndex]
		flags := matched[d.ImageIndex]

		bestIoU := 0.0
		bestIdx := -1
		for i, gt := range gts {
			if flags[i] {
				continue
			}
			iou := IoU(d.Box, gt)
			if iou > bestIoU {
				bestIoU = iou
				bestIdx = i
			}
		}

		if bestIdx >= 0 && bestIoU >= iouThreshold {
			tp++
			flags[bestIdx] = true
		} else {
			fp++
		}

		precisions = append(precisions, float64(tp)/float64(tp+fp))
		recalls = append(recalls, float64(tp)/float64(max1(totalGT)))
	}

	res.TP = tp
	res.FP = fp
	res.FN = totalGT - tp

	// 全点插值 AP
	res.AP = computeAP(precisions, recalls)
	return res
}

// computeAP 使用全点插值（all-points interpolation）计算 AP。
//
// 算法：
//  1. 从右向左使 precision 单调递减（取右侧最大值）
//  2. AP = Σ (recall[i] - recall[i-1]) × precision[i]
func computeAP(precisions, recalls []float64) float64 {
	n := len(precisions)
	if n == 0 {
		return 0
	}

	// 拷贝以避免修改原切片
	p := make([]float64, n)
	copy(p, precisions)
	r := make([]float64, n)
	copy(r, recalls)

	// 从右向左取最大值，使 precision 单调递减
	for i := n - 2; i >= 0; i-- {
		if p[i] < p[i+1] {
			p[i] = p[i+1]
		}
	}

	// 累加面积
	var ap float64
	prevRecall := 0.0
	for i := 0; i < n; i++ {
		if r[i] > prevRecall {
			ap += (r[i] - prevRecall) * p[i]
			prevRecall = r[i]
		}
	}
	return ap
}

// sortDetsByScore 按置信度降序排序（插入排序，评估数据量可控）。
func sortDetsByScore(dets []scoredDet) {
	for i := 1; i < len(dets); i++ {
		for j := i; j > 0 && dets[j].Score > dets[j-1].Score; j-- {
			dets[j], dets[j-1] = dets[j-1], dets[j]
		}
	}
}

// max1 返回 max(n, 1)，避免除零。
func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}
