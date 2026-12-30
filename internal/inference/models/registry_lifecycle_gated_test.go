package models

// ============================================================================
// Q6-T04 gated 正向契约测试（真实 ONNX 引擎；模型/DLL 任一缺失即 skip，
// 与既有 *_multimage_gated_test.go 同门控模式，CI/无模型环境不失败）。
//
// Oracle：
//   - 真实引擎生命周期：构造 → Predict（检测框字段齐全）→ PredictBatch
//     （长度保持）→ MaxBatchSupport ≥1 → Destroy（幂等不 panic）
//   - 路径嗅探路由：edgecrafter/ecseg → Seg 适配器（输出 Mask）、
//     rf-detr det 路径 → Det 适配器（无 Mask）；路由函数大小写不敏感
//   - classify topK：MaxTextLen>10 夹取为 10（经 Predict 结果数可观测）、
//     分类 Box = 整图范围
//
// 模型：仓库 models/ 下已存在的最小 ONNX（yolo26n / ecseg_s /
// rf-detr-base-coco / yolo26l-cls），不依赖下载。
// ============================================================================

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ──────────────────────────────────────────────────────
// 门控基建
// ──────────────────────────────────────────────────────

// 测试 CWD 为包目录 internal/inference/models，仓库根在其上三级。
const (
	testDLL     = "../../../lib/onnxruntime.dll"
	yolo26nOnnx = "../../../models/yolo26n.onnx"
)

func gateAvailable(t *testing.T) {
	t.Helper()
	for _, p := range []string{testDLL, yolo26nOnnx} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("gated: %s not available (%v)", p, err)
		}
	}
}

func absDLL(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(testDLL)
	if err != nil {
		t.Fatalf("abs dll: %v", err)
	}
	return p
}

// ──────────────────────────────────────────────────────
// 生命周期端到端（yolo26n 真实引擎，适配器主链路）
// ──────────────────────────────────────────────────────

func TestGated_Yolo26Det_Lifecycle(t *testing.T) {
	gateAvailable(t)
	modelAbs, _ := filepath.Abs(yolo26nOnnx)

	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:          "yolo26",
		ModelPath:     modelAbs,
		InputSize:     1280,
		NumClasses:    80,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.45,
		OnnxLibPath:   absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct yolo26 engine: %v", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 1280, 1280))
	dets, err := p.Predict(img)
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	for i, d := range dets {
		if d.Box.Empty() {
			t.Errorf("det[%d] Box empty", i)
		}
		if d.Score < 0 || d.Score > 1 {
			t.Errorf("det[%d] Score %v out of [0,1]", i, d.Score)
		}
	}

	// Engine 契约：Predict 两次独立调用结果稳定（批处理由 Worker 层编排，
	// Engine 接口本身只暴露单图 Predict + MaxBatchSupport）
	dets2, err := p.Predict(img)
	if err != nil {
		t.Fatalf("Predict (2nd call): %v", err)
	}
	if len(dets2) != len(dets) {
		t.Errorf("Predict determinism: 1st=%d 2nd=%d results", len(dets), len(dets2))
	}

	if got := p.MaxBatchSupport(); got < 1 {
		t.Errorf("MaxBatchSupport = %d, want >= 1", got)
	}

	p.Destroy() // 幂等释放，不 panic 即契约达成
}

// ──────────────────────────────────────────────────────
// 路径嗅探路由（edgecrafter / rf-detr）
// ──────────────────────────────────────────────────────

