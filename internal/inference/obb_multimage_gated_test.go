package inference_test

// OBB 多宽高比门控测试：覆盖极端 letterbox 场景。
//
// 背景：OBB 引擎的坐标绝对值正确性依赖 letterbox pad 补偿与 scale 反算。
// 此前只验证了 ship.jpg（963×681，ratio 1.41）一个比例；本测试通过同源裁剪
// 生成极端宽高比的 ship 变体（保持像素比例），验证 pad/scale 在极端条件下仍正确：
//
//   - ship_wide.jpg   963×218  (4.42)  横向 letterbox，垂直方向 pad 大
//   - ship_tall.jpg   231×681  (0.34)  纵向 letterbox，水平方向 pad 大
//   - ship_square.jpg 681×681  (1.00)  无 pad（比例一致）
//   - ship.jpg（原图）  963×681  (1.41)  基线对照（复用既有 fixture）
//
// 变体裁剪框（自 ship.jpg 963×681，x=left, y=top, x2=right, y2=bottom）：
//   wide   = (0, 204, 963, 422)   tall = (346, 0, 577, 681)
//   square = (141, 0, 822, 681)
// （tall 右坐标 577 来自 int(963*0.60) 截断，产出 231px 宽；写 578 会得 232px 与 imgSize 断言不符）
// 参考生成：裁剪后以 imgsz=1280、conf=0.45、iou=0.5 跑官方 yolo26n-obb.pt
//	// 引擎：
//   - yolo26n-obb.onnx（官方导出 imgsz=1280 动态输入），InputSize=1280 直跑
//   - yolo11m-obb.onnx（官方导出 imgsz=1024 静态输入），InputSize=1024 → 引擎按
//     FillCHWWithLetterbox 把任意宽高比图像 pad 到固定 1024×1024 输入，postprocess
//     经 mapCornersToOrig 减 pad/除 scale 反算回原图——本测试即覆盖该静态输入模型的
//     letterbox 路径（yolo26 动态输入家族经 GetInputShape 自适应，yolo11 家族无此机制，
//     直接按配置 InputSize 建 tensor，静态路径更依赖 pad 补偿正确）。
//
// 注：2026-08 修复 CalcLetterBox 的 stride(32) 内容对齐后（与 ultralytics 标准
// letterbox 一致），本测试与 abs-coord/MX 的实测基线全面改善（见 EXPORT_SPEC §6.4）。
// 参考：每张变体图由官方 .pt 以 conf=0.45、iou=0.5 生成——yolo26n-obb.pt @imgsz=1280、
// yolo11m-obb.pt @imgsz=1024（详见 raven-trainer/docs/EXPORT_SPEC.md §6.3 的再生成说明）。
//
// 命名提示：无家族中缀的变体参考 obb_ultralytics_ship_{wide,tall,square}_reference.json
// 属于 yolo26n；yolo11 变体参考带家族中缀（obb_ultralytics_yolo11_ship_*_reference.json），
// 与 yolo11 基线参考（obb_ultralytics_ship_reference.json）区分。
// 回退实验范围：最终角点只经 mapCornersToOrig 一个路径（parseCandidates 的 origBox 仅用于
// NMS IoU，不参与输出角点）；禁用前者 pad 补偿即令 wide/tall/orig 全部 FAIL、square 仍 PASS。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。

import (
	"image"
	"path/filepath"
	"testing"
)

