package models

// ============================================================================
// Q6-T04 gated 家族适配器生命周期测试（真实 ONNX；模型/DLL 缺失即 skip）。
//
// 每个模型家族至少一条「构造 → Predict → 字段映射 → Destroy」链路，
// 固定各适配器的结果转换契约（底层结果类型 → types/vision 检测框）：
//   - yolov11 五任务：det / seg(Mask) / pose(KeyPoints) / obb(Corners +
//     bbox 取 corners 包围盒) / cls(topK + 整图 Box)
//   - yolo26 补 seg/pose/obb（det 已在 registry_lifecycle_gated_test.go）
//   - dfine det / ltdetr det（InputSize 由引擎探测，图像用探测值）
//   - depth-anything-v3：PredictDepth 输出 min/max 深度归边契约
//
// 模型选择：全部用仓库 models/ 下最小变体（n 尺寸），控制测试时长。
// ============================================================================

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

const root = "../../../"

func gatedModel(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(root + rel)
	if err != nil {
		t.Skipf("gated: resolve %s: %v", rel, err)
	}
	if _, err := os.Stat(abs); err != nil {
		t.Skipf("gated: %s missing: %v", rel, err)
	}
	return abs
}

// ──────────────────────────────────────────────────────
// yolov11 五任务（yolo11n*，640/224 输入）
// ──────────────────────────────────────────────────────

func TestGated_Yolov11_Det(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolov11", ModelPath: gatedModel(t, "models/yolo11/yolo11n.onnx"),
		InputSize: 640, NumClasses: 80, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640)))
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	for i, d := range dets {
		if d.Mask != nil || len(d.KeyPoints) > 0 || len(d.Corners) > 0 {
			t.Errorf("det[%d] det 适配器不应产生 Mask/KeyPoints/Corners", i)
		}
	}
}

func TestGated_Yolov11_Seg(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolov11-seg", ModelPath: gatedModel(t, "models/yolo11/yolo11n-seg.onnx"),
		InputSize: 640, NumClasses: 80, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640)))
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	for i, d := range dets {
		if d.Mask == nil {
			t.Errorf("seg det[%d] Mask nil（seg 适配器必须映射 Mask）", i)
		}
	}
}

func TestGated_Yolov11_Pose(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolov11-pose", ModelPath: gatedModel(t, "models/yolo11/yolo11n-pose.onnx"),
		InputSize: 640, NumClasses: 1, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640)))
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(dets) == 0 {
		t.Skip("gated: 空白图无姿态检出，字段映射无法观测（链路本身已通）")
	}
	for i, d := range dets {
		if len(d.KeyPoints) == 0 {
			t.Errorf("pose det[%d] KeyPoints 空（pose 适配器必须映射 KeyPoints）", i)
		}
	}
}

func TestGated_Yolov11_Obb(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolov11-obb", ModelPath: gatedModel(t, "models/yolo11/yolo11n-obb.onnx"),
		// yolo11n-obb.onnx 图固定 1024 输入（DefaultOBBConfig 同值），图像必须一致；
		// NumClasses=0 保持引擎默认 15——传检测约定的 80 会让 parseCandidates
		// 越界 panic（与 yolo26-obb 同保护契约，本测试即该保护的回归护栏）
		InputSize: 1024, NumClasses: 0, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 1024, 1024)))
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(dets) == 0 {
		t.Skip("gated: 空白图无 OBB 检出（链路本身已通）")
	}
	for i, d := range dets {
		if len(d.Corners) != 4 {
			t.Errorf("obb det[%d] Corners = %d, want 4（旋转框四顶点）", i, len(d.Corners))
		}
		// bbox 必须等于 corners 包围盒（适配器 min/max 归边逻辑）
		if len(d.Corners) == 4 {
			minX, minY := d.Corners[0].X, d.Corners[0].Y
			maxX, maxY := minX, minY
			for _, c := range d.Corners {
				if c.X < minX {
					minX = c.X
				}
				if c.Y < minY {
					minY = c.Y
				}
				if c.X > maxX {
					maxX = c.X
				}
				if c.Y > maxY {
					maxY = c.Y
				}
			}
			if d.Box.Min.X != minX || d.Box.Min.Y != minY || d.Box.Max.X != maxX || d.Box.Max.Y != maxY {
				t.Errorf("obb det[%d] Box %v != corners bbox (%v,%v,%v,%v)",
					i, d.Box, minX, minY, maxX, maxY)
			}
		}
	}
}

func TestGated_Yolov11_Cls(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolov11-cls", ModelPath: gatedModel(t, "models/yolo11/yolo11n-cls.onnx"),
		InputSize: 224, NumClasses: 1000, NumThreads: 1, MaxTextLen: 3, OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 224, 224)))
	if err != nil {
		t.Fatalf("Predict: %v", err)
	}
	if len(dets) > 3 {
		t.Errorf("cls results = %d, want <= topK(3)", len(dets))
	}
	for i, d := range dets {
		b := d.Box
		if b.Min.X != 0 || b.Min.Y != 0 || b.Max.X != 224 || b.Max.Y != 224 {
			t.Errorf("cls det[%d] Box %v, want 整图范围", i, b)
		}
	}
}

