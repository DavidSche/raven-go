package inference_test

// yolo26-obb 静态输入自动适配门控集成测试。
//
// 背景：仓库内 yolo26-obb 模型导出尺寸不统一 —— n/s/m/l 为 imgsz=1280 的动态输入
// 模型，而 yolo26x-obb 为固定 1024×1024 的静态输入模型。生产默认 InputSize 统一为
// 1280（scanner/引擎 DefaultOBBConfig/前端预设），若引擎不按模型真实输入形状适配，
// 用 1280 预处理去喂静态 1024 的模型会导致 ONNX Runtime 张量形状不匹配报错。
// NewOBBEngine 现已自动读取模型输入形状（ort.Session.GetInputShape，曾因绑定错误
// 崩溃已修复）：静态方形输入（如 1024）强制改用该尺寸。
//
// 本测试以「新生产默认 InputSize=1280」跑静态输入的 yolo26x-obb，验证引擎自动适配：
// 修复前该用例在 Predict 阶段因形状不匹配失败。
//
// 门控：模型/DLL/图像任一缺失即 t.Skip（CI、无模型环境不失败）。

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

func TestYOLO26OBB_StaticInputAutoAdapt(t *testing.T) {
	// ── 仓库根目录（测试 cwd 为包目录 internal/inference，上两级即 raven-go 根）──
	root := filepath.Clean(filepath.Join("..", ".."))

	// ── 前置资源检查（缺失即跳过）──
	modelPath := filepath.Join(root, "models", "yolo26", "yolo26x-obb.onnx")
	dllPath := filepath.Join(root, "lib", "onnxruntime.dll")
	imgPath := filepath.Join("testdata", "ship.jpg")
	for _, p := range []string{modelPath, dllPath, imgPath} {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			t.Skipf("resource not present: %s", p)
		}
	}

	// ── 加载图像 ──
	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatalf("open image: %v", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode image: %v", err)
	}

	// ── 模拟新生产默认：InputSize=1280（yolo26x-obb 实际为静态 1024×1024 输入）──
	cfg := &config.ModelConfig{
		Type:          "yolo26-obb",
		ModelPath:     modelPath,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		InputSize:     1280,
		NumClasses:    0,
	}
	eng, err := inference.NewEngineFromConfigWithGlobal(cfg, false, dllPath)
	if err != nil {
		t.Fatalf("build engine: %v", err)
	}
	defer eng.Destroy()

	dets, err := eng.Predict(img)
	if err != nil {
		t.Fatalf("predict on static-input model with InputSize=1280: %v "+
			"(引擎应按模型真实输入形状 1024 自动适配，而非按配置 1280 喂张量)", err)
	}
	t.Logf("engine=%s model=%s input_size=%d → static-1024 auto-adapt OK, detections=%d",
		"yolo26-obb", filepath.Base(modelPath), cfg.InputSize, len(dets))

	// ── 若模型确实输出了检测，角点必须落在图像边界内 ──
	b := img.Bounds()
	for i, d := range dets {
		for j, c := range d.Corners {
			if c.X < b.Min.X || c.X > b.Max.X || c.Y < b.Min.Y || c.Y > b.Max.Y {
				t.Errorf("det[%d] corner[%d] (%d,%d) out of image bounds %v", i, j, c.X, c.Y, b)
			}
		}
	}
}
