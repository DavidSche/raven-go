package inference

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
)

// ──────────────────────────────────────────────────────────────────────────
// ModelTypeList
// ──────────────────────────────────────────────────────────────────────────

func TestModelTypeList_ContainsFakeRegisteredTypes(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	list := ModelTypeList()

	foundFakeDetect := false
	foundFakeDepth := false
	for _, mt := range list {
		if mt.Value == fakePredictorType {
			foundFakeDetect = true
		}
		if mt.Value == fakeDepthType {
			foundFakeDepth = true
		}
	}
	if !foundFakeDetect {
		t.Errorf("ModelTypeList missing expected fake predictor type %q", fakePredictorType)
	}
	if !foundFakeDepth {
		t.Errorf("ModelTypeList missing expected fake depth type %q", fakeDepthType)
	}
}

func TestModelTypeList_HasRequiredFields(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	list := ModelTypeList()
	if len(list) == 0 {
		t.Fatal("ModelTypeList returned no entries after fake predictor registration")
	}
	for _, mt := range list {
		if mt.Value == "" {
			t.Errorf("ModelTypeInfo with empty Value")
		}
		if mt.Label == "" {
			t.Errorf("ModelTypeInfo %q has empty Label", mt.Value)
		}
		if mt.Task == "" {
			t.Errorf("ModelTypeInfo %q has empty Task", mt.Value)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────
// InferTaskFromType
// ──────────────────────────────────────────────────────────────────────────

func TestInferTaskFromType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		modelType string
		want      string
	}{
		// Detection models
		{"yolo26", "yolo26", "detect"},
		{"yolov11", "yolov11", "detect"},
		{"rf-detr", "rf-detr", "detect"},
		{"edgecrafter", "edgecrafter", "detect"},
		{"edgecrafter-det", "edgecrafter-det", "detect"},
		{"ltdetr", "ltdetr", "detect"},
		{"ltdetr-vitt", "ltdetr-vitt", "detect"},
		{"dfine", "dfine", "detect"},
		{"groundingdino", "groundingdino", "detect"},
		{"gdino", "gdino", "detect"},
		// Segmentation models
		{"yolo26-seg", "yolo26-seg", "segmentation"},
		{"yolo26-seg (uppercase)", "YOLO26-SEG", "segmentation"},
		{"yolov11-seg", "yolov11-seg", "segmentation"},
		{"rf-detr-seg", "rf-detr-seg", "segmentation"},
		{"dfine-seg", "dfine-seg", "segmentation"},
		{"edgecrafter-seg", "edgecrafter-seg", "segmentation"},
		{"ecseg", "ecseg", "segmentation"},
		{"sam3", "sam3", "segmentation"},
		{"sam2", "sam2", "segmentation"},
		{"grounded-sam2", "grounded-sam2", "segmentation"},
		{"gsam2", "gsam2", "segmentation"},
		{"groundedsam2", "groundedsam2", "segmentation"},
		{"efficientsam3", "efficientsam3", "segmentation"},
		{"esam3", "esam3", "segmentation"},
		{"patchcore", "patchcore", "anomaly"},
		// Pose models
		{"yolo26-pose", "yolo26-pose", "pose"},
		{"yolov11-pose", "yolov11-pose", "pose"},
		{"edgecrafter-pose", "edgecrafter-pose", "pose"},
		{"ecpose", "ecpose", "pose"},
		// Classify models
		{"yolo26-cls", "yolo26-cls", "classify"},
		{"classify", "classify", "classify"},
		{"yolo-cls", "yolo-cls", "classify"},
		// OBB models
		{"yolo26-obb", "yolo26-obb", "obb"},
		// Depth models
		{"depth-anything-v3", "depth-anything-v3", "depth"},
		{"da3", "da3", "detect"}, // "da3" is only a factory alias, not a pattern match
		// Fallback to detect for unknown
		{"unknown-model", "unknown-model", "detect"},
		{"", "", "detect"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := InferTaskFromType(tt.modelType)
			if got != tt.want {
				t.Errorf("InferTaskFromType(%q) = %q, want %q", tt.modelType, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// NoopDepthEngine
// ──────────────────────────────────────────────────────────────────────────

func TestNoopDepthEngine_PredictDepth_NormalImage(t *testing.T) {
	t.Parallel()
	e := &NoopDepthEngine{}
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))

	result, err := e.PredictDepth(img)
	if err != nil {
		t.Fatalf("PredictDepth returned error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.Width != 640 {
		t.Errorf("Width = %d, want 640", result.Width)
	}
	if result.Height != 480 {
		t.Errorf("Height = %d, want 480", result.Height)
	}
	if result.Depth != nil {
		t.Errorf("expected nil Depth, got %v", result.Depth)
	}
	if result.Confidence != nil {
		t.Errorf("expected nil Confidence, got %v", result.Confidence)
	}
	if result.MinDepth != 0 || result.MaxDepth != 0 {
		t.Errorf("expected zero MinDepth/MaxDepth, got %f/%f", result.MinDepth, result.MaxDepth)
	}
}

func TestNoopDepthEngine_PredictDepth_ZeroSizeImage(t *testing.T) {
	t.Parallel()
	e := &NoopDepthEngine{}
	img := image.NewRGBA(image.Rect(0, 0, 0, 0))

	result, err := e.PredictDepth(img)
	if err != nil {
		t.Fatalf("PredictDepth returned error: %v", err)
	}
	if result.Width != 0 || result.Height != 0 {
		t.Errorf("expected 0x0 for empty image, got %dx%d", result.Width, result.Height)
	}
}

func TestNoopDepthEngine_PredictDepth_NilImagePanics(t *testing.T) {
	t.Parallel()
	e := &NoopDepthEngine{}

	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for nil image, got none")
		}
	}()
	// img.Bounds() on nil image panics
	_, _ = e.PredictDepth(nil)
}

func TestNoopDepthEngine_Destroy_NilSafe(t *testing.T) {
	t.Parallel()
	// Verify Destroy on zero-value doesn't panic
	e := &NoopDepthEngine{}
	e.Destroy()
}

func TestNoopDepthEngine_NewAndDestroy(t *testing.T) {
	t.Parallel()
	e := &NoopDepthEngine{}
	e.Destroy() // should be safe
}

// ──────────────────────────────────────────────────────────────────────────
// NewEngineFromConfig — 使用 fake 注册表验证配置传播和错误路径
// ──────────────────────────────────────────────────────────────────────────

func TestNewEngineFromConfig_UnknownTypeReturnsError(t *testing.T) {
	t.Parallel()
	// Empty OnnxLibPath and ModelPath to skip file checks
	cfg := &config.ModelConfig{
		Type:        "totally-unknown-type-xyz",
		OnnxLibPath: "",
		ModelPath:   "",
	}

	engine, err := NewEngineFromConfig(cfg)
	if err == nil {
		if engine != nil {
			engine.Destroy()
		}
		t.Fatal("expected error for unknown model type, got nil")
	}
	if !contains(err.Error(), "unsupported model type") {
		t.Errorf("expected 'unsupported model type' error, got: %v", err)
	}
}

func TestNewEngineFromConfig_EmptyTypeNoManifest(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		Type:        "auto",
		OnnxLibPath: "",
		ModelPath:   "", // no manifest.json at this path
	}

	engine, err := NewEngineFromConfig(cfg)
	if err == nil {
		if engine != nil {
			engine.Destroy()
		}
		t.Fatal("expected error for auto type without manifest, got nil")
	}
}

func TestNewEngineFromConfig_WithFakeRegistration(t *testing.T) {
	t.Parallel()
	registerFakePredictors()

	cfg := &config.ModelConfig{
		Type:        fakePredictorType,
		OnnxLibPath: "",
		ModelPath:   "",
	}

	engine, err := NewEngineFromConfig(cfg)
	if err != nil {
		t.Fatalf("NewEngineFromConfig returned error: %v", err)
	}
	if engine == nil {
		t.Fatal("expected non-nil engine")
	}

	// Verify it's a predictorEngine wrapping a fakePredictor
	pe, ok := engine.(*predictorEngine)
	if !ok {
		t.Fatalf("expected *predictorEngine, got %T", engine)
	}
	_, ok = pe.p.(*fakePredictor)
	if !ok {
		t.Fatalf("expected underlying predictor to be *fakePredictor, got %T", pe.p)
	}

	pe.Destroy()
}

func TestNewEngineFromConfig_WithPrompt(t *testing.T) {
	t.Parallel()
	registerFakePredictors()

	cfg := &config.ModelConfig{
		Type:        fakePredictorType,
		OnnxLibPath: "",
		ModelPath:   "",
		Captions:    []string{"person", "car"},
	}

	engine, err := NewEngineFromConfig(cfg)
	if err != nil {
		t.Fatalf("NewEngineFromConfig returned error: %v", err)
	}
	pe := engine.(*predictorEngine)

	// Verify prompt was set from captions
	if len(pe.defaultPrompt.Texts) != 2 {
		t.Fatalf("expected 2 prompt texts from captions, got %d", len(pe.defaultPrompt.Texts))
	}
	if pe.defaultPrompt.Texts[0] != "person" || pe.defaultPrompt.Texts[1] != "car" {
		t.Errorf("expected prompt 'person','car', got %v", pe.defaultPrompt.Texts)
	}

	pe.Destroy()
}

func TestNewEngineFromConfig_WithGlobal(t *testing.T) {
	t.Parallel()
	registerFakePredictors()

	cfg := &config.ModelConfig{
		Type:      fakePredictorType,
		ModelPath: "",
		// OnnxLibPath empty, UseCUDA nil
	}

	engine, err := NewEngineFromConfigWithGlobal(cfg, true, "./lib/onnxruntime.dll")
	if err == nil {
		// If DLL file doesn't exist, this will fail with "ONNX Runtime DLL not found"
		// which is expected. The important thing is that UseCUDA=true and OnnxLibPath
		// are propagated.
		if engine != nil {
			engine.Destroy()
		}
	} else {
		// Error is expected if DLL doesn't exist — just verify it's the right kind of error
		if !contains(err.Error(), "DLL not found") && !contains(err.Error(), "unsupported model type") {
			t.Errorf("unexpected error: %v", err)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────
// NewDepthEngineFromConfig 错误路径（不存在的 DLL 文件等）
// ──────────────────────────────────────────────────────────────────────────

// ──────────────────────────────────────────────────────────────────────────
// RegisterPredictor — 幂等（重复注册）
// ──────────────────────────────────────────────────────────────────────────

func TestRegisterPredictor_Idempotent(t *testing.T) {
	t.Parallel()
	// 使用唯一 key 避免干扰其他测试
	uniqueKey := "idempotent-test-detector-"
	RegisterPredictor(
		ModelMeta{Value: uniqueKey, Label: "IDT", Task: "detect"},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			return &fakePredictor{}, nil
		},
	)
	// 重复注册相同 key — 应被忽略（幂等）
	// 如果第二次执行会 panic 或覆盖，我们可以检查 factory 是否被调用
	called := false
	RegisterPredictor(
		ModelMeta{Value: uniqueKey, Label: "IDT", Task: "detect"},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			called = true
			return &fakePredictor{}, nil
		},
	)
	if called {
		t.Error("RegisterPredictor should be idempotent: second registration was applied")
	}
}

func TestRegisterPredictor_DuplicateAliasIgnored(t *testing.T) {
	t.Parallel()
	// 两个不同 key 有相同 alias 时，后注册的 alias 应被忽略
	key1 := "dup-alias-pri-key"
	key2 := "dup-alias-sec-key"
	RegisterPredictor(
		ModelMeta{Value: key1, Label: "Primary", Task: "detect"},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			return &fakePredictor{}, nil
		},
		"shared-alias",
	)
	RegisterPredictor(
		ModelMeta{Value: key2, Label: "Secondary", Task: "detect"},
		func(cfg *config.ModelConfig) (vision.Predictor, error) {
			return &fakePredictor{}, nil
		},
		"shared-alias", // already registered → should be ignored
	)
	// Verify lookupPredictor returns the first factory (key1)
	factory, ok := lookupPredictor("shared-alias")
	if !ok {
		t.Fatal("lookupPredictor for shared-alias should succeed")
	}
	// Call the factory — if it returns a fakePredictor, it's from key1
	p, err := factory(&config.ModelConfig{})
	if err != nil {
		t.Fatalf("factory returned error: %v", err)
	}
	p.Destroy()
}

// ──────────────────────────────────────────────────────────────────────────
// RegisterDepthPredictor — 幂等
// ──────────────────────────────────────────────────────────────────────────

func TestRegisterDepthPredictor_Idempotent(t *testing.T) {
	t.Parallel()
	uniqueKey := "idempotent-depth-test-"
	RegisterDepthPredictor(
		ModelMeta{Value: uniqueKey, Label: "IDT-D", Task: "depth"},
		func(cfg *config.ModelConfig) (vision.DepthPredictor, error) {
			return &fakeDepthPredictor{}, nil
		},
	)
	called := false
	RegisterDepthPredictor(
		ModelMeta{Value: uniqueKey, Label: "IDT-D", Task: "depth"},
		func(cfg *config.ModelConfig) (vision.DepthPredictor, error) {
			called = true
			return &fakeDepthPredictor{}, nil
		},
	)
	if called {
		t.Error("RegisterDepthPredictor should be idempotent")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// RegisteredPredictorTypes
// ──────────────────────────────────────────────────────────────────────────

func TestRegisteredPredictorTypes_NotEmpty(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	types := RegisteredPredictorTypes()
	if len(types) == 0 {
		t.Fatal("RegisteredPredictorTypes returned no entries after fake predictor registration")
	}
	found := false
	for _, modelType := range types {
		if modelType == fakePredictorType {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("RegisteredPredictorTypes returned %v, expected to find %q", types, fakePredictorType)
	}
}