func TestVerifyOBB_MultimageAspectRatios(t *testing.T) {
	cases := []obbAbsCase{
		{
			// 实测（CalcLetterBox stride 对齐移除后）：17/20 匹配、meanIoU≈0.936、质心残差≈0.4px。
			// 3 个未匹配为 conf≈0.45 边沿检测口径差异（超宽裁剪截断船只）。
			// 主守卫是 maxMeanDist：pad 补偿回归表现为 ~141px 系统性偏移，远超 12px 上限。
			name:        "yolo26n-ship-wide-4.42",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26n-obb.onnx"),
			inputSize:   1280,
			imgRel:      "ship_wide.jpg",
			refFile:     "obb_ultralytics_ship_wide_reference.json",
			imgSize:     image.Point{X: 963, Y: 218},
			minMatched:  9,
			minMeanIOU:  0.45,
			maxMeanDist: 12.0,
		}, {
			name:        "yolo26n-ship-tall-0.34",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26n-obb.onnx"),
			inputSize:   1280,
			imgRel:      "ship_tall.jpg",
			refFile:     "obb_ultralytics_ship_tall_reference.json",
			imgSize:     image.Point{X: 231, Y: 681},
			minMatched:  15,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		}, {
			name:        "yolo26n-ship-square-1.0",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26n-obb.onnx"),
			inputSize:   1280,
			imgRel:      "ship_square.jpg",
			refFile:     "obb_ultralytics_ship_square_reference.json",
			imgSize:     image.Point{X: 681, Y: 681},
			minMatched:  40,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		}, {
			// 基线：复用既有 ship.jpg（与 TestVerifyOBB_AbsoluteCoords 的 yolo26n 用例同图、
			// 同参考 obb_ultralytics_yolo26_ship_reference.json），不新增 fixture。
			name:        "yolo26n-ship-orig-1.41",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26n-obb.onnx"),
			inputSize:   1280,
			refFile:     "obb_ultralytics_yolo26_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  45,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		},
		// ── yolov11 家族（静态 1024 输入，letterbox 路径）──
		// 模型 yolo11m-obb.onnx 官方导出 imgsz=1024 静态输入，InputSize=1024 与参考一致。
		// 实测（CalcLetterBox stride 对齐移除后）：tall 17/17@0.877、square 47/48@0.884、
		// orig 56/56@0.902；wide 17/18@0.817（超宽裁剪截断船只，1 个未匹配为边沿口径差异）。
		// 主守卫同为 maxMeanDist（pad 回归呈系统性大偏移，远超上限即失败）。
		{
			name:        "yolo11m-ship-wide-4.42",
			modelType:   "yolov11-obb",
			modelRel:    filepath.Join("models", "yolo11", "yolo11m-obb.onnx"),
			inputSize:   1024,
			imgRel:      "ship_wide.jpg",
			refFile:     "obb_ultralytics_yolo11_ship_wide_reference.json",
			imgSize:     image.Point{X: 963, Y: 218},
			minMatched:  10,
			minMeanIOU:  0.45,
			maxMeanDist: 12.0,
		}, {
			name:        "yolo11m-ship-tall-0.34",
			modelType:   "yolov11-obb",
			modelRel:    filepath.Join("models", "yolo11", "yolo11m-obb.onnx"),
			inputSize:   1024,
			imgRel:      "ship_tall.jpg",
			refFile:     "obb_ultralytics_yolo11_ship_tall_reference.json",
			imgSize:     image.Point{X: 231, Y: 681},
			minMatched:  14,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		}, {
			name:        "yolo11m-ship-square-1.0",
			modelType:   "yolov11-obb",
			modelRel:    filepath.Join("models", "yolo11", "yolo11m-obb.onnx"),
			inputSize:   1024,
			imgRel:      "ship_square.jpg",
			refFile:     "obb_ultralytics_yolo11_ship_square_reference.json",
			imgSize:     image.Point{X: 681, Y: 681},
			minMatched:  40,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		}, {
			// 基线：复用既有 yolo11m @1024 参考（与 abs-coord 的 yolov11 用例同图同参考），
			// 不新增 fixture。
			name:        "yolo11m-ship-orig-1.41",
			modelType:   "yolov11-obb",
			modelRel:    filepath.Join("models", "yolo11", "yolo11m-obb.onnx"),
			inputSize:   1024,
			refFile:     "obb_ultralytics_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  50,
			minMeanIOU:  0.6,
			maxMeanDist: 8.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyOBBAbsoluteCoords(t, c) })
	}
}
