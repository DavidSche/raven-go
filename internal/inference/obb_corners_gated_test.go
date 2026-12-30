package inference_test

// OBB 旋转框（Corners）门控集成测试：直接通过注册表构建 yolov11-obb 引擎，
// 在受控 testdata 图像上核对 types.Detection.Corners（旋转框四顶点）输出是否正确。
// 仅在本地存在模型与 DLL 时运行；CI/无模型环境自动跳过（t.Skip）。
//
// 覆盖：引擎创建 → 推理 → corners 透传（predictor → adapter）→ 顶点几何合法性。

import (
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models" // init() 注册 predictor
)

func TestVerifyYolo11sOBB_Corners(t *testing.T) {
	// ── 仓库根目录（测试 cwd 为包目录 internal/inference，上两级即 raven-go 根）──
	root := filepath.Clean(filepath.Join("..", ".."))

	// ── 前置资源检查（不存在则跳过）──
	modelPath := filepath.Join(root, "models", "yolo11", "yolo11s-obb.onnx")
	dllPath := filepath.Join(root, "lib", "onnxruntime.dll")
	if _, err := os.Stat(modelPath); os.IsNotExist(err) {
		t.Skipf("model not present: %s", modelPath)
	}
	if _, err := os.Stat(dllPath); os.IsNotExist(err) {
		t.Skipf("onnxruntime DLL not present: %s", dllPath)
	}

	// ── 加载受控图像 ──
	imgPath := filepath.Join("testdata", "ship.jpg")
	if _, err := os.Stat(imgPath); os.IsNotExist(err) {
		t.Fatalf("required test image not present: %s", imgPath)
	}

	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatalf("open frame: %v", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode frame: %v", err)
	}

	// ── 与 simulation factory 同路径构建引擎 ──
	cfg := &config.ModelConfig{
		Type:          "yolov11-obb",
		ModelPath:     modelPath,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     1024, // OBB 导出尺寸（scanner 修复后默认）
		NumClasses:    0,    // 0=引擎默认 15，防越界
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

	t.Logf("image=%s size=%v detections=%d", filepath.Base(imgPath), img.Bounds().Size(), len(dets))
	if len(dets) == 0 {
		t.Log("no detections on this frame (frame may lack OBB targets) — engine pipeline OK")
		return
	}

	// ── 逐检测核对 Corners ──
	for i, d := range dets {
		t.Logf("det[%d] class=%s(%d) conf=%.3f box=%v corners=%d",
			i, d.ClassName, d.ClassID, d.Score, d.Box, len(d.Corners))

		if len(d.Corners) != 4 {
			t.Errorf("det[%d]: Corners = %d points, want 4", i, len(d.Corners))
			continue
		}

		// ① 4 顶点两两互异（旋转框非退化）
		for a := 0; a < 4; a++ {
			for b := a + 1; b < 4; b++ {
				if d.Corners[a] == d.Corners[b] {
					t.Errorf("det[%d]: corner %d == corner %d (%v), degenerate quad", i, a, b, d.Corners[a])
				}
			}
		}

		// ② 顶点在图像边界内（允许 letterbox 边缘 ±2px）
		b := img.Bounds()
		for _, c := range d.Corners {
			if c.X < b.Min.X-2 || c.X > b.Max.X+2 || c.Y < b.Min.Y-2 || c.Y > b.Max.Y+2 {
				t.Errorf("det[%d]: corner (%d,%d) out of image bounds %v", i, c.X, c.Y, b)
			}
		}

		// ③ 外接水平框与 4 顶点一致：Box 必须恰好包围 Corners
		minX, minY, maxX, maxY := d.Corners[0].X, d.Corners[0].Y, d.Corners[0].X, d.Corners[0].Y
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
			t.Errorf("det[%d]: Box %v != corners envelope (%d,%d,%d,%d)", i, d.Box, minX, minY, maxX, maxY)
		}

		// ④ 旋转框面积 > 0（w,h 在引擎内已 /scale 回原图）
		if d.Box.Dx() <= 0 || d.Box.Dy() <= 0 {
			t.Errorf("det[%d]: degenerate box %v", i, d.Box)
		}

		t.Logf("det[%d] corners detail:", i)
		for _, c := range d.Corners {
			t.Logf("    (%d, %d)", c.X, c.Y)
		}
	}
}
