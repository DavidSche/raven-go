package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

// TestLoadConfig_NonExistentPath 验证 loadConfig 在不存在的路径上返回错误。
func TestLoadConfig_NonExistentPath(t *testing.T) {
	cfg, err := loadConfig("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for non-existent config path, got nil")
	}
	if cfg != nil {
		t.Fatalf("expected nil config on error, got %+v", cfg)
	}
}

// TestLoadConfig_ValidPath 验证 loadConfig 在有效的配置文件上成功。
func TestLoadConfig_ValidPath(t *testing.T) {
	// 使用临时文件模拟配置
	content := []byte(`# minimal valid config
server:
  host: "0.0.0.0"
  port: 8080
logging:
  level: "debug"
  format: "console"
  output: ""
`)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, content, 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadConfig(%q) failed: %v", cfgPath, err)
	}
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port = %d, want 8080", cfg.Server.Port)
	}
}

// TestSetupLogger_DefaultValues 验证 setupLogger 填充采样默认值。
func TestSetupLogger_DefaultValues(t *testing.T) {
	cfg := &config.Config{
		Logging: config.LoggingConfig{
			Level:  "debug",
			Format: "console",
		},
	}

	// 不应 panic
	setupLogger(cfg)
}
