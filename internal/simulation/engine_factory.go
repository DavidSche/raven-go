package simulation

import (
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// EngineFactory 封装 inference.NewEngineFromConfigWithGlobal，
// 为 Simulation 提供独立的 Engine 构建入口，完全绕过 inference.Manager.RegisterModel。
//
// 设计理由：
//   - RegisterModel 属于"模型生命周期管理"，会污染 Manager.Models
//   - Simulation 本质是一次临时推理，不是模型注册
//   - 直接调用 NewEngineFromConfigWithGlobal 即可获得完整 Engine（含 predictor 适配）
type EngineFactory struct {
	useCUDA     bool
	useCoreML   bool
	onnxLibPath string
	log         *zap.SugaredLogger
}

// NewEngineFactory 从全局 AIConfig 读取 CUDA/CoreML/ONNX 设置，构建 EngineFactory。
func NewEngineFactory(cfg *config.Config) *EngineFactory {
	return &EngineFactory{
		useCUDA:     cfg.AI.GetEffectiveUseCUDA(),
		useCoreML:   cfg.AI.GetEffectiveUseCoreML(),
		onnxLibPath: cfg.AI.GetEffectiveOnnxLibPath(),
		log:         logger.With(zap.String("component", "simulation_engine_factory")),
	}
}

// Build 根据给定 ModelConfig 构建 inference.Engine。
// 调用方负责 Destroy（通常由 EngineCache 管理）。
func (f *EngineFactory) Build(modelCfg *config.ModelConfig) (inference.Engine, error) {
	f.log.Infow("building simulation engine",
		"type", modelCfg.Type,
		"modelPath", modelCfg.ModelPath,
		"useCUDA", f.useCUDA,
		"useCoreML", f.useCoreML,
	)
	return inference.NewEngineFromConfigWithGlobalEP(modelCfg, f.useCUDA, f.useCoreML, f.onnxLibPath)
}