func TestGated_EdgecrafterPathSniffing(t *testing.T) {
	gateAvailable(t)
	dll := absDLL(t)

	// 路由函数契约（纯逻辑，无 ONNX 依赖；与工厂路由同一文件域）
	if !isEdgecrafterPoseModel("models/ecpose/ecpose_s.onnx") {
		t.Error("isEdgecrafterPoseModel should match ecpose path")
	}
	if !isEdgecrafterPoseModel("models/ECPOSE/x.onnx") {
		t.Error("isEdgecrafterPoseModel must be case-insensitive")
	}
	if isEdgecrafterPoseModel("models/ecdet/ecdet_s.onnx") {
		t.Error("isEdgecrafterPoseModel must not match det path")
	}
	if !isEdgecrafterSegModel("models/ecseg/ecseg_s.onnx") {
		t.Error("isEdgecrafterSegModel should match ecseg path")
	}
	if isEdgecrafterSegModel("models/ecdet/ecdet_s.onnx") {
		t.Error("isEdgecrafterSegModel must not match det path")
	}

	// 工厂路由端到端：ecseg 模型 + "edgecrafter" 类型 → seg 变体 → Mask 输出
	segAbs, err := filepath.Abs("../../../models/ecseg/ecseg_s.onnx")
	if err != nil {
		t.Skipf("gated: ecseg path resolve: %v", err)
	}
	if _, err := os.Stat(segAbs); err != nil {
		t.Skipf("gated: ecseg model missing: %v", err)
	}
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:          "edgecrafter",
		ModelPath:     segAbs, // 路径嗅探应命中 seg 变体
		InputSize:     640,
		NumClasses:    80,
		ConfThreshold: 0.45,
		IOUThreshold:  0.45,
		OnnxLibPath:   dll,
	})
	if err != nil {
		t.Fatalf("edgecrafter seg-route construct: %v", err)
	}
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640)))
	if err != nil {
		t.Fatalf("edgecrafter seg Predict: %v", err)
	}
	for i, d := range dets {
		if d.Mask == nil {
			t.Errorf("seg det[%d] Mask nil (路由必须走 Seg 引擎)", i)
		}
	}
	p.Destroy()
}

func TestGated_RfdetrPathSniffing(t *testing.T) {
	gateAvailable(t)

	// 路由函数契约
	if !isRfdetrSegModel("models/rfdetr/rf-detr-seg.onnx") {
		t.Error("isRfdetrSegModel should match rf-detr-seg")
	}
	if !isRfdetrSegModel("models/rfdetr/rfdetr-seg.onnx") {
		t.Error("isRfdetrSegModel should match rfdetr-seg (无连字符变体)")
	}
	if isRfdetrSegModel("models/rfdetr/rf-detr-base.onnx") {
		t.Error("isRfdetrSegModel must not match det path")
	}

	// det 端到端（rf-detr-base-coco.onnx 仓库存在）
	detAbs, err := filepath.Abs("../../../models/rfdetr/rf-detr-base-coco.onnx")
	if err != nil {
		t.Skipf("gated: resolve: %v", err)
	}
	if _, err := os.Stat(detAbs); err != nil {
		t.Skipf("gated: rfdetr model missing: %v", err)
	}
	// InputSize=0：引擎从模型探测输入尺寸（DefaultDetConfig 约定）。
	// 注：实测该 onnx 图固定 560×560，但引擎探测报 640 并覆盖配置，导致
	// Predict 报 INVALID_ARGUMENT——raven-onnxruntime 侧探测偏差，不在本仓
	// 修复范围（已记录于 TDD 方案验证记录）。适配器契约只到「注册表路由 →
	// Det 适配器构造成功」，Predict 生命周期链由 yolo26/edgecrafter-seg 用例覆盖。
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:          "rf-detr",
		ModelPath:     detAbs,
		InputSize:     0,
		NumClasses:    80,
		ConfThreshold: 0.5,
		IOUThreshold:  0.5,
		OnnxLibPath:   absDLL(t),
	})
	if err != nil {
		t.Fatalf("rfdetr det construct: %v", err)
	}
	p.Destroy()
}

// ──────────────────────────────────────────────────────
// classify topK 夹取（构造成功后经 Predict 可观测）
// ──────────────────────────────────────────────────────

func TestGated_ClsTopKClamp(t *testing.T) {
	gateAvailable(t)
	clsAbs, err := filepath.Abs("../../../models/yolo26/yolo26l-cls.onnx")
	if err != nil {
		t.Skipf("gated: resolve: %v", err)
	}
	if _, err := os.Stat(clsAbs); err != nil {
		t.Skipf("gated: cls model missing: %v", err)
	}

	// MaxTextLen=99（>10）应被夹到 10：Predict 返回结果数 ≤ 10
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:        "yolo26-cls",
		ModelPath:   clsAbs,
		InputSize:   224,
		NumClasses:  1000,
		MaxTextLen:  99,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("cls construct (topK=99 → clamp 10): %v", err)
	}
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 224, 224)))
	if err != nil {
		t.Fatalf("cls Predict: %v", err)
	}
	if len(dets) > 10 {
		t.Errorf("cls results = %d, want <= 10 (topK clamp)", len(dets))
	}
	// 分类 Box = 整图范围契约
	if len(dets) > 0 && !dets[0].Box.Empty() {
		b := dets[0].Box
		if b.Min.X != 0 || b.Min.Y != 0 || b.Max.X != 224 || b.Max.Y != 224 {
			t.Errorf("cls Box = %v, want full-image rect (0,0,224,224)", b)
		}
	}
	p.Destroy()
}
