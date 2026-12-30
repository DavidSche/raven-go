package seed

// ============================================================================
// onnx_lib_path 缺省按 GOOS 选择动态库扩展名（macOS 部署说明编写时实测捕获）
//
// 缺陷：非 Windows 缺省曾写死 "./lib/onnxruntime.so"——darwin 动态库扩展名
// 为 .dylib，macOS 全新库 seed 会落无效路径，首次加载推理引擎即失败。
//
// 契约：
//   C1 空 yaml + 空库 → 按 GOOS 缺省：windows=.dll / darwin=.dylib / 其它=.so
//   C2 yaml 显式值优先后落库（既有优先级契约不变，本文件 C2 不重复——
//      由 TestSyncConfigWithStore_EmptyDBSeedsFromYAMLAndApplies 家族覆盖）
// ============================================================================

import (
	"context"
	"runtime"
	"testing"
)

func TestSyncConfigWithStore_OnnxLibPathDefaultFollowsGOOS(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	cfg.AI.OnnxLibPath = "" // 强制走 GOOS 缺省分支

	if err := SyncConfigWithStore(context.Background(), cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore: %v", err)
	}

	var want string
	switch runtime.GOOS {
	case "windows":
		want = "./lib/onnxruntime.dll"
	case "darwin":
		want = "./lib/onnxruntime.dylib"
	default:
		want = "./lib/onnxruntime.so"
	}

	// 回灌内存配置（sync 契约：种子值写回 cfg）
	if cfg.AI.OnnxLibPath != want {
		t.Errorf("OnnxLibPath = %q, want %q (GOOS=%s)", cfg.AI.OnnxLibPath, want, runtime.GOOS)
	}

	// 落库值一致
	val, err := st.GetAIGlobalConfig(context.Background(), "onnx_lib_path")
	if err != nil {
		t.Fatalf("GetAIGlobalConfig: %v", err)
	}
	if val != want {
		t.Errorf("db onnx_lib_path = %q, want %q (GOOS=%s)", val, want, runtime.GOOS)
	}
}

// TestSyncConfigWithStore_UseCoreMLSeedAndOverride —— use_coreml 全局键契约
// （镜像 use_cuda 语义：YAML 缺省种入空库；DB 已有值覆盖 YAML）。
func TestSyncConfigWithStore_UseCoreMLSeedAndOverride(t *testing.T) {
	ctx := context.Background()

	// C1 空库：YAML 缺省种入并回灌
	st := newTestStore(t)
	cfg := baseCfg()
	cfg.AI.UseCoreML = true
	if err := SyncConfigWithStore(ctx, cfg, st); err != nil {
		t.Fatalf("seed path: %v", err)
	}
	if !cfg.AI.UseCoreML {
		t.Error("empty db: UseCoreML should be seeded from yaml (true)")
	}
	dbVal, err := st.GetAIGlobalConfig(ctx, "use_coreml")
	if err != nil {
		t.Fatalf("GetAIGlobalConfig: %v", err)
	}
	if dbVal != "true" {
		t.Errorf("db use_coreml = %q, want true", dbVal)
	}

	// C2 DB 已有值：覆盖 YAML
	st2 := newTestStore(t)
	if err := st2.SaveAIGlobalConfig(ctx, "use_coreml", "false"); err != nil {
		t.Fatalf("preset db: %v", err)
	}
	cfg2 := baseCfg()
	cfg2.AI.UseCoreML = true // YAML 侧 true，DB 侧 false → DB 胜
	if err := SyncConfigWithStore(ctx, cfg2, st2); err != nil {
		t.Fatalf("override path: %v", err)
	}
	if cfg2.AI.UseCoreML {
		t.Error("db value should override yaml: UseCoreML = true, want false")
	}
}
