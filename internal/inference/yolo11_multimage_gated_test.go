package inference_test

// YOLO11 det/seg/pose 多宽高比门控测试：覆盖静态 640 输入模型的 letterbox 路径。
//
// 背景：yolo11m.onnx / yolo11m-seg.onnx / yolo11m-pose.onnx 均为官方导出的
// imgsz=640 静态输入模型（与 OBB 家族 1024 不同）。引擎 preprocess 经
// FillCHWWithLetterbox 把任意宽高比图像 pad 到固定 640×640 输入，postprocess 反算：
//   - det：box 减 pad/除 scale（parseCandidates）
//   - seg：box 同 det；mask 经 decodeMask 正向加 pad（x*scale+padX）采样原型
//   - pose：box 同 det；keypoint 经 decodeKeyPoints 减 pad/除 scale
// 本测试用 palace 场景 4 种宽高比图像核对坐标绝对值，守护静态输入模型的 letterbox 路径。
//
// 图像：palace.jpg 1920×1080（人物/背包场景，det/seg/pose 均有充足检出）：
//   - palace.jpg      1920×1080 (1.78)  基线
//   - palace_wide.jpg 1920×310  (6.19)  横向 letterbox，垂直方向 pad 大
//   - palace_tall.jpg 420×1080  (0.39)  纵向 letterbox，水平方向 pad 大
//   - palace_square.jpg 1080×1080 (1.0) 无 pad（比例一致）
// 变体裁剪框（自 1920×1080，x,y,x2,y2）：wide=(0,370,1920,680)、
// tall=(820,0,1240,1080)、square=(420,0,1500,1080)。
//
// 引擎：yolo11m.onnx / yolo11m-seg.onnx / yolo11m-pose.onnx（imgsz=640 静态），
// InputSize=640、NumClasses=80（det/seg）/1（pose）、conf=0.45、iou=0.5。
// 参考：每张变体图由官方 yolo11m.pt / yolo11m-seg.pt / yolo11m-pose.pt 以
// imgsz=640、conf=0.45、iou=0.5 生成（det/seg/pose_ultralytics_yolo11_palace*_reference.json），
// 详见 raven-trainer/docs/EXPORT_SPEC.md §6.5 的再生成说明（seg 的 mask_area/mask_centroid
// 由 masks.data 上采样到原图分辨率后统计）。
//
// 断言口径：
//   - box：贪心 IoU 匹配（同类别、IoU>=0.3），断言匹配数/均值 IoU/质心残差
//   - seg：对匹配对额外断言 mask 质心残差与面积比（守护 decodeMask 正向 pad 加法）
//   - pose：对匹配对额外断言关键点平均距离（守护 decodeKeyPoints 减 pad 反算）
//
// 相关修复：本测试实测期间发现 CalcLetterBox 对内容做 stride(32) 对齐导致内容长宽比
// 被拉伸（360→384），与 ultralytics 标准 letterbox 不一致，输出坐标系统性偏移数十像素；
// 已在 raven-onnxruntime/vision/preprocess_config.go 移除该对齐（所有既有 OBB 门控测试
// 指标同步大幅改善）。本测试阈值按修复后实测标定。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models" // init() 注册 predictor
	"github.com/DavidSche/raven-go/pkg/types"
)

// yolo11RefDet 参考检测：det/seg/pose 共用 box；seg 增 mask_area/mask_centroid；pose 增 keypoints
type yolo11RefDet struct {
	ClassID      int          `json:"class_id"`
	Score        float64      `json:"score"`
	Box          [4]float64   `json:"box"` // x1,y1,x2,y2（原图坐标）
	MaskArea     float64      `json:"mask_area,omitempty"`
	MaskCentroid [2]float64   `json:"mask_centroid,omitempty"` // x,y
	KeyPoints    [][3]float64 `json:"keypoints,omitempty"`     // [x,y,conf]×17
}

