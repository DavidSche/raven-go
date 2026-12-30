package evaluation

import (
	"fmt"
	"image"
	"sort"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

// InferFunc 推理函数接口——由调用方适配（生产 Manager / 仿真 Service 均可）。
// 输入：解码后的图像；输出：归一化坐标检测结果。
type InferFunc func(img image.Image) ([]Detection, error)

// EvalOptions 评估选项。
type EvalOptions struct {
	// IoUThreshold 匹配 IoU 阈值，默认 0.5
	IoUThreshold float64
	// MaxImages 最大评估图像数（0 = 使用数据集上限）
	MaxImages int
	// IncludePerImage 是否返回逐图结果（大数据集建议关闭以减小响应体）
	IncludePerImage bool
}

// Report 完整评估报告。
type Report struct {
	ModelKey     string         `json:"model_key"`
	IoUThreshold float64        `json:"iou_threshold"`
	DatasetStats DatasetStats   `json:"dataset_stats"`
	Metrics      Metrics        `json:"metrics"`
	PerClass     []ClassMetrics `json:"per_class"`
	Alignment    *Alignment     `json:"alignment,omitempty"`
	PerImage     []ImageResult  `json:"per_image,omitempty"`
	EvaluatedAt  time.Time      `json:"evaluated_at"`
	DurationMs   int64          `json:"duration_ms"`
}

// DatasetStats 数据集统计。
type DatasetStats struct {
	Images      int            `json:"images"`
	Annotations int            `json:"annotations"`
	Classes     []int          `json:"classes"`
	ClassNames  map[int]string `json:"class_names,omitempty"`
}

// Metrics 汇总指标（微平均）。
type Metrics struct {
	MAP       float64 `json:"mAP"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	F1        float64 `json:"f1"`
	TP        int     `json:"tp"`
	FP        int     `json:"fp"`
	FN        int     `json:"fn"`
}

// ClassMetrics 单类别指标。
type ClassMetrics struct {
	ClassID   int     `json:"class_id"`
	ClassName string  `json:"class_name"`
	AP        float64 `json:"ap"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	F1        float64 `json:"f1"`
	TP        int     `json:"tp"`
	FP        int     `json:"fp"`
	FN        int     `json:"fn"`
	NumGT     int     `json:"num_gt"`
	NumDet    int     `json:"num_det"`
}

// Alignment 与参考指标（如 PyTorch 原模型）的对齐比对。
type Alignment struct {
	ReferenceMAP       float64 `json:"reference_mAP"`
	CurrentMAP         float64 `json:"current_mAP"`
	MAPDiff            float64 `json:"mAP_diff"`
	ReferencePrecision float64 `json:"reference_precision"`
	PrecisionDiff      float64 `json:"precision_diff"`
	ReferenceRecall    float64 `json:"reference_recall"`
	RecallDiff         float64 `json:"recall_diff"`
	Status             string  `json:"status"`    // aligned | degraded | misaligned
	Threshold          float64 `json:"threshold"` // mAP 差异阈值
}

// ImageResult 单图评估结果。
type ImageResult struct {
	ImageName    string `json:"image_name"`
	Detections   int    `json:"detections"`
	GroundTruths int    `json:"ground_truths"`
	TP           int    `json:"tp"`
	FP           int    `json:"fp"`
	FN           int    `json:"fn"`
}

// ReferenceMetrics 参考指标（由调用方提供，用于对齐比对）。
type ReferenceMetrics struct {
	MAP       float64 `json:"mAP"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
}

// Evaluator 模型精度评估器。
type Evaluator struct {
	log *zap.SugaredLogger
}

// NewEvaluator 创建评估器。
func NewEvaluator() *Evaluator {
	return &Evaluator{
		log: logger.With(zap.String("component", "evaluation")),
	}
}

// Evaluate 在数据集上执行评估。
//
// 流程：
//  1. 对每张图像调用 infer 获取检测结果
//  2. 按类别分组，执行 VOC 风格 greedy 匹配
//  3. 计算每类 AP + 汇总 mAP / precision / recall / F1
//  4. （可选）与参考指标对齐比对
func (e *Evaluator) Evaluate(modelKey string, infer InferFunc, ds *Dataset, opts EvalOptions, ref *ReferenceMetrics) (*Report, error) {
	if infer == nil {
		return nil, fmt.Errorf("infer function is nil")
	}
	if ds == nil || len(ds.Images) == 0 {
		return nil, fmt.Errorf("dataset is empty")
	}

	if opts.IoUThreshold <= 0 {
		opts.IoUThreshold = 0.5
	}

	start := time.Now()
	iou := opts.IoUThreshold

	// 收集所有类别的检测与 GT
	// detsByClass[classID] = 该类别所有检测（跨图像）
	detsByClass := make(map[int][]scoredDet)
	// gtsByClassByImage[classID][imageIndex] = 该类别在该图像的 GT 框列表
	gtsByClassByImage := make(map[int]map[int][]Box)
	// gtCountByClass[classID] = 该类别 GT 总数
	gtCountByClass := make(map[int]int)

	perImageResults := make([]ImageResult, 0, len(ds.Images))
	totalAnnotations := 0

	for imgIdx, entry := range ds.Images {
		// 索引该图像的 GT
		gtsThisImage := make(map[int][]Box)
		for _, gt := range entry.GroundTruths {
			gtsThisImage[gt.ClassID] = append(gtsThisImage[gt.ClassID], gt.Box)
			gtCountByClass[gt.ClassID]++
			totalAnnotations++
		}
		for cid, boxes := range gtsThisImage {
			if gtsByClassByImage[cid] == nil {
				gtsByClassByImage[cid] = make(map[int][]Box)
			}
			gtsByClassByImage[cid][imgIdx] = boxes
		}

		// 推理
		dets, err := infer(entry.Image)
		if err != nil {
			return nil, fmt.Errorf("inference failed on image %s: %w", entry.Name, err)
		}

		// 按类别分组检测
		for _, d := range dets {
			detsByClass[d.ClassID] = append(detsByClass[d.ClassID], scoredDet{
				Detection:  d,
				ImageIndex: imgIdx,
			})
		}

		// 逐图统计（使用该图的检测与 GT）
		if opts.IncludePerImage {
			imgGTDetCounts := computeImageStats(dets, entry.GroundTruths, iou)
			perImageResults = append(perImageResults, ImageResult{
				ImageName:    entry.Name,
				Detections:   len(dets),
				GroundTruths: len(entry.GroundTruths),
				TP:           imgGTDetCounts.tp,
				FP:           imgGTDetCounts.fp,
				FN:           imgGTDetCounts.fn,
			})
		}
	}

	// 按类别计算指标
	allClassIDs := collectClassIDs(detsByClass, gtCountByClass)
	sort.Ints(allClassIDs)

	perClass := make([]ClassMetrics, 0, len(allClassIDs))
	var totalTP, totalFP, totalFN int
	var apSum float64
	apCount := 0

	for _, cid := range allClassIDs {
		dets := detsByClass[cid]
		gtsByImg := gtsByClassByImage[cid]
		totalGT := gtCountByClass[cid]

		cr := evaluateClass(dets, gtsByImg, iou, totalGT)

		cm := ClassMetrics{
			ClassID: cid,
			AP:      cr.AP,
			TP:      cr.TP,
			FP:      cr.FP,
			FN:      cr.FN,
			NumGT:   cr.NumGT,
			NumDet:  cr.NumDet,
		}
		cm.Precision = safeDiv(cm.TP, cm.TP+cm.FP)
		cm.Recall = safeDiv(cm.TP, cm.TP+cm.FN)
		cm.F1 = f1Score(cm.Precision, cm.Recall)
		if name, ok := ds.ClassNames[cid]; ok {
			cm.ClassName = name
		}

		perClass = append(perClass, cm)

		totalTP += cm.TP
		totalFP += cm.FP
		totalFN += cm.FN

		// mAP 仅对有 GT 的类别取平均（标准做法）
		if totalGT > 0 {
			apSum += cr.AP
			apCount++
		}
	}

	// 汇总指标（微平均）
	overall := Metrics{
		TP: totalTP,
		FP: totalFP,
		FN: totalFN,
	}
	overall.Precision = safeDiv(overall.TP, overall.TP+overall.FP)
	overall.Recall = safeDiv(overall.TP, overall.TP+overall.FN)
	overall.F1 = f1Score(overall.Precision, overall.Recall)
	if apCount > 0 {
		overall.MAP = apSum / float64(apCount)
	}

	report := &Report{
		ModelKey:     modelKey,
		IoUThreshold: iou,
		DatasetStats: DatasetStats{
			Images:      len(ds.Images),
			Annotations: totalAnnotations,
			Classes:     allClassIDs,
			ClassNames:  ds.ClassNames,
		},
		Metrics:     overall,
		PerClass:    perClass,
		EvaluatedAt: time.Now(),
		DurationMs:  time.Since(start).Milliseconds(),
	}

	if opts.IncludePerImage {
		report.PerImage = perImageResults
	}

	// 对齐比对
	if ref != nil {
		report.Alignment = computeAlignment(ref, overall)
	}

	e.log.Infow("evaluation completed",
		"model_key", modelKey,
		"images", len(ds.Images),
		"mAP", overall.MAP,
		"precision", overall.Precision,
		"recall", overall.Recall,
		"duration_ms", report.DurationMs,
	)

	return report, nil
}

// imageStats 单图 TP/FP/FN 统计。
type imageStats struct {
	tp, fp, fn int
}

// computeImageStats 计算单图的 TP/FP/FN（用于逐图报告）。
func computeImageStats(dets []Detection, gts []GroundTruth, iouThreshold float64) imageStats {
	matched := make([]bool, len(gts))
	tp := 0
	fp := 0

	for _, d := range dets {
		bestIoU := 0.0
		bestIdx := -1
		for i, gt := range gts {
			if matched[i] || gt.ClassID != d.ClassID {
				continue
			}
			iou := IoU(d.Box, gt.Box)
			if iou > bestIoU {
				bestIoU = iou
				bestIdx = i
			}
		}
		if bestIdx >= 0 && bestIoU >= iouThreshold {
			tp++
			matched[bestIdx] = true
		} else {
			fp++
		}
	}

	return imageStats{
		tp: tp,
		fp: fp,
		fn: len(gts) - tp,
	}
}

// computeAlignment 计算与参考指标的对齐状态。
//
// 状态判定：
//   - |mAP_diff| ≤ threshold * 0.5 → aligned
//   - |mAP_diff| ≤ threshold       → degraded
//   - |mAP_diff| > threshold        → misaligned
func computeAlignment(ref *ReferenceMetrics, current Metrics) *Alignment {
	threshold := 0.05 // 默认 mAP 差异阈值 5%
	mAPDiff := current.MAP - ref.MAP
	precDiff := current.Precision - ref.Precision
	recallDiff := current.Recall - ref.Recall

	status := "aligned"
	absDiff := mAPDiff
	if absDiff < 0 {
		absDiff = -absDiff
	}
	if absDiff > threshold {
		status = "misaligned"
	} else if absDiff > threshold*0.5 {
		status = "degraded"
	}

	return &Alignment{
		ReferenceMAP:       ref.MAP,
		CurrentMAP:         current.MAP,
		MAPDiff:            mAPDiff,
		ReferencePrecision: ref.Precision,
		PrecisionDiff:      precDiff,
		ReferenceRecall:    ref.Recall,
		RecallDiff:         recallDiff,
		Status:             status,
		Threshold:          threshold,
	}
}

// collectClassIDs 收集所有出现过的类别 ID（检测 + GT）。
func collectClassIDs(detsByClass map[int][]scoredDet, gtCountByClass map[int]int) []int {
	seen := make(map[int]bool)
	for cid := range detsByClass {
		seen[cid] = true
	}
	for cid := range gtCountByClass {
		seen[cid] = true
	}
	ids := make([]int, 0, len(seen))
	for cid := range seen {
		ids = append(ids, cid)
	}
	return ids
}

func safeDiv(n, d int) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / float64(d)
}

func f1Score(precision, recall float64) float64 {
	if precision+recall <= 0 {
		return 0
	}
	return 2 * precision * recall / (precision + recall)
}
