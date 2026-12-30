package inference_test

// OBB 坐标绝对值核对门控集成测试：在真实图像 ship.jpg 上跑完整服务端推理链路
// （注册表 → yolov11-obb / yolo26-obb 引擎 → Predict → adapter → types.Detection.Corners），
// 将输出的旋转框四顶点与 ultralytics 官方 .pt 权重在同一图像上的预测结果
// 做多边形 IoU 匹配（贪心、同类别），核对坐标绝对值的一致性。
//
// 覆盖引擎（本测试由早期 TestVerifyYolo11mOBB_AbsoluteCoords 改名并扩展为表驱动）：
//   - yolov11-obb：models/yolo11/yolo11m-obb.onnx（官方 yolo11m-obb.pt 导出，imgsz=1024）
//   - yolo26-obb ：models/yolo26/yolo26n-obb.onnx（官方 yolo26n-obb.pt 导出，imgsz=1280）//
// yolo26m / yolo26x 的官方 .pt → 导出 → 推理全链路核对见 obb_mx_fullchain_gated_test.go
//（模型引用仓库 models/yolo26/，与官方导出产物实测等价；参考见下方再生成说明）。
//
// 背景：OBB 引擎曾存在 letterbox pad 未补偿缺陷（角点整体偏移 padY/scale ≈ 141px），
// 修复后本测试即作为「坐标绝对值」回归护栏：若 pad 补偿、scale 反算、角点映射任一环节
// 回归，匹配率与 IoU 会显著下降。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。
// 参考数据再生成：见 raven-trainer/docs/EXPORT_SPEC.md §6.3（权重→imgsz 映射表、
// 官方下载 URL、完整 Python 片段）。要点：conf=0.45 / iou=0.5（与 Go 引擎默认一致），
// imgsz 必须与模型导出尺寸一致——yolo11m=1024、yolo26n/m=1280、yolo26x=1024。

