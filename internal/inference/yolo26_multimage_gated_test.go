package inference_test

// YOLO26 det/seg/pose 多宽高比门控测试：覆盖动态输入家族的 GetInputShape 自适应路径。
//
// 背景：yolo26m.onnx / yolo26m-seg.onnx / yolo26m-pose.onnx 均为官方导出的
// imgsz=1280 **动态输入**模型（输入形状符号维度，ORT 接受任意尺寸）。引擎按配置
// InputSize=1280 经 FillCHWWithLetterbox 做方形 letterbox，postprocess 反算：
//   - det：box 减 pad/除 scale（postprocess）
//   - seg：box 同 det；mask 经 decodeMask 正向加 pad（x*scale+padX）采样原型
//   - pose：box 同 det；keypoint 经 decodeKeyPoints 减 pad/除 scale
//
// 本测试与 yolo11_multimage_gated_test.go（静态 640 输入）互补：yolo26 家族走
// 「动态输入 + GetInputShape 自适应」路径——NewDetEngine/NewSegEngine/NewPoseEngine
// 均会读取模型真实输入形状（ort.Session.GetInputShape），静态输入模型（如 yolo26x
// 固定 640）强制改用该尺寸，动态输入模型沿用配置 InputSize。曾因 GetInputShape
// 绑定错误（CastTypeInfoToTensorInfo）purego 段错误回滚过，本测试与其核心回归护栏
// （TestVerifyYolo26StaticInput_AutoAdapt）共同守护该路径。
//
// 图像：与 yolo11 det/seg/pose 测试共用 palace 场景 4 种宽高比
// （palace.jpg 1920×1080 / palace_wide.jpg 1920×310 / palace_tall.jpg 420×1080 /
// palace_square.jpg 1080×1080，裁剪框见 yolo11_multimage_gated_test.go 头注释）。
//
// 引擎：yolo26m.onnx / yolo26m-seg.onnx / yolo26m-pose.onnx（imgsz=1280 动态输入），
// InputSize=1280、NumClasses=80（det/seg）/1（pose）、conf=0.45、iou=0.5。
// 参考：每张变体图由官方 yolo26m.pt / yolo26m-seg.pt / yolo26m-pose.pt 以
// imgsz=1280、conf=0.45、iou=0.5 生成（det/seg/pose_ultralytics_yolo26_palace*_reference.json），
// 详见 raven-trainer/docs/EXPORT_SPEC.md §6.6 的再生成说明。
//
// 断言口径：与 yolo11 测试完全一致——复用 yolo11RefDet / yolo11TaskCase /
// verifyYolo11Task（box 贪心 IoU 匹配 + mask 质心/面积比 + 关键点距离）。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。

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

