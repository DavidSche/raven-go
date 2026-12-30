package config

// ============================================================================
// use_coreml YAML 解析契约（镜像 config_usecuda_yaml_test.go 同批口径）
// ============================================================================

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_AIUseCoreML_FromYAML_True(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
ai:
  use_coreml: true
  models: {}
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.AI.GetEffectiveUseCoreML() {
		t.Error("cfg.AI.UseCoreML = false, want true（yaml ai.use_coreml: true 必须解析进内存配置）")
	}
}

func TestLoad_AIUseCoreML_FromYAML_DefaultFalse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := `
ai:
  models: {}
`
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AI.GetEffectiveUseCoreML() {
		t.Error("cfg.AI.UseCoreML = true, want false（yaml 未声明时保持零值）")
	}
}
