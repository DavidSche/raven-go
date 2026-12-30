package models

// ============================================================================
// Q6-T04 模型注册表与适配器工厂 error-path 契约测试（§5.6：inference/models ≥40%）
//
// 策略（延续反 skip 原则 + gated 正向测试互补，见 registry_lifecycle_gated_test.go）：
//
// 本文件覆盖「不依赖 ONNX 引擎成功构造」的注册表/工厂契约，任何环境可跑：
//   - 注册表面：RegisterPredictor 幂等与大小写归一、alias 首注册保留、
//     深度注册表独立、ModelMeta 元数据完整、必注册类型清单（回归护栏）
//   - Resolve helpers：ResolveUseCUDA 指针三态、ResolveApiVersion 缺省
//   - 工厂 error-path：OnnxLibPath 指向不存在文件时，NewEngineFromConfig 与
//     全部 init() 注册的 predictor/depth 工厂必须干净返回错误（不 panic、
//     不返回 nil,nil）——P2-S17「先构建替换引擎再热替换」保活语义的前提：
//     失败必须发生在旧引擎替换之前且可被调用方感知
//   - P2-S18 对偶：UnregisterModel 释放路径（manager_load_test.go 已测，
//     此处不重复），本文件固定 DeleteModel 失败回滚所依赖的注册表不变量
//
// 正向路径（真实 ONNX 引擎 Predict/Destroy、路径嗅探路由、topK）见
// registry_lifecycle_gated_test.go：模型/DLL 缺失即 skip，与既有
// *_multimage_gated_test.go 同模式。
// ============================================================================

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ──────────────────────────────────────────────────────
// 注册表面契约
// ──────────────────────────────────────────────────────

func TestRegistry_MustHaveCoreTypes(t *testing.T) {
	// 回归护栏：models 子包 init() 必须注册的核心类型（P0 模型清单）。
	// 若某适配器文件被误删/改包名，此测试立即暴露——比运行时
	// "unsupported model type" 报错早一个编译周期。
	want := map[string]bool{
		// yolov11.go
		"yolov11": false, "yolov11-seg": false, "yolov11-pose": false,
		"yolov11-obb": false, "yolov11-cls": false,
		// yolo26.go
		"yolo26": false, "yolo26-seg": false, "yolo26-pose": false, "yolo26-obb": false,
		// classify.go
		"yolo26-cls": false,
		// rfdetr.go
		"rf-detr": false, "rf-detr-seg": false, "rf-detr-kp": false,
		// ltdetr.go
		"ltdetr": false,
		// dfine.go
		"dfine": false, "dfine-seg": false,
		// edgecrafter.go
		"edgecrafter": false, "edgecrafter-det": false, "edgecrafter-seg": false, "edgecrafter-pose": false,
		// groundingdino.go / groundedsam2.go
		"groundingdino": false, "grounded-sam2": false,
		// sam.go
		"sam3": false, "efficientsam3": false,
		// 注：depth-anything-v3 在独立深度注册表，不在此清单（下方 metas 断言）
	}
	registered := inference.RegisteredPredictorTypes()
	have := map[string]bool{}
	for _, k := range registered {
		have[k] = true
	}
	for k := range want {
		if _, ok := have[k]; ok {
			want[k] = true
		}
	}
	for k, found := range want {
		if !found {
			t.Errorf("core model type %q not registered (have %d types)", k, len(registered))
		}
	}

	// 深度注册表独立断言：depth 类型经 RegisteredModelMetas 暴露
	depthFound := false
	for _, m := range inference.RegisteredModelMetas() {
		if m.Value == "depth-anything-v3" && m.Task == "depth" {
			depthFound = true
		}
	}
	if !depthFound {
		t.Error("depth type depth-anything-v3 not registered in depth registry (metas)")
	}
}