import (
	"encoding/json"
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

// obbRefDet 参考检测（ultralytics .pt 输出，角点已在原图坐标系）
type obbRefDet struct {
	ClassID int          `json:"class_id"`
	Score   float64      `json:"score"`
	Corners [][2]float64 `json:"corners"`
}

// fpt 浮点二维点（多边形运算用）
type fpt struct{ x, y float64 }

// obbAbsCase 一次引擎核对用例（阈值留有裕量，见各引擎实测注释）
type obbAbsCase struct {
	name      string
	modelType string
	modelRel  string // 相对 raven-go 根
	inputSize int    // 必须与参考生成 imgsz 一致
	imgRel    string // testdata 下图像文件名（默认 ship.jpg，空串时回退）
	refFile   string // testdata 下文件名
	imgSize   image.Point
	// 断言阈值（实测值见注释）
	minMatched  int
	minMeanIOU  float64
	maxMeanDist float64
}

func TestVerifyOBB_AbsoluteCoords(t *testing.T) {
	cases := []obbAbsCase{
		{
			// 实测（CalcLetterBox stride 对齐移除后）：56/56 匹配、meanIoU≈0.902、质心残差≈0.8px
			name:        "yolov11-yolo11m",
			modelType:   "yolov11-obb",
			modelRel:    filepath.Join("models", "yolo11", "yolo11m-obb.onnx"),
			inputSize:   1024, // 官方 yolo11m-obb.pt 导出 imgsz
			refFile:     "obb_ultralytics_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  50,
			minMeanIOU:  0.6,
			maxMeanDist: 8.0,
		}, {
			// 实测（CalcLetterBox stride 对齐移除后）：54/54 全匹配、meanIoU≈0.940、质心残差≈0.4px。
			// 此前 stride 对齐导致内容长宽比被拉伸（905→928），与 .pt 有 2-5 个边沿检测口径差异；
			// 修复后输入与 ultralytics 标准 letterbox 一致，全匹配。阈值保留裕量。
			// 注意：该 onnx 元数据 imgsz=[1280,1280]（官方导出）；引擎 DefaultOBBConfig/
			// scanner/前端预设已统一为 1280，静态输入模型（如 yolo26x-obb 固定 1024）
			// 由引擎按真实输入形状自动适配。测试显式用 1280 与参考对齐。
			name:        "yolo26-yolo26n",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26n-obb.onnx"),
			inputSize:   1280, // 官方 yolo26n-obb.pt 导出 imgsz（参考生成同尺寸）
			refFile:     "obb_ultralytics_yolo26_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  45,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyOBBAbsoluteCoords(t, c) })
	}
}

func verifyOBBAbsoluteCoords(t *testing.T, c obbAbsCase) {
	// ── 仓库根目录（测试 cwd 为包目录 internal/inference，上两级即 raven-go 根）──
	root := filepath.Clean(filepath.Join("..", ".."))

	// ── 前置资源检查（缺失即跳过）──
	modelPath := filepath.Join(root, c.modelRel)
	dllPath := filepath.Join(root, "lib", "onnxruntime.dll")
	imgRel := c.imgRel
	if imgRel == "" {
		imgRel = "ship.jpg"
	}
	imgPath := filepath.Join("testdata", imgRel)
	refPath := filepath.Join("testdata", c.refFile)
	for _, p := range []string{modelPath, dllPath, imgPath, refPath} {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			t.Skipf("resource not present: %s", p)
		}
	}

	// ── 加载参考图像，钉住尺寸（与参考 JSON 生成时一致）──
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

	// ── 加载 ultralytics 参考 ──
	raw, err := os.ReadFile(refPath)
	if err != nil {
		t.Fatalf("read reference: %v", err)
	}
	var refs []obbRefDet
	if err := json.Unmarshal(raw, &refs); err != nil {
		t.Fatalf("parse reference: %v", err)
	}
	if len(refs) == 0 {
		t.Fatal("reference JSON is empty")
	}
	for i, r := range refs {
		if len(r.Corners) != 4 {
			t.Fatalf("reference detection #%d has %d corners, want 4 — fixture corrupted or regenerated wrong", i, len(r.Corners))
		}
	}
	if len(refs) < c.minMatched {
		t.Fatalf("reference has only %d detections, want >= %d — fixture regenerated at wrong imgsz/threshold?", len(refs), c.minMatched)
	}

	// ── 与服务端 simulation factory 同路径构建 OBB 引擎 ──
	cfg := &config.ModelConfig{
		Type:          c.modelType,
		ModelPath:     modelPath,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     c.inputSize,
		NumClasses:    0, // 0=引擎默认 15，防越界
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
	t.Logf("engine=%s model=%s  image=%s size=%v  go detections=%d  ultralytics reference=%d",
		c.modelType, filepath.Base(modelPath), filepath.Base(imgPath), img.Bounds().Size(), len(dets), len(refs))
	if len(dets) == 0 {
		t.Fatalf("no detections on %s — engine pipeline broken", filepath.Base(imgPath))
	}

	// ── 贪心 IoU 匹配（同类别，按 IoU 降序，双向不重复）──
	type pair struct {
		iou           float64
		goIdx, refIdx int
	}
	var pairs []pair
	for gi, d := range dets {
		gc := detCornersToFpts(d.Corners)
		for ri, r := range refs {
			if d.ClassID != r.ClassID {
				continue
			}
			pairs = append(pairs, pair{iou: polyIOU(gc, refCornersToFpts(r.Corners)), goIdx: gi, refIdx: ri})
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

	t.Logf("matched (IoU>=%.2f): %d/%d", matchMinIoU, len(matchedPairs), len(refs))

	// ── 汇总指标：均值 IoU + 质心残差偏移（绝对值核对的核心指标）──
	var iouSum float64
	var distSum float64
	for _, m := range matchedPairs {
		gc := detCornersToFpts(dets[m.goIdx].Corners)
		rc := refCornersToFpts(refs[m.refIdx].Corners)
		dx, dy := centroid(gc).x-centroid(rc).x, centroid(gc).y-centroid(rc).y
		dist := math.Hypot(dx, dy)
		iouSum += m.iou
		distSum += dist
		t.Logf("go#%-3d ref#%-3d class=%d iou=%.3f d_centroid=(%+.1f,%+.1f) dist=%.1fpx  score %.3f vs %.3f",
			m.goIdx, m.refIdx, dets[m.goIdx].ClassID, m.iou, dx, dy, dist,
			dets[m.goIdx].Score, refs[m.refIdx].Score)
	}
	if len(matchedPairs) == 0 {
		t.Fatal("no IoU matches — absolute coordinates deviate from ultralytics reference")
	}
	meanIOU := iouSum / float64(len(matchedPairs))
	meanDist := distSum / float64(len(matchedPairs))

	// ── 断言 ──
	if len(matchedPairs) < c.minMatched {
		t.Errorf("matched = %d/%d, want >= %d (mean IoU %.3f, mean centroid dist %.1fpx)",
			len(matchedPairs), len(refs), c.minMatched, meanIOU, meanDist)
	}
	if meanIOU < c.minMeanIOU {
		t.Errorf("mean IoU = %.3f, want >= %.2f (matched %d/%d, mean centroid dist %.1fpx)",
			meanIOU, c.minMeanIOU, len(matchedPairs), len(refs), meanDist)
	}
	if meanDist > c.maxMeanDist {
		t.Errorf("mean centroid residual = %.1fpx, want <= %.1fpx (matched %d/%d, mean IoU %.3f)",
			meanDist, c.maxMeanDist, len(matchedPairs), len(refs), meanIOU)
	}
	t.Logf("SUMMARY: matched=%d/%d  meanIoU=%.3f  meanCentroidResidual=%.1fpx",
		len(matchedPairs), len(refs), meanIOU, meanDist)
}

// ── 多边形 IoU 工具（Sutherland–Hodgman 裁剪 + 鞋带面积，与既有 Python 对比脚本同算法）──

func shoelace(p []fpt) float64 {
	var s float64
	for i := range p {
		j := (i + 1) % len(p)
		s += p[i].x*p[j].y - p[j].x*p[i].y
	}
	return 0.5 * s
}

// ccw 归一为逆时针（裁剪算法要求裁剪多边形定向一致）
func ccw(poly []fpt) []fpt {
	if shoelace(poly) >= 0 {
		return poly
	}
	out := make([]fpt, len(poly))
	for i := range poly {
		out[i] = poly[len(poly)-1-i]
	}
	return out
}

func clipInside(p fpt, a, b fpt) bool {
	return (b.x-a.x)*(p.y-a.y)-(b.y-a.y)*(p.x-a.x) >= 0
}

func clipIntersect(p1, p2, a, b fpt) fpt {
	dx1, dy1 := p2.x-p1.x, p2.y-p1.y
	dx2, dy2 := b.x-a.x, b.y-a.y
	denom := dx1*dy2 - dx2*dy1
	if math.Abs(denom) < 1e-9 {
		return p2
	}
	t := ((a.x-p1.x)*dy2 - (a.y-p1.y)*dx2) / denom
	return fpt{x: p1.x + t*dx1, y: p1.y + t*dy1}
}

func clipPoly(subject, clip []fpt) []fpt {
	output := subject
	for i := range clip {
		a, b := clip[i], clip[(i+1)%len(clip)]
		inp := output
		out := make([]fpt, 0, len(inp)+2)
		for j := range inp {
			cur, prev := inp[j], inp[(j+len(inp)-1)%len(inp)]
			curIn, prevIn := clipInside(cur, a, b), clipInside(prev, a, b)
			if curIn {
				if !prevIn {
					out = append(out, clipIntersect(prev, cur, a, b))
				}
				out = append(out, cur)
			} else if prevIn {
				out = append(out, clipIntersect(prev, cur, a, b))
			}
		}
		output = out
	}
	return output
}

func polyIOU(p1, p2 []fpt) float64 {
	p1, p2 = ccw(p1), ccw(p2)
	inter := shoelace(clipPoly(p1, p2))
	if inter <= 0 {
		return 0
	}
	union := shoelace(p1) + shoelace(p2) - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

func centroid(p []fpt) fpt {
	var cx, cy float64
	for _, q := range p {
		cx += q.x
		cy += q.y
	}
	return fpt{x: cx / float64(len(p)), y: cy / float64(len(p))}
}

func detCornersToFpts(corners []types.Corner) []fpt {
	out := make([]fpt, len(corners))
	for i, c := range corners {
		out[i] = fpt{x: float64(c.X), y: float64(c.Y)}
	}
	return out
}

func refCornersToFpts(corners [][2]float64) []fpt {
	out := make([]fpt, len(corners))
	for i, c := range corners {
		out[i] = fpt{x: c[0], y: c[1]}
	}
	return out
}
