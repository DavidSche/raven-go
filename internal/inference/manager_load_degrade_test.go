package inference

// ============================================================================
// NewManager 模型加载降级语义回归（P0 边界设备韧性，RED→GREEN）
//
// 背景（2026-09-18 真实场景演示实测捕获）：ORT 1.30 CUDA EP 依赖加载失败时，
// 逐模型引擎创建失败曾使 NewManager 硬失败 → 整个平台 Bootstrap 中止——
// 一条坏模型记录（文件被移走/类型不再支持/引擎初始化失败）即可让服务无法启动。
//
// 修复后的契约：
//   C1 单条/部分模型失败 → 降级跳过，NewManager 成功，失败清单进日志
//   C2 全部模型失败     → 返回聚合错误（逐条原因可诊断），不空转
//   C3 无模型配置       → 成功（既有 TestNewManager_EmptyModels 契约不变）
//   C4 DefaultModel 未加载 → 确定性回退到已加载模型（default 优先，否则字典序最小）
// ============================================================================

import (
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

func init() { registerFakePredictors() }

// degradeCfg 装配最小可运行配置（复用 minRuntimeCfg 惯例）。
func degradeCfg(models map[string]config.ModelConfig, def string) *config.Config {
	return &config.Config{
		AI: config.AIConfig{
			Models:       models,
			DefaultModel: def,
		},
		Runtime: minRuntimeCfg(),
	}
}

// badModel 返回必定失败的模型配置：显式不存在的文件路径（路径预检查最先命中，
// 与 CUDA/引擎无关，任何环境确定性复现）。
func badModel() config.ModelConfig {
	return config.ModelConfig{
		Type:      "fakedetect",
		ModelPath: "./__definitely_missing__.onnx",
	}
}

// goodModel 返回走 fake 工厂（零 ONNX 依赖）的成功模型配置。
func goodModel() config.ModelConfig {
	return config.ModelConfig{Type: "fakedetect"}
}

// C1：单条失败降级跳过，好模型照常加载。
func TestNewManager_SingleBadModelDegrades(t *testing.T) {
	cfg := degradeCfg(map[string]config.ModelConfig{
		"default": goodModel(),
		"broken":  badModel(),
	}, "default")

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("C1: 单模型失败应降级而非中止启动: %v", err)
	}
	defer mgr.Stop()

	if _, ok := mgr.workerPools["default"]; !ok {
		t.Fatal("C1: 好模型 default 应照常加载进 workerPools")
	}
	if _, ok := mgr.workerPools["broken"]; ok {
		t.Fatal("C1: 失败模型不应进入 workerPools")
	}
}

// C1b：全部失败但配置非空 → 聚合错误（含逐条原因）。
func TestNewManager_AllModelsFailReturnsAggregateError(t *testing.T) {
	cfg := degradeCfg(map[string]config.ModelConfig{
		"ghost-a": badModel(),
		"ghost-b": badModel(),
	}, "ghost-a")

	mgr, err := NewManager(cfg)
	if err == nil {
		mgr.Stop()
		t.Fatal("C1b: 全部模型失败应返回错误")
	}
	if !strings.Contains(err.Error(), "ghost-a") || !strings.Contains(err.Error(), "ghost-b") {
		t.Fatalf("C1b: 聚合错误应含逐条原因，got: %v", err)
	}
}

// C3：空模型配置成功（既有契约不回退）。
func TestNewManager_NoModelsStillSucceeds(t *testing.T) {
	cfg := degradeCfg(map[string]config.ModelConfig{}, "default")

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("C3: 空模型配置应成功: %v", err)
	}
	defer mgr.Stop()
}

// C4：DefaultModel 未加载 → 确定性回退到 "default" 键。
func TestNewManager_DefaultModelFallbackPrefersDefault(t *testing.T) {
	cfg := degradeCfg(map[string]config.ModelConfig{
		"default": goodModel(),
		"alpha":   goodModel(),
	}, "missing-default")

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("C4: NewManager 应成功: %v", err)
	}
	defer mgr.Stop()

	if mgr.defaultModel != "default" {
		t.Fatalf("C4: 应回退到 default 键，got %q", mgr.defaultModel)
	}
}

// C4b：无 "default" 键 → 字典序最小（不依赖 map 遍历序）。
func TestNewManager_DefaultModelFallbackLexicographic(t *testing.T) {
	cfg := degradeCfg(map[string]config.ModelConfig{
		"zulu":  goodModel(),
		"alpha": goodModel(),
	}, "missing-default")

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("C4b: NewManager 应成功: %v", err)
	}
	defer mgr.Stop()

	if mgr.defaultModel != "alpha" {
		t.Fatalf("C4b: 应回退到字典序最小键 alpha，got %q", mgr.defaultModel)
	}
}

// pickFallbackDefault 单测：纯函数直接验证确定性。
func TestPickFallbackDefault_Deterministic(t *testing.T) {
	pools := map[string]*WorkerPool{
		"zulu":  NewWorkerPool(NewWorker(nil, &WorkerConfig{})),
		"alpha": NewWorkerPool(NewWorker(nil, &WorkerConfig{})),
		"beta":  NewWorkerPool(NewWorker(nil, &WorkerConfig{})),
	}
	if got := pickFallbackDefault(pools, "x"); got != "alpha" {
		t.Fatalf("无 default 键应取字典序最小 alpha，got %q", got)
	}
	pools["default"] = NewWorkerPool(NewWorker(nil, &WorkerConfig{}))
	if got := pickFallbackDefault(pools, "x"); got != "default" {
		t.Fatalf("有 default 键应优先 default，got %q", got)
	}
}