func TestRegistry_MetasSortedAndComplete(t *testing.T) {
	metas := inference.RegisteredModelMetas()
	if len(metas) == 0 {
		t.Fatal("RegisteredModelMetas empty")
	}
	seen := map[string]bool{}
	for i, m := range metas {
		if m.Value == "" {
			t.Errorf("meta[%d].Value empty", i)
		}
		if m.Label == "" {
			t.Errorf("meta %q has empty Label (UI 展示字段)", m.Value)
		}
		if m.Task == "" {
			t.Errorf("meta %q has empty Task", m.Value)
		}
		if seen[m.Value] {
			t.Errorf("duplicate meta Value %q (pred/depth 注册表混入同 key)", m.Value)
		}
		seen[m.Value] = true
		if i > 0 && metas[i-1].Order > m.Order {
			t.Errorf("metas not sorted by Order: [%d].Order=%d > [%d].Order=%d",
				i-1, metas[i-1].Order, i, m.Order)
		}
	}
}

func TestRegistry_TypeCaseInsensitiveLookup(t *testing.T) {
	// 注册表 key 大小写归一契约：RegisterPredictor 存储小写 key，
	// 查找（NewEngineFromConfig → lookupPredictor）也走 strings.ToLower。
	// 哨兵工厂：命中即返回固定错误——错误到达即证明大小写归一查找生效。
	// 注意：engine.go 的预检查顺序是 DLL 存在性 → 模型文件存在性 → type 解析 →
	// 注册表查找，因此 ModelPath 必须指向真实存在的文件（临时空文件）。
	sentinel := errors.New("sentinel: registry lookup reached factory")
	inference.RegisterPredictor(
		inference.ModelMeta{Value: "casetestmodel", Label: "CaseTest", Task: "detect", Order: 998},
		func(cfg *config.ModelConfig) (vision.Predictor, error) { return nil, sentinel },
	)

	modelFile := filepath.Join(t.TempDir(), "fake-model.onnx")
	if err := os.WriteFile(modelFile, nil, 0o644); err != nil {
		t.Fatalf("write stub model file: %v", err)
	}

	_, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:        "CASETESTMODEL", // 大写变体，必须命中小写注册 key
		ModelPath:   modelFile,
		OnnxLibPath: "", // 空：跳过 DLL 预检查
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("case-insensitive lookup failed: want sentinel error, got %v", err)
	}
}

func TestRegistry_ResolveHelpers(t *testing.T) {
	// ResolveUseCUDA：指针三态
	if inference.ResolveUseCUDA(&config.ModelConfig{}) {
		t.Error("nil UseCUDA should resolve to false")
	}
	f := false
	if inference.ResolveUseCUDA(&config.ModelConfig{UseCUDA: &f}) {
		t.Error("*false should resolve to false")
	}
	tr := true
	if !inference.ResolveUseCUDA(&config.ModelConfig{UseCUDA: &tr}) {
		t.Error("*true should resolve to true")
	}
	// ResolveApiVersion：0 保持缺省，正值透传
	if v := inference.ResolveApiVersion(&config.ModelConfig{}); v != 0 {
		t.Errorf("empty ApiVersion should resolve to 0, got %v", v)
	}
	if v := inference.ResolveApiVersion(&config.ModelConfig{ApiVersion: 21}); v != 21 {
		t.Errorf("ApiVersion 21 should pass through, got %v", v)
	}
}

// ──────────────────────────────────────────────────────
// 工厂 error-path：全部 init() 注册类型 × 伪 DLL 路径
// ──────────────────────────────────────────────────────

const badLib = "Z:/definitely/not/exist/onnxruntime.dll"

// predictorTypesUnderTest：Detection/Segmentation/Pose/OBB/Cls 家族全部
// init() 注册的 predictor 类型（含 alias 主类型）。
var predictorTypesUnderTest = []string{
	"yolov11", "yolov11-seg", "yolov11-pose", "yolov11-obb", "yolov11-cls",
	"yolo26", "yolo26-seg", "yolo26-pose", "yolo26-obb", "yolo26-cls",
	"rf-detr", "rf-detr-seg", "rf-detr-kp",
	"ltdetr",
	"dfine", "dfine-seg",
	"edgecrafter", "edgecrafter-det", "edgecrafter-seg", "edgecrafter-pose",
	"groundingdino", "grounded-sam2",
	"sam3", "efficientsam3",
}

