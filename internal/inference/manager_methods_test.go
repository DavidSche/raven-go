package inference

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

// ──────────────────────────────────────────────────────────────────────────
// ResolveUseCUDA / ResolveApiVersion（registry.go 中的包级函数）
// ──────────────────────────────────────────────────────────────────────────

func TestResolveUseCUDA_Nil(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{}
	got := ResolveUseCUDA(cfg)
	if got {
		t.Error("ResolveUseCUDA(nil) = true, want false")
	}
}

func TestResolveUseCUDA_True(t *testing.T) {
	t.Parallel()
	trueVal := true
	cfg := &config.ModelConfig{UseCUDA: &trueVal}
	got := ResolveUseCUDA(cfg)
	if !got {
		t.Error("ResolveUseCUDA(true) = false, want true")
	}
}

func TestResolveUseCUDA_False(t *testing.T) {
	t.Parallel()
	falseVal := false
	cfg := &config.ModelConfig{UseCUDA: &falseVal}
	got := ResolveUseCUDA(cfg)
	if got {
		t.Error("ResolveUseCUDA(false) = true, want false")
	}
}

// ResolveUseCoreML（镜像 ResolveUseCUDA 三态契约）
func TestResolveUseCoreML(t *testing.T) {
	t.Parallel()
	if ResolveUseCoreML(&config.ModelConfig{}) {
		t.Error("ResolveUseCoreML(nil) = true, want false")
	}
	trueVal, falseVal := true, false
	if !ResolveUseCoreML(&config.ModelConfig{UseCoreML: &trueVal}) {
		t.Error("ResolveUseCoreML(true) = false, want true")
	}
	if ResolveUseCoreML(&config.ModelConfig{UseCoreML: &falseVal}) {
		t.Error("ResolveUseCoreML(false) = true, want false")
	}
}

func TestResolveApiVersion_Zero(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{}
	version := ResolveApiVersion(cfg)
	if version != 0 {
		t.Errorf("ResolveApiVersion = %d, want 0", version)
	}
}

func TestResolveApiVersion_Custom(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{ApiVersion: 15}
	version := ResolveApiVersion(cfg)
	if int(version) != 15 {
		t.Errorf("ResolveApiVersion = %d, want 15", version)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// RegisteredPredictorTypes / RegisteredModelMetas（registry.go 中的包级函数）
// ──────────────────────────────────────────────────────────────────────────

func TestRegisteredModelMetas_Ordered(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	metas := RegisteredModelMetas()

	if len(metas) == 0 {
		t.Fatal("RegisteredModelMetas returned no entries after fake predictor registration")
	}

	foundFakeDetect := false
	foundFakeDepth := false
	for _, m := range metas {
		if m.Value == fakePredictorType {
			foundFakeDetect = true
		}
		if m.Value == fakeDepthType {
			foundFakeDepth = true
		}
	}
	if !foundFakeDetect {
		t.Errorf("RegisteredModelMetas missing fake predictor type %q", fakePredictorType)
	}
	if !foundFakeDepth {
		t.Errorf("RegisteredModelMetas missing fake depth type %q", fakeDepthType)
	}

	// Verify ordering by Order field
	for i := 1; i < len(metas); i++ {
		if metas[i].Order < metas[i-1].Order {
			t.Errorf("metas not sorted by Order at index %d: %d < %d", i, metas[i].Order, metas[i-1].Order)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────
// 助手: newTestManagerWithEngine — 构造使用指定 engine 的测试 Manager
// ──────────────────────────────────────────────────────────────────────────
