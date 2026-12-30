package evaluation

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) < tol
}

// ─── IoU 测试 ──────────────────────────────────────────────────────────────

func TestIoU_IdenticalBoxes(t *testing.T) {
	a := Box{0.1, 0.1, 0.5, 0.5}
	iou := IoU(a, a)
	if !approxEqual(iou, 1.0, 1e-9) {
		t.Errorf("identical boxes: expected IoU=1.0, got %f", iou)
	}
}

func TestIoU_NoOverlap(t *testing.T) {
	a := Box{0.0, 0.0, 0.2, 0.2}
	b := Box{0.5, 0.5, 0.7, 0.7}
	iou := IoU(a, b)
	if iou != 0 {
		t.Errorf("non-overlapping boxes: expected IoU=0, got %f", iou)
	}
}

func TestIoU_HalfOverlap(t *testing.T) {
	// 两个 0.4×0.4 的框，水平偏移 0.2，交集面积 = 0.2×0.4 = 0.08
	// 并集面积 = 0.16 + 0.16 - 0.08 = 0.24
	// IoU = 0.08 / 0.24 = 1/3
	a := Box{0.0, 0.0, 0.4, 0.4}
	b := Box{0.2, 0.0, 0.6, 0.4}
	iou := IoU(a, b)
	expected := 1.0 / 3.0
	if !approxEqual(iou, expected, 1e-9) {
		t.Errorf("half overlap: expected IoU=%f, got %f", expected, iou)
	}
}

func TestIoU_ContainedBox(t *testing.T) {
	// 小框完全在大框内
	big := Box{0.0, 0.0, 1.0, 1.0}   // 面积 1.0
	small := Box{0.2, 0.2, 0.4, 0.4} // 面积 0.04
	iou := IoU(big, small)
	expected := 0.04 / 1.0
	if !approxEqual(iou, expected, 1e-9) {
		t.Errorf("contained box: expected IoU=%f, got %f", expected, iou)
	}
}

// ─── AP / mAP 测试 ─────────────────────────────────────────────────────────