func TestVerifyYolo26Det_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测（@1280）：18/18 匹配、meanIoU≈0.977、box 质心残差≈2.7px
			name:      "det-orig-1.78",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26m.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace.jpg", refFile: "det_ultralytics_yolo26_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 11, minMeanIOU: 0.85, maxMeanBoxDist: 10.0,
		}, {
			// 实测：14/15 匹配、meanIoU≈0.961、残差≈2.7px
			name:      "det-wide-6.19",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26m.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "det_ultralytics_yolo26_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
		}, {
			// 实测：6/8 匹配、meanIoU≈0.968、残差≈3.0px（2 个未匹配为 .pt 与 onnx NMS 边沿口径差异）
			name:      "det-tall-0.39",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26m.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "det_ultralytics_yolo26_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
		}, {
			// 实测：11/14 匹配、meanIoU≈0.981、残差≈1.5px
			name:      "det-square-1.0",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26m.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "det_ultralytics_yolo26_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo26Seg_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：16/18 匹配、meanIoU≈0.971/2.0px；mask 质心≈2.8px、面积比≈0.99
			name:      "seg-orig-1.78",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26m-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace.jpg", refFile: "seg_ultralytics_yolo26_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 11, minMeanIOU: 0.85, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		}, {
			// 实测：13/14 匹配、meanIoU≈0.958/2.7px；mask 质心≈4.0px、面积比≈1.02
			name:      "seg-wide-6.19",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26m-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "seg_ultralytics_yolo26_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.5,
		}, {
			// 实测：8/11 匹配、meanIoU≈0.935/2.9px；mask 质心≈4.3px、面积比≈1.04
			name:      "seg-tall-0.39",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26m-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "seg_ultralytics_yolo26_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 10.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		}, {
			// 实测：16/18 匹配、meanIoU≈0.967/1.7px；mask 质心≈3.0px、面积比≈1.00
			name:      "seg-square-1.0",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26m-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "seg_ultralytics_yolo26_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0,
			checkMask: true, maxMaskCentDist: 10.0, minMaskAreaRatio: 0.7, maxMaskAreaRatio: 1.4,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo26Pose_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：12/12 匹配、meanIoU≈0.981/1.2px；关键点≈3.1px
			name:      "pose-orig-1.78",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26m-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace.jpg", refFile: "pose_ultralytics_yolo26_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 9, minMeanIOU: 0.8, maxMeanBoxDist: 12.0, maxKptDist: 12.0,
		}, {
			// 实测：11/11 匹配、meanIoU≈0.976/1.5px；关键点≈2.5px
			name:      "pose-wide-6.19",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26m-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_wide.jpg", refFile: "pose_ultralytics_yolo26_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 8, minMeanIOU: 0.8, maxMeanBoxDist: 10.0, maxKptDist: 10.0,
		}, {
			// 实测：6/6 匹配、meanIoU≈0.932/5.5px；关键点≈9.3px（纵向条带人体截断，kpt 略升）
			name:      "pose-tall-0.39",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26m-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_tall.jpg", refFile: "pose_ultralytics_yolo26_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 10.0, maxKptDist: 12.0,
		}, {
			// 实测：10/11 匹配、meanIoU≈0.955/3.0px；关键点≈2.1px（1 个未匹配为边沿口径差异）
			name:      "pose-square-1.0",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26m-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_square.jpg", refFile: "pose_ultralytics_yolo26_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 7, minMeanIOU: 0.85, maxMeanBoxDist: 8.0, maxKptDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

// 注：静态 640 模型的 letterbox/pad 反算绝对坐标已由 yolo11 静态 640 测试
// （yolo11_multimage_gated_test.go）核对同一套 FillCHWWithLetterbox + pad 补偿代码路径，
// 本测试只守卫生效（形状适配不回归），不重复生成 yolo26x 参考。
// ── 静态输入模型的 GetInputShape 自适应（核心回归护栏）───────────────────

// TestVerifyYolo26StaticInput_AutoAdapt 守护 GetInputShape 自适应路径本身：
// yolo26x 系列是固定 640×640 的**静态输入**模型（与动态 n/s/m/l 不同），
// 以生产默认 InputSize=1280 喂入时，引擎必须按模型真实输入形状（GetInputShape）
// 自动适配到 640——修复前（det/seg/pose 无此适配，仅 OBB 有）Predict 阶段会因
// 张量形状不匹配失败。曾因 GetInputShape 绑定错误（CastTypeInfoToTensorInfo）
// purego 段错误回滚过，本测试是核心回归护栏。
func TestVerifyYolo26StaticInput_AutoAdapt(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	tasks := []struct {
		name       string
		modelType  string
		modelRel   string
		numClasses int
	}{
		{"det", "yolo26", filepath.Join("models", "yolo26", "yolo26x.onnx"), 80},
		{"seg", "yolo26-seg", filepath.Join("models", "yolo26", "yolo26x-seg.onnx"), 80},
		{"pose", "yolo26-pose", filepath.Join("models", "yolo26", "yolo26x-pose.onnx"), 1},
	}
	imgPath := filepath.Join("testdata", "palace.jpg")
	if _, err := os.Stat(imgPath); os.IsNotExist(err) {
		t.Skipf("resource not present: %s", imgPath)
	}
	f, err := os.Open(imgPath)
	if err != nil {
		t.Fatalf("open image: %v", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode image: %v", err)
	}
	if got := img.Bounds().Size(); got != (image.Point{X: 1920, Y: 1080}) {
		t.Fatalf("testdata image size = %v, want 1920×1080", got)
	}

	for _, tc := range tasks {
		t.Run(tc.name, func(t *testing.T) {
			modelPath := filepath.Join(root, tc.modelRel)
			dllPath := filepath.Join(root, "lib", "onnxruntime.dll")
			for _, p := range []string{modelPath, dllPath} {
				if _, err := os.Stat(p); os.IsNotExist(err) {
					t.Skipf("resource not present: %s", p)
				}
			}
			// ── 模拟生产默认：InputSize=1280（yolo26x 实际为静态 640×640 输入）──
			cfg := &config.ModelConfig{
				Type:          tc.modelType,
				ModelPath:     modelPath,
				NumThreads:    1,
				ConfThreshold: 0.45,
				IOUThreshold:  0.5,
				InputSize:     1280,
				NumClasses:    tc.numClasses,
			}
			eng, err := inference.NewEngineFromConfigWithGlobal(cfg, false, dllPath)
			if err != nil {
				t.Fatalf("build engine: %v", err)
			}
			defer eng.Destroy()

			dets, err := eng.Predict(img)
			if err != nil {
				t.Fatalf("predict on static-input model with InputSize=1280: %v "+
					"(引擎应按模型真实输入形状 640 自动适配，而非按配置 1280 喂张量)", err)
			}
			t.Logf("engine=%s model=%s input_size=%d → static-640 auto-adapt OK, detections=%d",
				tc.modelType, filepath.Base(modelPath), cfg.InputSize, len(dets))
			if len(dets) == 0 {
				t.Fatalf("no detections on static-input %s — engine pipeline broken", tc.modelType)
			}
			// 框必须落在原图边界内（640 静态模型的 letterbox 反算正确）
			b := img.Bounds()
			for i, d := range dets {
				if d.Box.Min.X < b.Min.X || d.Box.Min.Y < b.Min.Y ||
					d.Box.Max.X > b.Max.X || d.Box.Max.Y > b.Max.Y {
					t.Errorf("detection #%d box %v outside image bounds %v (letterbox compensation broken)",
						i, d.Box, b)
				}
				if d.Box.Dx() <= 0 || d.Box.Dy() <= 0 {
					t.Errorf("detection #%d has degenerate box %v", i, d.Box)
				}
			}
		})
	}
}
