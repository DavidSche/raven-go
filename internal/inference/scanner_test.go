package inference

import (
	"os"
	"path/filepath"
	"testing"
)

// ──────────────────────────────────────────────────────────────────────────
// isWellKnownModelKey
// ──────────────────────────────────────────────────────────────────────────

func TestIsWellKnownModelKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		key  string
		want bool
	}{
		{"default", true},
		{"pose", true},
		{"seg", true},
		{"vehicle", true},
		{"da3-small", true},
		{"sam3", false},
		{"unknown", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got := isWellKnownModelKey(tt.key)
			if got != tt.want {
				t.Errorf("isWellKnownModelKey(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// containsAny
// ──────────────────────────────────────────────────────────────────────────

func TestContainsAny(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		s       string
		substrs []string
		want    bool
	}{
		{"single match", "hello-world", []string{"hello"}, true},
		{"multiple match first", "yolo26n-seg.onnx", []string{"yolo26", "seg"}, true},
		{"multiple match second", "yolo26n-seg.onnx", []string{"yolov11", "seg", "pose"}, true},
		{"no match", "hello", []string{"world", "foo"}, false},
		{"empty substrs", "hello", nil, false},
		{"empty string", "", []string{"hello"}, false},
		{"case sensitive", "Hello", []string{"hello"}, false},
		{"substring in middle", "prefix-yolo26-suffix", []string{"yolo26"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := containsAny(tt.s, tt.substrs...)
			if got != tt.want {
				t.Errorf("containsAny(%q, %v) = %v, want %v", tt.s, tt.substrs, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// inferTypeFromName
// ──────────────────────────────────────────────────────────────────────────

func TestInferTypeFromName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want string
	}{
		// YOLO26 variants
		{"yolo26n.onnx", "yolo26"},
		{"yolo26n-pose.onnx", "yolo26-pose"},
		{"yolo26n-seg.onnx", "yolo26-seg"},
		{"yolo26n-obb.onnx", "yolo26-obb"},
		{"yolo26n-cls.onnx", "yolo26-cls"},
		{"YOLO26N-SEG.ONNX", "yolo26-seg"}, // case insensitive
		{"yolov26n-pose.onnx", "yolo26-pose"},
		// YOLOv11 variants
		{"yolov11n.onnx", "yolov11"},
		{"yolov11n-pose.onnx", "yolov11-pose"},
		{"yolov11n-seg.onnx", "yolov11-seg"},
		{"YOLOv11N-SEG.onnx", "yolov11-seg"},
		// YOLO11 variants（官方导出文件名不带 v，如 yolo11s.onnx）
		{"yolo11s.onnx", "yolov11"},
		{"yolo11n.onnx", "yolov11"},
		{"yolo11s-pose.onnx", "yolov11-pose"},
		{"yolo11n-seg.onnx", "yolov11-seg"},
		{"yolo11l-seg.onnx", "yolov11-seg"},
		{"yolo11m-obb.onnx", "yolov11-obb"},
		{"yolo11n-obb.onnx", "yolov11-obb"},
		{"yolo11s-cls.onnx", "yolov11-cls"},
		{"yolo11x-cls.onnx", "yolov11-cls"},
		// RF-DETR variants
		{"rf-detr-small.onnx", "rf-detr"},
		{"rf-detr-seg.onnx", "rf-detr-seg"},
		{"rfdetr-keypoint-preview.onnx", "rf-detr-kp"}, // 无连字符 + keypoint
		{"rfdetr-kp.onnx", "rf-detr-kp"},
		// LTDETR variants
		{"ltdetr.onnx", "ltdetr"},
		{"ltdetr-vitt.onnx", "ltdetr-vitt"},
		{"ltdetr-vittplus.onnx", "ltdetr-vittplus"},
		{"ltdetr-vits.onnx", "ltdetr-vits"},
		// EdgeCrafter variants
		{"edgecrafter.onnx", "edgecrafter"},
		{"ec-pose.onnx", "edgecrafter-pose"},
		{"ec-seg.onnx", "edgecrafter-seg"},
		{"edgecrafter-pose.onnx", "edgecrafter-pose"},
		{"edgecrafter-seg.onnx", "edgecrafter-seg"},
		// D-FINE variants
		{"dfine_n_coco.onnx", "dfine"},
		{"d-fine-seg.onnx", "dfine-seg"},
		{"dfine-seg.onnx", "dfine-seg"},
		// GroundingDINO
		{"groundingdino.onnx", "groundingdino"},
		{"grounding-dino.onnx", "groundingdino"},
		{"gdino.onnx", "groundingdino"},
		// Grounded-SAM-2
		{"grounded-sam2.onnx", "grounded-sam2"},
		{"grounded-sam-2.onnx", "grounded-sam2"},
		{"gsam2.onnx", "grounded-sam2"},
		{"groundedsam2.onnx", "grounded-sam2"}, // canonical form
		// SAM variants
		{"sam3.onnx", "sam3"},
		{"sam-3.onnx", "sam3"},
		{"efficientsam3.onnx", "efficientsam3"},
		{"efficient-sam3.onnx", "efficientsam3"},
		{"esam3.onnx", "efficientsam3"},
		{"sam2.onnx", "sam2"},
		{"sam-2.onnx", "sam2"},
		// Depth
		{"depth_anything_v3.onnx", "depth-anything-v3"},
		{"depth-anything-v3.onnx", "depth-anything-v3"},
		{"da3-small.onnx", "depth-anything-v3"},
		// Unknown fallback
		{"unknown-model.onnx", "yolo26"},
		{"random_file.onnx", "yolo26"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := inferTypeFromName(tt.name)
			if got != tt.want {
				t.Errorf("inferTypeFromName(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// inferTypeFromDir
// ──────────────────────────────────────────────────────────────────────────

func TestInferTypeFromDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		dir  string
		want string
	}{
		{"models/yolo26", "yolo26"},
		{"models/yolo26n-pose.onnx", "yolo26-pose"}, // path from file name
		{"models/sam3", "sam3"},
		{"models/dfine", "dfine"},
		{"models/ltdetr-vitt", "ltdetr-vitt"},
	}
	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			got := inferTypeFromDir(tt.dir)
			if got != tt.want {
				t.Errorf("inferTypeFromDir(%q) = %q, want %q", tt.dir, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// deriveRMPModelKey
// ──────────────────────────────────────────────────────────────────────────

func TestDeriveRMPModelKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		modelsDir string
		rmpDir    string
		want      string
	}{
		{"simple dir", "/models", "/models/sam3", "sam3"},
		{"nested dir", "/base", "/base/sub/sam3", "sam3"},
		{"spaces replaced", "/models", "/models/my model", "my_model"},
		{"same dir", "/models", "/models", "."}, // filepath.Base(".") = "."
		{"error path (non-relative)", "/models", "/other/path", "path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveRMPModelKey(tt.modelsDir, tt.rmpDir)
			if got != tt.want {
				t.Errorf("deriveRMPModelKey(%q, %q) = %q, want %q", tt.modelsDir, tt.rmpDir, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// deriveModelKey
// ──────────────────────────────────────────────────────────────────────────

func TestDeriveModelKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		modelsDir string
		filePath  string
		want      string
	}{
		// Well-known filenames
		{"yolo26n.onnx", "/models", "/models/yolo26n.onnx", "default"},
		{"yolo26n-pose.onnx", "/models", "/models/yolo26n-pose.onnx", "pose"},
		{"yolo26n-seg.onnx", "/models", "/models/yolo26n-seg.onnx", "seg"},
		{"yolov11n.onnx", "/models", "/models/yolov11n.onnx", "default"},
		{"custom filename", "/models", "/models/my-custom.onnx", "my-custom"},
		{"parentheses replaced", "/models", "/models/model(v2).onnx", "model_v2_"},
		{"spaces replaced", "/models", "/models/my model.onnx", "my_model"},
		{"with subdir", "/models", "/models/subdir/custom.onnx", "custom"},
		// Non-relative error path
		{"non-relative", "/models", "/other/path/model.onnx", "model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := deriveModelKey(tt.modelsDir, tt.filePath)
			if got != tt.want {
				t.Errorf("deriveModelKey(%q, %q) = %q, want %q", tt.modelsDir, tt.filePath, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// findPrimaryOnnxFile
// ──────────────────────────────────────────────────────────────────────────

func TestFindPrimaryOnnxFile_PrefersNonSim(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// Create a _sim file and a full-precision file
	if err := os.WriteFile(filepath.Join(dir, "model_sim.onnx"), []byte("sim"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model.onnx"), []byte("full"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	result := findPrimaryOnnxFile(dir)
	expected := filepath.Join(dir, "model.onnx")
	if result != expected {
		t.Errorf("expected %q (non-sim), got %q", expected, result)
	}
}

func TestFindPrimaryOnnxFile_FallbackToSim(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "model_sim.onnx"), []byte("sim"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	result := findPrimaryOnnxFile(dir)
	expected := filepath.Join(dir, "model_sim.onnx")
	if result != expected {
		t.Errorf("expected %q (only sim file), got %q", expected, result)
	}
}

func TestFindPrimaryOnnxFile_CaseInsensitive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "MODEL.ONNX"), []byte("data"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	result := findPrimaryOnnxFile(dir)
	expected := filepath.Join(dir, "MODEL.ONNX")
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

func TestFindPrimaryOnnxFile_EmptyDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	result := findPrimaryOnnxFile(dir)
	if result != "" {
		t.Errorf("expected empty string for empty dir, got %q", result)
	}
}

func TestFindPrimaryOnnxFile_NonExistentDir(t *testing.T) {
	t.Parallel()
	result := findPrimaryOnnxFile("/tmp/nonexistent-dir-12345")
	if result != "" {
		t.Errorf("expected empty string for non-existent dir, got %q", result)
	}
}

func TestFindPrimaryOnnxFile_IgnoresSubdirs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	subdir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subdir, 0755); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subdir, "model.onnx"), []byte("ignored"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.onnx"), []byte("main"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	result := findPrimaryOnnxFile(dir)
	expected := filepath.Join(dir, "main.onnx")
	if result != expected {
		t.Errorf("expected %q (ignoring subdir), got %q", expected, result)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// loadRMPManifest
// ──────────────────────────────────────────────────────────────────────────

func TestLoadRMPManifest_Success(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "sam3",
		"model_version": "2.0.0",
		"task": "segmentation",
		"runtime": "onnxruntime",
		"input_size": [1008]
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	mf, err := loadRMPManifest(dir)
	if err != nil {
		t.Fatalf("loadRMPManifest returned error: %v", err)
	}
	if mf.ModelType != "sam3" {
		t.Errorf("ModelType = %q, want %q", mf.ModelType, "sam3")
	}
	if mf.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", mf.Task, "segmentation")
	}
	if mf.FormatVersion != "1.0" {
		t.Errorf("FormatVersion = %q, want %q", mf.FormatVersion, "1.0")
	}
}

func TestLoadRMPManifest_FileNotFound(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := loadRMPManifest(dir)
	if err == nil {
		t.Fatal("expected error for missing manifest.json, got nil")
	}
}

func TestLoadRMPManifest_InvalidJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{invalid json}"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	_, err := loadRMPManifest(dir)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// inferModelConfigFromPath
// ──────────────────────────────────────────────────────────────────────────

func TestInferModelConfigFromPath_YOLO26Detect(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n.onnx")
	if cfg.Type != "yolo26" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26")
	}
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
	if cfg.NumClasses != 80 {
		t.Errorf("NumClasses = %d, want 80", cfg.NumClasses)
	}
	// InputSize=1280（yolo26 官方导出 imgsz=1280；静态输入模型由引擎自动适配）
	if cfg.InputSize != 1280 {
		t.Errorf("InputSize = %d, want 1280 (yolo26 export default)", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO26Vehicle(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n-vehicle.onnx")
	if cfg.Type != "yolo26" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26")
	}
	if cfg.NumClasses != 8 {
		t.Errorf("NumClasses = %d, want 8", cfg.NumClasses)
	}
	if cfg.ConfThreshold != 0.4 {
		t.Errorf("ConfThreshold = %f, want 0.4", cfg.ConfThreshold)
	}
}

func TestInferModelConfigFromPath_YOLO26Pose(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n-pose.onnx")
	if cfg.Type != "yolo26-pose" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26-pose")
	}
	if cfg.Task != "pose" {
		t.Errorf("Task = %q, want %q", cfg.Task, "pose")
	}
	if cfg.NumClasses != 1 {
		t.Errorf("NumClasses = %d, want 1", cfg.NumClasses)
	}
	if cfg.ConfThreshold != 0.45 {
		t.Errorf("ConfThreshold = %f, want 0.45 (engine DefaultPoseConfig)", cfg.ConfThreshold)
	}
	if cfg.InputSize != 1280 {
		t.Errorf("InputSize = %d, want 1280 (yolo26 export default)", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO26Seg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n-seg.onnx")
	if cfg.Type != "yolo26-seg" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26-seg")
	}
	if cfg.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", cfg.Task, "segmentation")
	}
	if !cfg.Segmentation {
		t.Errorf("expected Segmentation=true")
	}
	if cfg.InputSize != 1280 {
		t.Errorf("InputSize = %d, want 1280 (yolo26 export default)", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO26OBB(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n-obb.onnx")
	if cfg.Type != "yolo26-obb" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26-obb")
	}
	if cfg.Task != "obb" {
		t.Errorf("Task = %q, want %q", cfg.Task, "obb")
	}
	// NumClasses=0（使用引擎默认，防越界 panic）
	if cfg.NumClasses != 0 {
		t.Errorf("NumClasses = %d, want 0 (engine default for OBB)", cfg.NumClasses)
	}
	// InputSize=1280（yolo26-obb 官方导出 imgsz=1280；静态输入模型由引擎自动适配）
	if cfg.InputSize != 1280 {
		t.Errorf("InputSize = %d, want 1280 (yolo26 OBB export default)", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO26Cls(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo26n-cls.onnx")
	if cfg.Type != "yolo26-cls" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26-cls")
	}
	if cfg.Task != "classify" {
		t.Errorf("Task = %q, want %q", cfg.Task, "classify")
	}
	if cfg.NumClasses != 1000 {
		t.Errorf("NumClasses = %d, want 1000", cfg.NumClasses)
	}
}

func TestInferModelConfigFromPath_YOLOv11(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolov11n.onnx")
	if cfg.Type != "yolov11" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11")
	}
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
}

func TestInferModelConfigFromPath_YOLOv11Pose(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolov11n-pose.onnx")
	if cfg.Type != "yolov11-pose" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-pose")
	}
	if cfg.Task != "pose" {
		t.Errorf("Task = %q, want %q", cfg.Task, "pose")
	}
	if cfg.NumClasses != 1 {
		t.Errorf("NumClasses = %d, want 1", cfg.NumClasses)
	}
	if cfg.ConfThreshold != 0.45 {
		t.Errorf("ConfThreshold = %f, want 0.45 (engine DefaultPoseConfig)", cfg.ConfThreshold)
	}
}

func TestInferModelConfigFromPath_YOLOv11Seg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolov11n-seg.onnx")
	if cfg.Type != "yolov11-seg" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-seg")
	}
}

func TestInferModelConfigFromPath_YOLO11Detect(t *testing.T) {
	t.Parallel()
	// 回归：yolo11s.onnx 官方文件名不带 v，必须解析为 yolov11 而非 yolo26
	cfg := inferModelConfigFromPath("/models/yolo11/yolo11s.onnx")
	if cfg.Type != "yolov11" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11")
	}
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
	if cfg.InputSize != 640 {
		t.Errorf("InputSize = %d, want 640", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO11Pose(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo11/yolo11s-pose.onnx")
	if cfg.Type != "yolov11-pose" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-pose")
	}
	if cfg.Task != "pose" {
		t.Errorf("Task = %q, want %q", cfg.Task, "pose")
	}
	if cfg.NumClasses != 1 {
		t.Errorf("NumClasses = %d, want 1", cfg.NumClasses)
	}
}

func TestInferModelConfigFromPath_YOLO11Seg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo11/yolo11s-seg.onnx")
	if cfg.Type != "yolov11-seg" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-seg")
	}
	if cfg.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", cfg.Task, "segmentation")
	}
}

func TestInferModelConfigFromPath_RFDETR(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/rf-detr-small.onnx")
	if cfg.Type != "rf-detr" {
		t.Errorf("Type = %q, want %q", cfg.Type, "rf-detr")
	}
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
}

func TestInferModelConfigFromPath_YOLO11OBB(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo11/yolo11n-obb.onnx")
	if cfg.Type != "yolov11-obb" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-obb")
	}
	if cfg.Task != "obb" {
		t.Errorf("Task = %q, want %q", cfg.Task, "obb")
	}
	// NumClasses=0（使用引擎默认，防越界 panic）
	if cfg.NumClasses != 0 {
		t.Errorf("NumClasses = %d, want 0 (engine default for OBB)", cfg.NumClasses)
	}
	// InputSize=1024（Ultralytics yolo*-obb 默认导出尺寸）
	if cfg.InputSize != 1024 {
		t.Errorf("InputSize = %d, want 1024 (OBB export default)", cfg.InputSize)
	}
}

func TestInferModelConfigFromPath_YOLO11Cls(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/yolo11/yolo11n-cls.onnx")
	if cfg.Type != "yolov11-cls" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolov11-cls")
	}
	if cfg.Task != "classify" {
		t.Errorf("Task = %q, want %q", cfg.Task, "classify")
	}
	if cfg.NumClasses != 1000 {
		t.Errorf("NumClasses = %d, want 1000", cfg.NumClasses)
	}
}

func TestInferModelConfigFromPath_RFDETRKeypoint(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/rfdetr/rfdetr-keypoint-preview.onnx")
	if cfg.Type != "rf-detr-kp" {
		t.Errorf("Type = %q, want %q", cfg.Type, "rf-detr-kp")
	}
	if cfg.Task != "pose" {
		t.Errorf("Task = %q, want %q", cfg.Task, "pose")
	}
	if cfg.NumClasses != 90 {
		t.Errorf("NumClasses = %d, want 90 (engine DefaultKPConfig)", cfg.NumClasses)
	}
}

func TestInferModelConfigFromPath_RFDETRSeg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/rf-detr-seg.onnx")
	if cfg.Type != "rf-detr-seg" {
		t.Errorf("Type = %q, want %q", cfg.Type, "rf-detr-seg")
	}
}

func TestInferModelConfigFromPath_DFINE(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/dfine_n_coco.onnx")
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
}

func TestInferModelConfigFromPath_DFINESeg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/dfine-seg.onnx")
	// D-FINE handler always sets Task="detect", Description distinguishes seg variant
	if !containsAny(cfg.Description, "segmentation") {
		t.Errorf("Description should mention segmentation, got %q", cfg.Description)
	}
}

func TestInferModelConfigFromPath_LTDETR(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/ltdetr.onnx")
	if cfg.Type != "ltdetr" {
		t.Errorf("Type = %q, want %q", cfg.Type, "ltdetr")
	}
}

func TestInferModelConfigFromPath_EdgeCrafter(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/edgecrafter.onnx")
	if cfg.Type != "edgecrafter" {
		t.Errorf("Type = %q, want %q", cfg.Type, "edgecrafter")
	}
}

func TestInferModelConfigFromPath_EdgeCrafterSeg(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/edgecrafter-seg.onnx")
	if cfg.Type != "edgecrafter-seg" {
		t.Errorf("Type = %q, want %q", cfg.Type, "edgecrafter-seg")
	}
}

func TestInferModelConfigFromPath_EdgeCrafterPose(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/edgecrafter-pose.onnx")
	if cfg.Type != "edgecrafter-pose" {
		t.Errorf("Type = %q, want %q", cfg.Type, "edgecrafter-pose")
	}
}

func TestInferModelConfigFromPath_GroundingDINO(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/groundingdino.onnx")
	if cfg.Task != "detect" {
		t.Errorf("Task = %q, want %q", cfg.Task, "detect")
	}
	if cfg.ConfThreshold != 0.35 {
		t.Errorf("ConfThreshold = %f, want 0.35", cfg.ConfThreshold)
	}
	if cfg.InputSize != 800 {
		t.Errorf("InputSize = %d, want 800", cfg.InputSize)
	}
	if cfg.MaxTextLen != 256 {
		t.Errorf("MaxTextLen = %d, want 256", cfg.MaxTextLen)
	}
}

func TestInferModelConfigFromPath_GroundedSAM2(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/groundedsam2.onnx")
	if cfg.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", cfg.Task, "segmentation")
	}
}

func TestInferModelConfigFromPath_DepthAnything(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/depth_anything_v3_small.onnx")
	if cfg.Task != "depth" {
		t.Errorf("Task = %q, want %q", cfg.Task, "depth")
	}
	if cfg.InputSize != 518 {
		t.Errorf("InputSize = %d, want 518", cfg.InputSize)
	}
	if cfg.NumClasses != 0 {
		t.Errorf("NumClasses = %d, want 0", cfg.NumClasses)
	}
	if cfg.ConfThreshold != 0 {
		t.Errorf("ConfThreshold = %f, want 0", cfg.ConfThreshold)
	}
	if cfg.IOUThreshold != 0 {
		t.Errorf("IOUThreshold = %f, want 0", cfg.IOUThreshold)
	}
}

func TestInferModelConfigFromPath_DepthAnythingLarge(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/depth-anything-v3-large.onnx")
	if !containsAny(cfg.Description, "Large") {
		t.Errorf("Description should mention Large, got %q", cfg.Description)
	}
}

func TestInferModelConfigFromPath_DefaultFallback(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/unknown_model.onnx")
	if cfg.Type != "yolo26" {
		t.Errorf("Type = %q, want %q (fallback)", cfg.Type, "yolo26")
	}
}

func TestInferModelConfigFromPath_DirFallback(t *testing.T) {
	t.Parallel()
	cfg := inferModelConfigFromPath("/models/dfine/dfine_model_v2.onnx")
	// From dir "dfine" → inferTypeFromDir returns "dfine"
	if cfg.Type != "dfine" {
		t.Errorf("Type = %q, want %q (inferred from dir)", cfg.Type, "dfine")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// inferModelConfigFromRMPDir
// ──────────────────────────────────────────────────────────────────────────

func TestInferModelConfigFromRMPDir_WithManifest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "sam3",
		"model_version": "2.0.0",
		"task": "segmentation",
		"runtime": "onnxruntime",
		"input_size": [1008],
		"params": {
			"num_classes": 0
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.Type != "sam3" {
		t.Errorf("Type = %q, want %q", cfg.Type, "sam3")
	}
	if cfg.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", cfg.Task, "segmentation")
	}
	if cfg.InputSize != 1008 {
		t.Errorf("InputSize = %d, want 1008", cfg.InputSize)
	}
	if cfg.NumClasses != 0 {
		t.Errorf("NumClasses = %d, want 0", cfg.NumClasses)
	}
}

func TestInferModelConfigFromRMPDir_ManifestMaskThreshold(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "yolo26-seg",
		"model_version": "1.0.0",
		"task": "segmentation",
		"runtime": "onnxruntime",
		"input_size": [1280],
		"params": {
			"conf_threshold": 0.45,
			"iou_threshold": 0.45,
			"mask_threshold": 0.62
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.MaskThreshold != 0.62 {
		t.Errorf("MaskThreshold = %v, want 0.62 from manifest params", cfg.MaskThreshold)
	}
}

func TestInferModelConfigFromRMPDir_NoManifest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// No manifest.json in dir → falls back to directory name inference
	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.Type == "" {
		t.Error("expected non-empty Type from fallback inference")
	}
}

func TestInferModelConfigFromRMPDir_GroundingDINO(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "groundingdino",
		"model_version": "1.0.0",
		"runtime": "onnxruntime",
		"input_size": [800]
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.ConfThreshold != 0.35 {
		t.Errorf("ConfThreshold = %f, want 0.35", cfg.ConfThreshold)
	}
	if cfg.InputSize != 800 {
		t.Errorf("InputSize = %d, want 800", cfg.InputSize)
	}
	if cfg.MaxTextLen != 256 {
		t.Errorf("MaxTextLen = %d, want 256", cfg.MaxTextLen)
	}
}

func TestInferModelConfigFromRMPDir_DepthModel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "depth-anything-v3",
		"model_version": "1.0.0",
		"task": "depth",
		"runtime": "onnxruntime",
		"input_size": [518]
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	// Create an ONNX file so findPrimaryOnnxFile returns a specific path for ModelPath
	if err := os.WriteFile(filepath.Join(dir, "model.onnx"), []byte("fake-onnx"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.Task != "depth" {
		t.Errorf("Task = %q, want %q", cfg.Task, "depth")
	}
	if cfg.ModelPath != filepath.Join(dir, "model.onnx") {
		t.Errorf("ModelPath = %q, want %q", cfg.ModelPath, filepath.Join(dir, "model.onnx"))
	}
}

func TestInferModelConfigFromRMPDir_ParamsOverride(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	manifestContent := `{
		"format_version": "1.0",
		"model_type": "yolo26",
		"model_version": "2.0.0",
		"runtime": "onnxruntime",
		"params": {
			"conf_threshold": 0.3,
			"iou_threshold": 0.6,
			"num_classes": 10,
			"max_text_len": 128
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg := inferModelConfigFromRMPDir(dir)
	if cfg.ConfThreshold != 0.3 {
		t.Errorf("ConfThreshold = %f, want 0.3", cfg.ConfThreshold)
	}
	if cfg.IOUThreshold != 0.6 {
		t.Errorf("IOUThreshold = %f, want 0.6", cfg.IOUThreshold)
	}
	if cfg.NumClasses != 10 {
		t.Errorf("NumClasses = %d, want 10", cfg.NumClasses)
	}
	if cfg.MaxTextLen != 128 {
		t.Errorf("MaxTextLen = %d, want 128", cfg.MaxTextLen)
	}
}