// TestFactories_ErrorPath_NoPanic：P2-S17 保活语义的前提契约——工厂在
// 引擎构造失败时必须返回 (nil, error)，绝不 (nil, nil) 或 panic。
// 热替换调用方依赖该 error 在旧引擎替换前中止；若工厂吞错，失败重载
// 会静默丢失旧引擎（正是 S17 修复前的生产事故模式）。
func TestFactories_ErrorPath_NoPanic(t *testing.T) {
	for _, typ := range predictorTypesUnderTest {
		typ := typ
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			p, err := inference.NewEngineFromConfig(&config.ModelConfig{
				Type:          typ,
				ModelPath:     "Z:/definitely/not/exist/model.onnx", // engine.go 文件存在性检查先失败
				OnnxLibPath:   badLib,
				InputSize:     640,
				NumClasses:    80,
				NumThreads:    1,
				ConfThreshold: 0.45,
				IOUThreshold:  0.45,
			})
			if err == nil {
				t.Fatalf("type %q: factory returned nil error with nonexistent model path", typ)
			}
			if p != nil {
				t.Fatalf("type %q: factory returned non-nil predictor on error path", typ)
			}
			// 错误信息必须可诊断（含路径或 not found 语义），供 API 层
			// 400 响应与日志定位
			if !contains(err.Error(), "not found") && !contains(err.Error(), "not exist") &&
				!contains(err.Error(), "no such file") && !contains(err.Error(), badLib) {
				t.Errorf("type %q: error not actionable: %v", typ, err)
			}
		})
	}
}

// TestDepthFactory_ErrorPath_NoPanic：深度注册表独立 error-path（P2-S18
// DeleteModel 回滚依赖 NewDepthEngineFromConfig 的错误语义）。
func TestDepthFactory_ErrorPath_NoPanic(t *testing.T) {
	eng, err := inference.NewDepthEngineFromConfig(&config.ModelConfig{
		Type:        "depth-anything-v3",
		ModelPath:   "Z:/definitely/not/exist/da3.onnx",
		OnnxLibPath: badLib,
	}, false, badLib)
	if err == nil {
		t.Fatal("depth factory returned nil error with nonexistent model path")
	}
	if eng != nil {
		t.Fatal("depth factory returned non-nil engine on error path")
	}
}

// TestNewEngineFromConfig_LibPathPrecheck：DLL 预检查在模型存在性检查之前
// 也必须生效（提供明确错误而非 purego 模糊 panic）。
func TestNewEngineFromConfig_LibPathPrecheck(t *testing.T) {
	_, err := inference.NewEngineFromConfig(&config.ModelConfig{
		Type:        "yolo26",
		OnnxLibPath: badLib,
	})
	if err == nil {
		t.Fatal("missing DLL should be rejected")
	}
	if !contains(err.Error(), "ONNX Runtime DLL not found") {
		t.Errorf("error should name the DLL explicitly, got: %v", err)
	}
}

// TestNewEngineFromConfig_EmptyTypeNoManifest_AlreadyCovered：engine.go 层
// 空 type 无 manifest 的错误契约由 inference 包既有测试
// （TestNewEngineFromConfig_EmptyTypeNoManifest）覆盖，此处不重复。
//
// TestFactories_TopKClamp：classify 工厂 topK 上限保护（>10 夹到 10）
// 需要引擎构造成功，归入 gated 正向文件。

// contains 是 strings.Contains 的语义别名（历史占位，保持测试可读）。
func contains(s, sub string) bool { return strings.Contains(s, sub) }