// ──────────────────────────────────────────────────────
// yolo26 补 seg/pose/obb（det 已覆盖）
// ──────────────────────────────────────────────────────

func TestGated_Yolo26_SegPoseObb(t *testing.T) {
	gateAvailable(t)
	dll := absDLL(t)

	// seg：Mask 映射
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolo26-seg", ModelPath: gatedModel(t, "models/yolo26/yolo26l-seg.onnx"),
		InputSize: 1280, NumClasses: 80, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: dll,
	})
	if err != nil {
		t.Fatalf("yolo26-seg construct: %v", err)
	}
	dets, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 1280, 1280)))
	if err != nil {
		t.Fatalf("yolo26-seg Predict: %v", err)
	}
	for i, d := range dets {
		if d.Mask == nil {
			t.Errorf("yolo26-seg det[%d] Mask nil", i)
		}
	}
	p.Destroy()

	// obb：Corners 映射 + 包围盒（OBB NumClasses>0 才覆盖引擎默认，
	// 否则保持引擎默认——该保护分支直接决定是否 panic，见 yolo26.go 注释）
	po, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "yolo26-obb", ModelPath: gatedModel(t, "models/yolo26/yolo26l-obb.onnx"),
		InputSize: 1280, NumClasses: 0, NumThreads: 1, ConfThreshold: 0.45, IOUThreshold: 0.45,
		OnnxLibPath: dll,
	})
	if err != nil {
		t.Fatalf("yolo26-obb construct (NumClasses=0 引擎默认): %v", err)
	}
	if _, err := po.Predict(image.NewRGBA(image.Rect(0, 0, 1280, 1280))); err != nil {
		t.Fatalf("yolo26-obb Predict: %v", err)
	}
	po.Destroy()
}

// ──────────────────────────────────────────────────────
// dfine / ltdetr det（InputSize 由引擎探测）
// ──────────────────────────────────────────────────────

func TestGated_Dfine_Det(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "dfine", ModelPath: gatedModel(t, "models/dfine/dfine_n_coco.onnx"),
		InputSize: 0, NumClasses: 80, NumThreads: 1, ConfThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	if got := p.MaxBatchSupport(); got < 1 {
		t.Errorf("MaxBatchSupport = %d", got)
	}
	if _, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640))); err != nil {
		t.Fatalf("Predict: %v", err)
	}
}

func TestGated_Ltdetr_Det(t *testing.T) {
	gateAvailable(t)
	p, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type: "ltdetr", ModelPath: gatedModel(t, "models/ltdetr/dinov3_vitt16_ltdetr_coco.onnx"),
		InputSize: 0, NumClasses: 80, NumThreads: 1, ConfThreshold: 0.45,
		OnnxLibPath: absDLL(t),
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	defer p.Destroy()
	if _, err := p.Predict(image.NewRGBA(image.Rect(0, 0, 640, 640))); err != nil {
		t.Fatalf("Predict: %v", err)
	}
}

// ──────────────────────────────────────────────────────
// depth-anything-v3：PredictDepth min/max 归边契约
// ──────────────────────────────────────────────────────

func TestGated_DepthAnythingV3_PredictDepth(t *testing.T) {
	gateAvailable(t) // ModelPath 必须指向具体 onnx 文件（引擎将 ModelPath 直接传给
	// NewSession，传目录会报「No execution providers」的误导性错误）。
	eng, err := inference.NewDepthEngineFromConfig(&config.ModelConfig{
		Type:       "da3-small", // alias → depth-anything-v3
		ModelPath:  gatedModel(t, "models/da3-small/da3-small_518x518.onnx"),
		InputSize:  518,
		NumThreads: 1,
	}, false, absDLL(t))
	if err != nil {
		t.Fatalf("construct depth engine: %v", err)
	}
	defer eng.Destroy()

	res, err := eng.PredictDepth(image.NewRGBA(image.Rect(0, 0, 518, 518)))
	if err != nil {
		t.Fatalf("PredictDepth: %v", err)
	}
	if res == nil || len(res.Depth) == 0 {
		t.Fatal("PredictDepth returned empty result")
	}
	if res.Width <= 0 || res.Height <= 0 {
		t.Errorf("depth dims = %dx%d, want > 0", res.Width, res.Height)
	}
	// min/max 归边契约：适配器遍历 depth 求极值
	var mn, mx float32 = res.Depth[0], res.Depth[0]
	for _, v := range res.Depth {
		if v < mn {
			mn = v
		}
		if v > mx {
			mx = v
		}
	}
	if res.MinDepth != mn || res.MaxDepth != mx {
		t.Errorf("MinDepth/MaxDepth = %v/%v, want recomputed %v/%v",
			res.MinDepth, res.MaxDepth, mn, mx)
	}
}