type yolo11TaskCase struct {
	name       string
	modelType  string // yolov11 / yolov11-seg / yolov11-pose
	modelRel   string
	inputSize  int // 640（与参考生成 imgsz 一致）
	numClasses int // det/seg=80、pose=1（引擎直接透传，0 会致 0 候选）
	imgRel     string
	refFile    string
	imgSize    image.Point
	// box 断言阈值（实测见注释）
	minMatched     int
	minMeanIOU     float64
	maxMeanBoxDist float64
	// seg 掩膜断言（checkMask=true 时生效）
	checkMask        bool
	maxMaskCentDist  float64
	minMaskAreaRatio float64
	maxMaskAreaRatio float64
	// pose 关键点断言（maxKptDist>0 时生效，仅统计参考置信度>=0.3 的关键点）
	maxKptDist float64
}

func TestVerifyYolo11Det_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测（letterbox 修复后）：13/15 匹配、meanIoU≈0.967、box 质心残差≈3.4px。
			// 2 个未匹配为 conf≈0.45 边沿检测（.pt 与 onnx NMS 口径差异）。minMatched=11 留裕量。
			name:      "det-orig-1.78",
			modelType: "yolov11", modelRel: filepath.Join("models", "yolo11", "yolo11m.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace.jpg", refFile: "det_ultralytics_yolo11_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 11, minMeanIOU: 0.85, maxMeanBoxDist: 10.0,
		}, {
			// 实测：9/9 匹配、meanIoU≈0.934、残差≈4.5px（超宽裁剪截断人物，口径同 OBB wide）
			name:      "det-wide-6.19",
			modelType: "yolov11", modelRel: filepath.Join("models", "yolo11", "yolo11m.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "det_ultralytics_yolo11_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
		}, {
			// 实测：3/3 匹配、meanIoU≈0.981、残差≈2.1px（纵向条带仅含 3 个目标）
			name:      "det-tall-0.39",
			modelType: "yolov11", modelRel: filepath.Join("models", "yolo11", "yolo11m.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "det_ultralytics_yolo11_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
		}, {
			// 实测：9/9 匹配、meanIoU≈0.970、残差≈1.8px（无 pad 对照）
			name:      "det-square-1.0",
			modelType: "yolov11", modelRel: filepath.Join("models", "yolo11", "yolo11m.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "det_ultralytics_yolo11_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo11Seg_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：box 13/15@0.967/3.4px；mask 质心≈8.4px、面积比≈1.03（Go 掩膜略大于 .pt，
			// 源于 mask 采样量化；阈值区间 [0.7,1.4] 留裕量）
			name:      "seg-orig-1.78",
			modelType: "yolov11-seg", modelRel: filepath.Join("models", "yolo11", "yolo11m-seg.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace.jpg", refFile: "seg_ultralytics_yolo11_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 11, minMeanIOU: 0.85, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		}, {
			// 实测：9/9@0.934/4.5px；mask 质心≈7.7px、面积比≈1.12
			name:      "seg-wide-6.19",
			modelType: "yolov11-seg", modelRel: filepath.Join("models", "yolo11", "yolo11m-seg.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "seg_ultralytics_yolo11_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.5,
		}, {
			// 实测：3/3@0.981/2.1px；mask 质心≈3.2px、面积比≈0.98
			name:      "seg-tall-0.39",
			modelType: "yolov11-seg", modelRel: filepath.Join("models", "yolo11", "yolo11m-seg.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "seg_ultralytics_yolo11_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 10.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		}, {
			// 实测：9/9@0.970/1.8px；mask 质心≈3.3px、面积比≈0.95
			name:      "seg-square-1.0",
			modelType: "yolov11-seg", modelRel: filepath.Join("models", "yolo11", "yolo11m-seg.onnx"),
			inputSize: 640, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "seg_ultralytics_yolo11_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0,
			checkMask: true, maxMaskCentDist: 10.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo11Pose_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：11/12 匹配、meanIoU≈0.929、box 残差≈6.6px；关键点平均≈4.7px
			// （1 个未匹配为边沿 person 检测口径差异）
			name:      "pose-orig-1.78",
			modelType: "yolov11-pose", modelRel: filepath.Join("models", "yolo11", "yolo11m-pose.onnx"),
			inputSize: 640, numClasses: 1,
			imgRel: "palace.jpg", refFile: "pose_ultralytics_yolo11_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 9, minMeanIOU: 0.8, maxMeanBoxDist: 12.0, maxKptDist: 12.0,
		}, {
			// 实测：11/11 匹配、meanIoU≈0.965、残差≈2.1px；关键点≈3.2px
			name:      "pose-wide-6.19",
			modelType: "yolov11-pose", modelRel: filepath.Join("models", "yolo11", "yolo11m-pose.onnx"),
			inputSize: 640, numClasses: 1,
			imgRel: "palace_wide.jpg", refFile: "pose_ultralytics_yolo11_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 8, minMeanIOU: 0.8, maxMeanBoxDist: 10.0, maxKptDist: 10.0,
		}, {
			// 实测：3/3 匹配、meanIoU≈0.964、残差≈2.2px；关键点≈3.0px
			name:      "pose-tall-0.39",
			modelType: "yolov11-pose", modelRel: filepath.Join("models", "yolo11", "yolo11m-pose.onnx"),
			inputSize: 640, numClasses: 1,
			imgRel: "palace_tall.jpg", refFile: "pose_ultralytics_yolo11_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0, maxKptDist: 10.0,
		}, {
			// 实测：9/9 匹配、meanIoU≈0.982、残差≈1.2px；关键点≈1.4px
			name:      "pose-square-1.0",
			modelType: "yolov11-pose", modelRel: filepath.Join("models", "yolo11", "yolo11m-pose.onnx"),
			inputSize: 640, numClasses: 1,
			imgRel: "palace_square.jpg", refFile: "pose_ultralytics_yolo11_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0, maxKptDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

// ── 共享核对逻辑 ─────────────────────────────────────

func verifyYolo11Task(t *testing.T, c yolo11TaskCase) {
	root := filepath.Clean(filepath.Join("..", ".."))

	// 前置资源检查（缺失即跳过）
	modelPath := filepath.Join(root, c.modelRel)
	dllPath := filepath.Join(root, "lib", "onnxruntime.dll")
	imgPath := filepath.Join("testdata", c.imgRel)
	refPath := filepath.Join("testdata", c.refFile)
	for _, p := range []string{modelPath, dllPath, imgPath, refPath} {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			t.Skipf("resource not present: %s", p)
		}
	}

	// 加载图像，钉住尺寸
	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatalf("open image: %v", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode image: %v", err)
	}
	if got := img.Bounds().Size(); got != c.imgSize {
		t.Fatalf("testdata image size = %v, want %v — reference JSON 与图像不匹配", got, c.imgSize)
	}

	// 加载参考
	raw, err := os.ReadFile(refPath)
	if err != nil {
		t.Fatalf("read reference: %v", err)
	}
	var refs []yolo11RefDet
	if err := json.Unmarshal(raw, &refs); err != nil {
		t.Fatalf("parse reference: %v", err)
	}
	if len(refs) == 0 {
		t.Fatal("reference JSON is empty")
	}
	for i, r := range refs {
		if len(r.Box) != 4 {
			t.Fatalf("reference detection #%d has %d box coords, want 4", i, len(r.Box))
		}
	}
	if len(refs) < c.minMatched {
		t.Fatalf("reference has only %d detections, want >= %d — fixture regenerated at wrong imgsz/threshold?", len(refs), c.minMatched)
	}

	// 与服务端 simulation factory 同路径构建引擎
	cfg := &config.ModelConfig{
		Type:          c.modelType,
		ModelPath:     modelPath,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     c.inputSize,
		NumClasses:    c.numClasses,
	}
	eng, err := inference.NewEngineFromConfigWithGlobal(cfg, false, dllPath)
	if err != nil {
		t.Fatalf("build engine: %v", err)
	}
	defer eng.Destroy()

	dets, err := eng.Predict(img)
	if err != nil {
		t.Fatalf("predict: %v", err)
	}
	t.Logf("engine=%s model=%s image=%s size=%v go detections=%d reference=%d",
		c.modelType, filepath.Base(modelPath), filepath.Base(imgPath), img.Bounds().Size(), len(dets), len(refs))
	if len(dets) == 0 {
		t.Fatalf("no detections on %s — engine pipeline broken", filepath.Base(imgPath))
	}

	// 贪心 box IoU 匹配（同类别、按 IoU 降序、双向不重复）
	type pair struct {
		iou           float64
		goIdx, refIdx int
	}
	var pairs []pair
	for gi, d := range dets {
		for ri, r := range refs {
			if d.ClassID != r.ClassID {
				continue
			}
			pairs = append(pairs, pair{iou: boxIOU(d.Box, refBoxToRect(r.Box)), goIdx: gi, refIdx: ri})
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].iou > pairs[j].iou })

	const matchMinIoU = 0.3
	usedGo, usedRef := map[int]bool{}, map[int]bool{}
	type matched struct {
		goIdx, refIdx int
		iou           float64
	}
	matchedPairs := make([]matched, 0, len(pairs))
	for _, p := range pairs {
		if p.iou < matchMinIoU || usedGo[p.goIdx] || usedRef[p.refIdx] {
			continue
		}
		usedGo[p.goIdx], usedRef[p.refIdx] = true, true
		matchedPairs = append(matchedPairs, matched{p.goIdx, p.refIdx, p.iou})
	}
	t.Logf("matched (box IoU>=%.2f): %d/%d", matchMinIoU, len(matchedPairs), len(refs))
	if len(matchedPairs) == 0 {
		t.Fatal("no box IoU matches — absolute coordinates deviate from ultralytics reference")
	}

	// 汇总指标
	var iouSum, boxDistSum float64
	var maskCentSum, maskAreaRatioSum float64
	var maskCount, kptSum, kptCount float64
	for _, m := range matchedPairs {
		goD := dets[m.goIdx]
		refD := refs[m.refIdx]
		goCx := float64(goD.Box.Min.X+goD.Box.Max.X) / 2
		goCy := float64(goD.Box.Min.Y+goD.Box.Max.Y) / 2
		dx := goCx - refBoxCenterX(refD.Box)
		dy := goCy - refBoxCenterY(refD.Box)
		boxDist := math.Hypot(dx, dy)
		iouSum += m.iou
		boxDistSum += boxDist
		var maskLine, kptLine string
		if c.checkMask && goD.Mask != nil {
			area, cx, cy := grayMaskStats(goD.Mask)
			if area > 0 && refD.MaskArea > 0 {
				mcd := math.Hypot(cx-refD.MaskCentroid[0], cy-refD.MaskCentroid[1])
				mar := float64(area) / refD.MaskArea
				maskCentSum += mcd
				maskAreaRatioSum += mar
				maskCount++
				maskLine = fmt.Sprintf(" mask_d=%.1fpx area_ratio=%.2f", mcd, mar)
			}
		}
		if c.maxKptDist > 0 && len(goD.KeyPoints) == len(refD.KeyPoints) {
			if d, ok := meanKptDist(goD.KeyPoints, refD.KeyPoints, 0.3); ok {
				kptSum += d
				kptCount++
				kptLine = fmt.Sprintf(" kpt=%.1fpx", d)
			}
		}
		t.Logf("go#%-3d ref#%-3d cls=%d iou=%.3f box_d=%.1fpx dxy=(%+.1f,%+.1f)%s%s",
			m.goIdx, m.refIdx, goD.ClassID, m.iou, boxDist, dx, dy, maskLine, kptLine)
	}
	meanIOU := iouSum / float64(len(matchedPairs))
	meanBoxDist := boxDistSum / float64(len(matchedPairs))

	t.Logf("box: matched=%d/%d meanIoU=%.3f meanCentroidResidual=%.1fpx",
		len(matchedPairs), len(refs), meanIOU, meanBoxDist)
	if c.checkMask {
		t.Logf("mask: count=%d meanCentroidResidual=%.1fpx meanAreaRatio=%.2f",
			int(maskCount), maskCentSum/maskCount, maskAreaRatioSum/maskCount)
	}
	if c.maxKptDist > 0 {
		t.Logf("kpt:  count=%d meanKeypointDist=%.1fpx", int(kptCount), kptSum/kptCount)
	}

	// ── 断言 ──
	if len(matchedPairs) < c.minMatched {
		t.Errorf("matched = %d/%d, want >= %d", len(matchedPairs), len(refs), c.minMatched)
	}
	if meanIOU < c.minMeanIOU {
		t.Errorf("mean box IoU = %.3f, want >= %.2f", meanIOU, c.minMeanIOU)
	}
	if meanBoxDist > c.maxMeanBoxDist {
		t.Errorf("mean box centroid residual = %.1fpx, want <= %.1fpx", meanBoxDist, c.maxMeanBoxDist)
	}
	// 注意：mask/kpt 断言在指标**完全缺失**（count==0）时显式报错——若 decodeMask/decodeKeyPoints
	// 整体回归（返回 nil/空 mask、关键点长度不符），不能静默跳过（box 断言来自独立的
	// parseCandidates 路径，抓不住这两个路径的完全性回归）。部分覆盖（count>0 但小于匹配数）
	// 是合法场景：极小/截断目标可能无可见关键点（参考置信度全 <0.3）或空掩膜，不计入均值。
	if c.checkMask {
		if maskCount == 0 {
			t.Errorf("mask metrics absent (0/%d matched pairs) — nil/empty Go masks or missing reference mask stats (decodeMask regression?)",
				len(matchedPairs))
		} else {
			meanMaskCent := maskCentSum / maskCount
			meanMaskRatio := maskAreaRatioSum / maskCount
			if meanMaskCent > c.maxMaskCentDist {
				t.Errorf("mean mask centroid residual = %.1fpx, want <= %.1fpx", meanMaskCent, c.maxMaskCentDist)
			}
			if meanMaskRatio < c.minMaskAreaRatio || meanMaskRatio > c.maxMaskAreaRatio {
				t.Errorf("mean mask area ratio = %.2f, want in [%.2f, %.2f]", meanMaskRatio, c.minMaskAreaRatio, c.maxMaskAreaRatio)
			}
		}
	}
	if c.maxKptDist > 0 {
		if kptCount == 0 {
			t.Errorf("keypoint metrics absent (0/%d matched pairs) — keypoints missing/length mismatch or all reference keypoints low-confidence (decodeKeyPoints regression?)",
				len(matchedPairs))
		} else {
			meanKpt := kptSum / kptCount
			if meanKpt > c.maxKptDist {
				t.Errorf("mean keypoint distance = %.1fpx, want <= %.1fpx", meanKpt, c.maxKptDist)
			}
		}
	}
	t.Logf("SUMMARY: matched=%d/%d meanIoU=%.3f boxResidual=%.1fpx", len(matchedPairs), len(refs), meanIOU, meanBoxDist)
}

// ── 工具 ─────────────────────────────────────────────

func refBoxToRect(b [4]float64) image.Rectangle {
	return image.Rect(int(b[0]), int(b[1]), int(b[2]), int(b[3]))
}

func refBoxCenterX(b [4]float64) float64 { return (b[0] + b[2]) / 2 }
func refBoxCenterY(b [4]float64) float64 { return (b[1] + b[3]) / 2 }

func boxIOU(a, b image.Rectangle) float64 {
	inter := a.Intersect(b)
	if inter.Empty() {
		return 0
	}
	interArea := inter.Dx() * inter.Dy()
	union := a.Dx()*a.Dy() + b.Dx()*b.Dy() - interArea
	if union <= 0 {
		return 0
	}
	return float64(interArea) / float64(union)
}

// grayMaskStats 统计二值掩膜的面积与质心
func grayMaskStats(m *image.Gray) (area int, cx, cy float64) {
	b := m.Bounds()
	var n int
	var sx, sy int64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if m.GrayAt(x, y).Y > 0 {
				n++
				sx += int64(x)
				sy += int64(y)
			}
		}
	}
	if n == 0 {
		return 0, 0, 0
	}
	return n, float64(sx) / float64(n), float64(sy) / float64(n)
}

// meanKptDist 统计可见关键点（参考置信度>=confThresh）的平均距离
func meanKptDist(goKps []types.KeyPoint, ref [][3]float64, confThresh float64) (float64, bool) {
	var sum float64
	var n int
	for i := 0; i < len(goKps) && i < len(ref); i++ {
		if ref[i][2] < confThresh {
			continue
		}
		sum += math.Hypot(float64(goKps[i].X)-ref[i][0], float64(goKps[i].Y)-ref[i][1])
		n++
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}
