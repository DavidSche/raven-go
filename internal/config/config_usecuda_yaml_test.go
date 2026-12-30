package config

// ============================================================================
// ai.use_cuda YAML 解析契约（GPU 复验实测捕获，RED→GREEN）
//
// 缺陷：AIConfig.UseCUDA 标注 yaml:"-"，config.yaml 的 ai.use_cuda 从未被
// 解析进内存配置——seed 只能用零值 false 落库，YAML 提供 GPU 缺省的意图失效
// （2026-09-18 GPU 复验：demo 配置 use_cuda: true 但种子 default 引擎仍 CPU）。
//
// 契约（与注释「启动会被数据库中配置覆盖」的优先级语义一致）：
//   C1 YAML use_cuda:true  + 空库          → 内存 true（seed 落库 true）
//   C2 DB 已有值（sync 链）                → DB 覆盖 YAML（sync_test 既有契约不变）
// ============================================================================

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_AIUseCUDA_FromYAML_True(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
ai:
  use_cuda: true
  models: {}
  default_model: default
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AI.GetEffectiveUseCUDA() {
		t.Error("cfg.AI.UseCUDA = false, want true（yaml ai.use_cuda: true 必须解析进内存配置）")
	}
}

func TestLoad_AIUseCUDA_FromYAML_DefaultFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
ai:
  models: {}
  default_model: default
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.GetEffectiveUseCUDA() {
		t.Error("cfg.AI.UseCUDA = true, want false（yaml 未声明时保持零值）")
	}
}

func TestLoad_AIUseCUDA_OnnxLibPath_FromYAML(t *testing.T) {
	// 同批豁免字段（onnx_lib_path / models_dir）一并锁定解析契约，
	// 防止只修 use_cuda 漏掉同族字段。
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
ai:
  use_cuda: false
  onnx_lib_path: ./custom/onnxruntime.dll
  models_dir: ./custom-models
  models: {}
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.GetEffectiveOnnxLibPath() != "./custom/onnxruntime.dll" {
		t.Errorf("OnnxLibPath = %q, want ./custom/onnxruntime.dll", cfg.AI.GetEffectiveOnnxLibPath())
	}
	if cfg.AI.GetEffectiveModelsDir() != "./custom-models" {
		t.Errorf("ModelsDir = %q, want ./custom-models", cfg.AI.GetEffectiveModelsDir())
	}
}
