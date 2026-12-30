// Package models 实现 vision.Predictor 适配器并通过 init() 注册到 inference 注册表。
//
// 设计要点（v4 审核后版本）：
//   - 每个模型系列一个文件，init() 自动注册
//   - 适配器包装底层引擎（如 yolov11.DetEngine），实现 vision.Predictor
//   - 转换底层结果 → vision.Detection（raven-go 不直接依赖底层结果类型）
//   - alias 精简：只注册核心 type，变体名交给 manifest.json
//
// 触发 init：在 main.go 中 import _ "github.com/DavidSche/raven-go/internal/inference/models"
package models