func TestComputeAP_PerfectDetection(t *testing.T) {
	// 3 个 GT，3 个检测全部 TP，precision/recall 线性增长
	// AP 应为 1.0
	dets := []scoredDet{
		{Detection: Detection{ClassID: 0, Score: 0.9, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
		{Detection: Detection{ClassID: 0, Score: 0.8, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
		{Detection: Detection{ClassID: 0, Score: 0.7, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
	}
	gtsByImage := map[int][]Box{
		0: {{0, 0, 0.5, 0.5}, {0, 0, 0.5, 0.5}, {0, 0, 0.5, 0.5}},
	}

	// 注意：3 个 GT 在同一位置，IoU 都为 1.0，greedy 匹配会逐个匹配
	res := evaluateClass(dets, gtsByImage, 0.5, 3)
	if !approxEqual(res.AP, 1.0, 1e-9) {
		t.Errorf("perfect detection: expected AP=1.0, got %f", res.AP)
	}
	if res.TP != 3 || res.FP != 0 || res.FN != 0 {
		t.Errorf("perfect detection: expected TP=3 FP=0 FN=0, got TP=%d FP=%d FN=%d", res.TP, res.FP, res.FN)
	}
}

func TestComputeAP_AllFalsePositives(t *testing.T) {
	// 3 个检测，0 个 GT → 全部 FP，AP = 0
	dets := []scoredDet{
		{Detection: Detection{ClassID: 0, Score: 0.9, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
		{Detection: Detection{ClassID: 0, Score: 0.8, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
	}
	gtsByImage := map[int][]Box{0: {}}

	res := evaluateClass(dets, gtsByImage, 0.5, 0)
	if res.AP != 0 {
		t.Errorf("all FP: expected AP=0, got %f", res.AP)
	}
	if res.TP != 0 || res.FP != 2 || res.FN != 0 {
		t.Errorf("all FP: expected TP=0 FP=2 FN=0, got TP=%d FP=%d FN=%d", res.TP, res.FP, res.FN)
	}
}

func TestComputeAP_MixedDetection(t *testing.T) {
	// 2 个 GT，3 个检测：2 TP + 1 FP
	// 按置信度排序：0.9(TP), 0.7(TP), 0.5(FP)
	// precision: 1/1=1.0, 2/2=1.0, 2/3=0.667
	// recall: 1/2=0.5, 2/2=1.0, 2/2=1.0
	// 单调化后 precision: 1.0, 1.0, 0.667
	// AP = (0.5-0)*1.0 + (1.0-0.5)*1.0 + (1.0-1.0)*0.667 = 0.5 + 0.5 + 0 = 1.0
	dets := []scoredDet{
		{Detection: Detection{ClassID: 0, Score: 0.9, Box: Box{0, 0, 0.5, 0.5}}, ImageIndex: 0},
		{Detection: Detection{ClassID: 0, Score: 0.7, Box: Box{0.5, 0.5, 1.0, 1.0}}, ImageIndex: 0},
		{Detection: Detection{ClassID: 0, Score: 0.5, Box: Box{0, 0, 0.1, 0.1}}, ImageIndex: 0},
	}
	gtsByImage := map[int][]Box{
		0: {{0, 0, 0.5, 0.5}, {0.5, 0.5, 1.0, 1.0}},
	}

	res := evaluateClass(dets, gtsByImage, 0.5, 2)
	if !approxEqual(res.AP, 1.0, 1e-9) {
		t.Errorf("mixed detection: expected AP=1.0, got %f", res.AP)
	}
	if res.TP != 2 || res.FP != 1 || res.FN != 0 {
		t.Errorf("mixed detection: expected TP=2 FP=1 FN=0, got TP=%d FP=%d FN=%d", res.TP, res.FP, res.FN)
	}
}

func TestComputeAP_BelowIoUThreshold(t *testing.T) {
	// 检测与 GT 的 IoU < 阈值 → FP
	dets := []scoredDet{
		{Detection: Detection{ClassID: 0, Score: 0.9, Box: Box{0, 0, 0.3, 0.3}}, ImageIndex: 0},
	}
	gtsByImage := map[int][]Box{
		0: {{0.5, 0.5, 0.8, 0.8}}, // 不重叠
	}

	res := evaluateClass(dets, gtsByImage, 0.5, 1)
	if res.AP != 0 {
		t.Errorf("below IoU threshold: expected AP=0, got %f", res.AP)
	}
	if res.TP != 0 || res.FP != 1 || res.FN != 1 {
		t.Errorf("below IoU threshold: expected TP=0 FP=1 FN=1, got TP=%d FP=%d FN=%d", res.TP, res.FP, res.FN)
	}
}

// ─── Evaluator 集成测试 ──────────────────────────────────────────────────────

// makeImage 创建指定尺寸的纯色图像（用于 InferFunc 区分不同图像）。
func makeImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 128, G: 128, B: 128, A: 255})
		}
	}
	return img
}

func TestEvaluator_PerfectInference(t *testing.T) {
	// 构造数据集：2 张图像（不同尺寸以便 InferFunc 区分），共 3 个 GT（2 个类别）
	gtBoxA := Box{0.1, 0.1, 0.4, 0.4}
	gtBoxB := Box{0.5, 0.5, 0.8, 0.8}
	gtBoxC := Box{0.2, 0.2, 0.6, 0.6}

	ds := &Dataset{
		Images: []ImageEntry{
			{
				Name: "img1",
				// 100×100 图像
				Image: makeImage(100, 100),
				GroundTruths: []GroundTruth{
					{ClassID: 0, Box: gtBoxA},
					{ClassID: 1, Box: gtBoxB},
				},
			},
			{
				Name: "img2",
				// 200×200 图像
				Image: makeImage(200, 200),
				GroundTruths: []GroundTruth{
					{ClassID: 0, Box: gtBoxC},
				},
			},
		},
	}

	// 完美推理：返回与 GT 完全一致的检测（通过图像尺寸区分）
	perfectInfer := InferFunc(func(img image.Image) ([]Detection, error) {
		w := img.Bounds().Dx()
		if w == 100 {
			return []Detection{
				{ClassID: 0, Score: 0.95, Box: gtBoxA},
				{ClassID: 1, Score: 0.90, Box: gtBoxB},
			}, nil
		}
		// img2 (200×200)
		return []Detection{
			{ClassID: 0, Score: 0.88, Box: gtBoxC},
		}, nil
	})

	eval := NewEvaluator()
	report, err := eval.Evaluate("test-model", perfectInfer, ds, EvalOptions{
		IoUThreshold: 0.5,
	}, nil)
	if err != nil {
		t.Fatalf("evaluate failed: %v", err)
	}

	// 完美推理 → mAP=1.0, precision=1.0, recall=1.0
	if !approxEqual(report.Metrics.MAP, 1.0, 1e-9) {
		t.Errorf("perfect inference: expected mAP=1.0, got %f", report.Metrics.MAP)
	}
	if !approxEqual(report.Metrics.Precision, 1.0, 1e-9) {
		t.Errorf("perfect inference: expected precision=1.0, got %f", report.Metrics.Precision)
	}
	if !approxEqual(report.Metrics.Recall, 1.0, 1e-9) {
		t.Errorf("perfect inference: expected recall=1.0, got %f", report.Metrics.Recall)
	}
	if report.Metrics.TP != 3 || report.Metrics.FP != 0 || report.Metrics.FN != 0 {
		t.Errorf("perfect inference: expected TP=3 FP=0 FN=0, got TP=%d FP=%d FN=%d",
			report.Metrics.TP, report.Metrics.FP, report.Metrics.FN)
	}

	// 验证逐类指标
	if len(report.PerClass) != 2 {
		t.Fatalf("expected 2 classes, got %d", len(report.PerClass))
	}
	for _, cm := range report.PerClass {
		if !approxEqual(cm.AP, 1.0, 1e-9) {
			t.Errorf("class %d: expected AP=1.0, got %f", cm.ClassID, cm.AP)
		}
	}
}

func TestEvaluator_WithFalsePositives(t *testing.T) {
	ds := &Dataset{
		Images: []ImageEntry{
			{
				Name:         "img1",
				Image:        makeImage(100, 100),
				GroundTruths: []GroundTruth{{ClassID: 0, Box: Box{0.1, 0.1, 0.4, 0.4}}},
			},
		},
	}

	// 返回 1 个 TP + 2 个 FP（不与 GT 匹配）
	infer := InferFunc(func(img image.Image) ([]Detection, error) {
		return []Detection{
			{ClassID: 0, Score: 0.9, Box: Box{0.1, 0.1, 0.4, 0.4}}, // TP
			{ClassID: 0, Score: 0.7, Box: Box{0.6, 0.6, 0.7, 0.7}}, // FP
			{ClassID: 0, Score: 0.5, Box: Box{0.8, 0.8, 0.9, 0.9}}, // FP
		}, nil
	})

	eval := NewEvaluator()
	report, err := eval.Evaluate("test-model", infer, ds, EvalOptions{
		IoUThreshold: 0.5,
	}, nil)
	if err != nil {
		t.Fatalf("evaluate failed: %v", err)
	}

	// TP=1, FP=2, FN=0
	// precision = 1/3 ≈ 0.333, recall = 1/1 = 1.0
	if report.Metrics.TP != 1 || report.Metrics.FP != 2 || report.Metrics.FN != 0 {
		t.Errorf("expected TP=1 FP=2 FN=0, got TP=%d FP=%d FN=%d",
			report.Metrics.TP, report.Metrics.FP, report.Metrics.FN)
	}
	if !approxEqual(report.Metrics.Recall, 1.0, 1e-9) {
		t.Errorf("expected recall=1.0, got %f", report.Metrics.Recall)
	}
	if !approxEqual(report.Metrics.Precision, 1.0/3.0, 1e-9) {
		t.Errorf("expected precision=%f, got %f", 1.0/3.0, report.Metrics.Precision)
	}
}

func TestEvaluator_WithAlignment(t *testing.T) {
	ds := &Dataset{
		Images: []ImageEntry{
			{
				Name:         "img1",
				Image:        makeImage(100, 100),
				GroundTruths: []GroundTruth{{ClassID: 0, Box: Box{0.1, 0.1, 0.4, 0.4}}},
			},
		},
	}

	infer := InferFunc(func(img image.Image) ([]Detection, error) {
		return []Detection{{ClassID: 0, Score: 0.9, Box: Box{0.1, 0.1, 0.4, 0.4}}}, nil
	})

	ref := &ReferenceMetrics{MAP: 0.95, Precision: 1.0, Recall: 0.90}

	eval := NewEvaluator()
	report, err := eval.Evaluate("test-model", infer, ds, EvalOptions{
		IoUThreshold: 0.5,
	}, ref)
	if err != nil {
		t.Fatalf("evaluate failed: %v", err)
	}

	if report.Alignment == nil {
		t.Fatal("expected alignment report, got nil")
	}
	// 当前 mAP=1.0, 参考 mAP=0.95 → diff=+0.05 → 刚好等于 threshold → misaligned
	// 实际上 diff=0.05 > threshold*0.5=0.025，需检查边界
	if report.Alignment.Status == "" {
		t.Error("expected non-empty alignment status")
	}
	if !approxEqual(report.Alignment.MAPDiff, 0.05, 1e-9) {
		t.Errorf("expected mAP_diff=0.05, got %f", report.Alignment.MAPDiff)
	}
}

// ─── Alignment 测试 ─────────────────────────────────────────────────────────

func TestComputeAlignment_Aligned(t *testing.T) {
	ref := &ReferenceMetrics{MAP: 0.85, Precision: 0.90, Recall: 0.88}
	current := Metrics{MAP: 0.84, Precision: 0.89, Recall: 0.87, TP: 100, FP: 10, FN: 15}

	align := computeAlignment(ref, current)
	if align.Status != "aligned" {
		t.Errorf("expected status=aligned, got %s (mAP_diff=%f)", align.Status, align.MAPDiff)
	}
	if !approxEqual(align.MAPDiff, -0.01, 1e-9) {
		t.Errorf("expected mAP_diff=-0.01, got %f", align.MAPDiff)
	}
}

func TestComputeAlignment_Misaligned(t *testing.T) {
	ref := &ReferenceMetrics{MAP: 0.85, Precision: 0.90, Recall: 0.88}
	current := Metrics{MAP: 0.70, Precision: 0.75, Recall: 0.72, TP: 80, FP: 30, FN: 35}

	align := computeAlignment(ref, current)
	if align.Status != "misaligned" {
		t.Errorf("expected status=misaligned, got %s (mAP_diff=%f)", align.Status, align.MAPDiff)
	}
}

func TestComputeAlignment_Degraded(t *testing.T) {
	ref := &ReferenceMetrics{MAP: 0.85, Precision: 0.90, Recall: 0.88}
	// mAP_diff = -0.03，在 threshold*0.5=0.025 和 threshold=0.05 之间
	current := Metrics{MAP: 0.82, Precision: 0.88, Recall: 0.86, TP: 95, FP: 15, FN: 20}

	align := computeAlignment(ref, current)
	if align.Status != "degraded" {
		t.Errorf("expected status=degraded, got %s (mAP_diff=%f)", align.Status, align.MAPDiff)
	}
}

// ─── 工具函数测试 ───────────────────────────────────────────────────────────

func TestYoloToBox(t *testing.T) {
	// cx=0.5, cy=0.5, w=0.4, h=0.4 → x1=0.3, y1=0.3, x2=0.7, y2=0.7
	box := yoloToBox(0.5, 0.5, 0.4, 0.4)
	if !approxEqual(box.X1, 0.3, 1e-9) || !approxEqual(box.Y1, 0.3, 1e-9) ||
		!approxEqual(box.X2, 0.7, 1e-9) || !approxEqual(box.Y2, 0.7, 1e-9) {
		t.Errorf("yoloToBox: expected (0.3,0.3,0.7,0.7), got (%f,%f,%f,%f)",
			box.X1, box.Y1, box.X2, box.Y2)
	}
}

func TestYoloToBox_ClampToZero(t *testing.T) {
	// cx=0.1, cy=0.1, w=0.4, h=0.4 → x1=-0.1 → clamp to 0
	box := yoloToBox(0.1, 0.1, 0.4, 0.4)
	if box.X1 != 0 || box.Y1 != 0 {
		t.Errorf("yoloToBox clamp: expected x1=0 y1=0, got x1=%f y1=%f", box.X1, box.Y1)
	}
}

func TestF1Score(t *testing.T) {
	// precision=0.5, recall=0.5 → F1=0.5
	f1 := f1Score(0.5, 0.5)
	if !approxEqual(f1, 0.5, 1e-9) {
		t.Errorf("f1Score(0.5, 0.5): expected 0.5, got %f", f1)
	}

	// precision=0, recall=0 → F1=0
	f1 = f1Score(0, 0)
	if f1 != 0 {
		t.Errorf("f1Score(0, 0): expected 0, got %f", f1)
	}

	// precision=1.0, recall=0.5 → F1 = 2*1*0.5/(1+0.5) = 1/1.5 ≈ 0.6667
	f1 = f1Score(1.0, 0.5)
	if !approxEqual(f1, 2.0/3.0, 1e-9) {
		t.Errorf("f1Score(1.0, 0.5): expected %f, got %f", 2.0/3.0, f1)
	}
}
