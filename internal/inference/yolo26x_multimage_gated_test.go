package inference_test

// YOLO26x 静态 640 输入的绝对坐标核对测试。
//
// 背景：yolo26x.onnx / yolo26x-seg.onnx / yolo26x-pose.onnx 是固定 640×640 的
// **静态输入**模型（与动态 n/s/m/l 家族不同）。引擎经 staticSquareInputSize
// （GetInputShape 自适应路径）把实际输入形状强制为 640——无论配置 InputSize 是多少。
// 本测试以「生产默认 InputSize=1280」喂入（与 yolo26_multimage_gated_test.go 的
// TestVerifyYolo26StaticInput_AutoAdapt 相同入口），自适应到 640 后做 **绝对坐标核对**，
// 补齐该路径只验证"能跑"的缺口：
//   - 参考由官方 yolo26x.pt / yolo26x-seg.pt / yolo26x-pose.pt 以 **imgsz=640**
//     生成（必须与引擎实际推理分辨率一致；若用 1280 生成参考会整体失配）
//   - 复用 yolo11TaskCase / verifyYolo11Task 的贪心 box IoU + mask/kpt 断言
//
// 图像/裁剪框与 yolo11/yolo26m 测试相同（palace 4 变体）。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。

import (
	"image"
	"path/filepath"
	"testing"
)

func TestVerifyYolo26XDet_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测（InputSize=1280 → 自适应 640，参考 @640）：15/16 匹配、meanIoU≈0.984、残差≈1.2px
			name:      "det-orig-1.78",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26x.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace.jpg", refFile: "det_ultralytics_yolo26x_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 10, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
		}, {
			// 实测：11/11 匹配、meanIoU≈0.978、残差≈1.5px
			name:      "det-wide-6.19",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26x.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "det_ultralytics_yolo26x_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
		}, {
			// 实测：6/6 匹配、meanIoU≈0.982、残差≈1.0px
			name:      "det-tall-0.39",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26x.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "det_ultralytics_yolo26x_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 3, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
		}, {
			// 实测：13/15 匹配、meanIoU≈0.982、残差≈0.8px
			name:      "det-square-1.0",
			modelType: "yolo26", modelRel: filepath.Join("models", "yolo26", "yolo26x.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "det_ultralytics_yolo26x_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 9, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo26XSeg_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：15/15 匹配、meanIoU≈0.984/1.3px；mask 质心≈7.6px、面积比≈1.02（640 分辨率 mask 较粗）
			name:      "seg-orig-1.78",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26x-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace.jpg", refFile: "seg_ultralytics_yolo26x_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 10, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
			checkMask: true, maxMaskCentDist: 18.0, minMaskAreaRatio: 0.6, maxMaskAreaRatio: 1.6,
		}, {
			// 实测：10/11 匹配、meanIoU≈0.979/1.5px；mask 质心≈6.5px、面积比≈1.13
			name:      "seg-wide-6.19",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26x-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_wide.jpg", refFile: "seg_ultralytics_yolo26x_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
			checkMask: true, maxMaskCentDist: 18.0, minMaskAreaRatio: 0.6, maxMaskAreaRatio: 1.6,
		}, {
			// 实测：7/7 匹配、meanIoU≈0.989/1.0px；mask 质心≈3.3px、面积比≈0.95
			name:      "seg-tall-0.39",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26x-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_tall.jpg", refFile: "seg_ultralytics_yolo26x_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 3, minMeanIOU: 0.8, maxMeanBoxDist: 12.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.6, maxMaskAreaRatio: 1.6,
		}, {
			// 实测：14/14 匹配、meanIoU≈0.990/1.0px；mask 质心≈2.4px、面积比≈0.99
			name:      "seg-square-1.0",
			modelType: "yolo26-seg", modelRel: filepath.Join("models", "yolo26", "yolo26x-seg.onnx"),
			inputSize: 1280, numClasses: 80,
			imgRel: "palace_square.jpg", refFile: "seg_ultralytics_yolo26x_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 9, minMeanIOU: 0.8, maxMeanBoxDist: 10.0,
			checkMask: true, maxMaskCentDist: 15.0, minMaskAreaRatio: 0.6, maxMaskAreaRatio: 1.6,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}

func TestVerifyYolo26XPose_MultimageAspectRatios(t *testing.T) {
	cases := []yolo11TaskCase{
		{
			// 实测：10/11 匹配、meanIoU≈0.982/1.3px；关键点≈4.1px
			name:      "pose-orig-1.78",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26x-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace.jpg", refFile: "pose_ultralytics_yolo26x_palace_orig_reference.json",
			imgSize:    image.Point{X: 1920, Y: 1080},
			minMatched: 8, minMeanIOU: 0.8, maxMeanBoxDist: 12.0, maxKptDist: 14.0,
		}, {
			// 实测：9/10 匹配、meanIoU≈0.969/2.2px；关键点≈2.3px
			name:      "pose-wide-6.19",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26x-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_wide.jpg", refFile: "pose_ultralytics_yolo26x_palace_wide_reference.json",
			imgSize:    image.Point{X: 1920, Y: 310},
			minMatched: 7, minMeanIOU: 0.8, maxMeanBoxDist: 12.0, maxKptDist: 14.0,
		}, {
			// 实测：4/4 匹配、meanIoU≈0.985/1.8px；关键点≈3.4px
			name:      "pose-tall-0.39",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26x-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_tall.jpg", refFile: "pose_ultralytics_yolo26x_palace_tall_reference.json",
			imgSize:    image.Point{X: 420, Y: 1080},
			minMatched: 2, minMeanIOU: 0.8, maxMeanBoxDist: 12.0, maxKptDist: 14.0,
		}, {
			// 实测：9/9 匹配、meanIoU≈0.980/2.1px；关键点≈1.6px
			name:      "pose-square-1.0",
			modelType: "yolo26-pose", modelRel: filepath.Join("models", "yolo26", "yolo26x-pose.onnx"),
			inputSize: 1280, numClasses: 1,
			imgRel: "palace_square.jpg", refFile: "pose_ultralytics_yolo26x_palace_square_reference.json",
			imgSize:    image.Point{X: 1080, Y: 1080},
			minMatched: 6, minMeanIOU: 0.8, maxMeanBoxDist: 10.0, maxKptDist: 12.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyYolo11Task(t, c) })
	}
}
