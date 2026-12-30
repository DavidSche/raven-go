package inference_test

// OBB 全链路门控测试：官方 yolo26m-obb.pt / yolo26x-obb.pt
// → raven-trainer/scripts/export_obb_onnx.py 导出 → Go 引擎推理 →
// 与 ultralytics .pt 参考核对（复用 TestVerifyOBB_AbsoluteCoords 的核对逻辑）。
//
// 本测试验证「导出 → 推理」完整链路与引擎静态输入自适应：
//   - yolo26m：官方导出 imgsz=1280 动态输入模型，InputSize=1280 直跑。
//   - yolo26x：官方导出 imgsz=1024 **静态输入**模型，以生产默认 InputSize=1280
//     喂入，由引擎按真实输入形状（GetInputShape）自动适配到 1024。
//     若引擎自适应回归（曾因 CastTypeInfoToTensorInfo 绑定错误 purego 段错误而回滚过），
//     该子用例会以形状不匹配失败——这是 GetInputShape 修复的核心回归护栏。
//
// 实测记录：官方 .pt → export_obb_onnx.py → 本测试核对。2026-08 修复
// CalcLetterBox stride(32) 内容对齐后基线更新为 yolo26m 58/58 IoU 0.938、
// yolo26x 57/57 IoU 0.951（基线见 raven-trainer/docs/EXPORT_SPEC.md §6.4）。
// 模型引用仓库 models/yolo26/ 既有 onnx——与官方导出产物实测等价
//（仓库文件为早期官方权重导出，输入特性一致：m 动态 1280 / x 静态 1024），
// 故测试不依赖临时导出目录、长期可复现。
// 参考数据再生成：见 raven-trainer/docs/EXPORT_SPEC.md §6.3。
//
// 门控：模型/DLL/testdata 任一缺失即 t.Skip（CI、无模型环境不失败）。

import (
	"image"
	"path/filepath"
	"testing"
)

func TestVerifyOBB_MX_FullChain(t *testing.T) {
	cases := []obbAbsCase{
		{
			// 实测（CalcLetterBox stride 对齐移除后）：58/58 全匹配、meanIoU≈0.938、质心残差≈0.4px。
			name:        "yolo26m-official-export-1280",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26m-obb.onnx"),
			inputSize:   1280, // 导出 imgsz（与参考生成同尺寸）
			refFile:     "obb_ultralytics_yolo26m_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  45,
			minMeanIOU:  0.55,
			maxMeanDist: 8.0,
		}, {
			// 实测（CalcLetterBox stride 对齐移除后）：57/57 全匹配、meanIoU≈0.951、质心残差≈0.3px。
			// 静态 1024 模型 + 生产默认 1280 → 引擎自适应后精度优于 yolo26n（模型更大），
			// 证明自适应链路无损且坐标绝对值一致。
			name:        "yolo26x-official-export-static1024",
			modelType:   "yolo26-obb",
			modelRel:    filepath.Join("models", "yolo26", "yolo26x-obb.onnx"),
			inputSize:   1280, // 生产默认；引擎自动适配到静态 1024
			refFile:     "obb_ultralytics_yolo26x_ship_reference.json",
			imgSize:     image.Point{X: 963, Y: 681},
			minMatched:  50,
			minMeanIOU:  0.65,
			maxMeanDist: 6.0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { verifyOBBAbsoluteCoords(t, c) })
	}
}
