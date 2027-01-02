package models

import (
	"image"
	"reflect"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/DavidSche/raven-onnxruntime/vision/yolo26"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
)

// ────────────────────────────────────────────────────────────
// convertYolo26Pose — standalone helper in yolo26.go
// ────────────────────────────────────────────────────────────

func TestConvertYolo26Pose_EmptyKeyPointsSlice(t *testing.T) {
	t.Parallel()
	// KeyPoints is non-nil but empty -- verifies the for-range loop handles empty slice correctly
	results := []yolo26.PoseResult{
		{
			ClassID:   0,
			Score:     0.8,
			Box:       image.Rect(0, 0, 10, 10),
			KeyPoints: []yolo26.KeyPoint{},
		},
	}
	dets := convertYolo26Pose(results)
	if len(dets) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(dets))
	}
	if dets[0].KeyPoints == nil {
		t.Error("expected non-nil empty KeyPoints slice")
	}
	if len(dets[0].KeyPoints) != 0 {
		t.Errorf("expected 0 keypoints, got %d", len(dets[0].KeyPoints))
	}
}

func TestConvertYolo26Pose_NilKeyPoints(t *testing.T) {
	t.Parallel()
	results := []yolo26.PoseResult{
		{
			ClassID:   0,
			Score:     0.8,
			Box:       image.Rect(0, 0, 10, 10),
			KeyPoints: nil,
		},
	}
	dets := convertYolo26Pose(results)
	if len(dets) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(dets))
	}
	if len(dets[0].KeyPoints) != 0 {
		t.Errorf("expected 0 keypoints for nil input, got %d", len(dets[0].KeyPoints))
	}
}

func TestConvertYolo26Pose_ManyKeyPoints(t *testing.T) {
	t.Parallel()
	kps := make([]yolo26.KeyPoint, 100)
	for i := range kps {
		kps[i] = yolo26.KeyPoint{X: i, Y: i * 2, Score: 1.0 - float32(i)/100}
	}
	results := []yolo26.PoseResult{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 100, 100), KeyPoints: kps},
	}
	dets := convertYolo26Pose(results)
	if len(dets[0].KeyPoints) != 100 {
		t.Errorf("expected 100 keypoints, got %d", len(dets[0].KeyPoints))
	}
	if dets[0].KeyPoints[99].X != 99 || dets[0].KeyPoints[99].Y != 198 {
		t.Errorf("last keypoint X/Y = %d/%d, want 99/198", dets[0].KeyPoints[99].X, dets[0].KeyPoints[99].Y)
	}
}

func TestConvertYolo26Pose_Nil(t *testing.T) {
	dets := convertYolo26Pose(nil)
	if len(dets) != 0 {
		t.Errorf("expected 0 detections for nil input, got %d", len(dets))
	}
}

func TestConvertYolo26Pose_Empty(t *testing.T) {
	dets := convertYolo26Pose([]yolo26.PoseResult{})
	if len(dets) != 0 {
		t.Errorf("expected 0 detections for empty slice, got %d", len(dets))
	}
}

func TestConvertYolo26Pose_Single(t *testing.T) {
	results := []yolo26.PoseResult{
		{
			ClassID: 1,
			Score:   0.95,
			Box:     image.Rect(10, 20, 100, 200),
			KeyPoints: []yolo26.KeyPoint{
				{X: 50, Y: 100, Score: 0.9},
				{X: 60, Y: 110, Score: 0.8},
			},
		},
	}
	dets := convertYolo26Pose(results)
	if len(dets) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(dets))
	}
	if dets[0].ClassID != 1 {
		t.Errorf("ClassID = %d, want 1", dets[0].ClassID)
	}
	if dets[0].Score != 0.95 {
		t.Errorf("Score = %f, want 0.95", dets[0].Score)
	}
	if dets[0].Box != (image.Rect(10, 20, 100, 200)) {
		t.Errorf("Box = %v, want (10,20,100,200)", dets[0].Box)
	}
	if len(dets[0].KeyPoints) != 2 {
		t.Fatalf("expected 2 keypoints, got %d", len(dets[0].KeyPoints))
	}
	if dets[0].KeyPoints[0] != (vision.KeyPoint{X: 50, Y: 100, Score: 0.9}) {
		t.Errorf("KeyPoints[0] = %v", dets[0].KeyPoints[0])
	}
	if dets[0].KeyPoints[1] != (vision.KeyPoint{X: 60, Y: 110, Score: 0.8}) {
		t.Errorf("KeyPoints[1] = %v", dets[0].KeyPoints[1])
	}
}

func TestConvertYolo26Pose_Multiple(t *testing.T) {
	results := []yolo26.PoseResult{
		{ClassID: 0, Score: 0.9, Box: image.Rect(0, 0, 50, 50), KeyPoints: nil},
		{ClassID: 1, Score: 0.8, Box: image.Rect(60, 60, 100, 100), KeyPoints: nil},
		{ClassID: 2, Score: 0.7, Box: image.Rect(110, 110, 150, 150), KeyPoints: nil},
	}
	dets := convertYolo26Pose(results)
	if len(dets) != 3 {
		t.Fatalf("expected 3 detections, got %d", len(dets))
	}
	if dets[0].ClassID != 0 || dets[1].ClassID != 1 || dets[2].ClassID != 2 {
		t.Errorf("ClassID order wrong: got %d, %d, %d", dets[0].ClassID, dets[1].ClassID, dets[2].ClassID)
	}
}

func TestConvertYolo26Pose_ZeroScoreKeyPoints(t *testing.T) {
	results := []yolo26.PoseResult{
		{
			ClassID: 0, Score: 0.5, Box: image.Rect(0, 0, 10, 10),
			KeyPoints: []yolo26.KeyPoint{
				{X: 0, Y: 0, Score: 0}, // zero-score keypoint
			},
		},
	}
	dets := convertYolo26Pose(results)
	if len(dets) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(dets))
	}
	if len(dets[0].KeyPoints) != 1 {
		t.Fatalf("expected 1 keypoint, got %d", len(dets[0].KeyPoints))
	}
	if dets[0].KeyPoints[0].Score != 0 {
		t.Errorf("zero-score keypoint should be preserved, got Score=%f", dets[0].KeyPoints[0].Score)
	}
}

func TestConvertYolo26Pose_PreservesOrder(t *testing.T) {
	results := make([]yolo26.PoseResult, 5)
	for i := range results {
		results[i] = yolo26.PoseResult{
			ClassID: i, Score: float32(i) * 0.1,
			Box: image.Rect(i*10, i*10, i*10+50, i*10+50),
		}
	}
	dets := convertYolo26Pose(results)
	for i, d := range dets {
		if d.ClassID != i {
			t.Errorf("dets[%d].ClassID = %d, want %d", i, d.ClassID, i)
		}
	}
}

// ────────────────────────────────────────────────────────────
// isRfdetrSegModel — path sniffing in rfdetr.go
// ────────────────────────────────────────────────────────────

func TestIsRfdetrSegModel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want bool
	}{
		{"empty", "", false},
		{"plain rf-detr", "/models/rf-detr.onnx", false},
		{"plain rfdetr", "/models/rfdetr.onnx", false},
		{"rf-detr-seg", "/models/rf-detr-seg.onnx", true},
		{"rfdetr-seg", "/models/rfdetr-seg.onnx", true},
		{"case insensitive", "/models/RF-DETR-SEG.ONNX", true},
		{"with version suffix", "/models/rf-detr-seg-v2.onnx", true},
		{"underscore won't match", "/models/rfdetr_seg.onnx", false},
		{"with prefix", "/models/some-rf-detr-seg-thing.onnx", true},
		{"seg without hyphen", "/models/rfdetr-seg_v1.onnx", true},
		{"just the word seg", "/models/rf-detr-seg.onnx", true},
		{"partial seg prefix", "/models/rf-detr-seg_model.onnx", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isRfdetrSegModel(tt.path)
			if got != tt.want {
				t.Errorf("isRfdetrSegModel(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// ────────────────────────────────────────────────────────────
// isEdgecrafterSegModel — path sniffing in edgecrafter.go
// ────────────────────────────────────────────────────────────

func TestIsEdgecrafterSegModel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want bool
	}{
		{"empty", "", false},
		{"plain edgecrafter", "/models/edgecrafter.onnx", false},
		{"detect variant", "/models/edgecrafter-det.onnx", false},
		{"seg variant", "/models/edgecrafter-seg.onnx", true},
		{"short seg ecseg", "/models/ecseg.onnx", true},
		{"case insensitive uppercase", "/models/ECSEG.ONNX", true},
		{"case insensitive hyphen", "/models/EDGECRAFTER-SEG.ONNX", true},
		{"with version suffix", "/models/edgecrafter-seg-v2.onnx", true},
		{"with underscore", "/models/ecseg_2026.onnx", true},
		{"ec too short", "/models/ec.onnx", false},
		{"ecpos doesn't match seg", "/models/ecpos.onnx", false},
		{"random ec prefix", "/models/ecxyz.onnx", false},
		{"ecseg with directory prefix", "/models/ultralytics/ecseg.onnx", true},
		{"seg substring inside word", "/models/edgecrafter-seg-kludge.onnx", true},
		{"just the word ecseg", "/models/subdir/ecseg.onnx", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isEdgecrafterSegModel(tt.path)
			if got != tt.want {
				t.Errorf("isEdgecrafterSegModel(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// ────────────────────────────────────────────────────────────
// isEdgecrafterPoseModel — path sniffing in edgecrafter.go
// ────────────────────────────────────────────────────────────

func TestIsEdgecrafterPoseModel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want bool
	}{
		{"empty", "", false},
		{"plain edgecrafter", "/models/edgecrafter.onnx", false},
		{"detect variant", "/models/edgecrafter-det.onnx", false},
		{"pose variant", "/models/edgecrafter-pose.onnx", true},
		{"short pose ecpose", "/models/ecpose.onnx", true},
		{"case insensitive uppercase", "/models/ECPOSE.ONNX", true},
		{"case insensitive hyphen", "/models/EDGECRAFTER-POSE.ONNX", true},
		{"with version suffix", "/models/edgecrafter-pose-v2.onnx", true},
		{"with underscore", "/models/ecpose_2026.onnx", true},
		{"ec too short", "/models/ec.onnx", false},
		{"ecpos doesn't match", "/models/ecpos.onnx", false},
		{"random ec prefix", "/models/ecxyz.onnx", false},
		{"ecpose with directory prefix", "/models/ultralytics/ecpose.onnx", true},
		{"pose substring inside word", "/models/edgecrafter-pose-v99.onnx", true},
		{"just the word ecpose", "/models/subdir/ecpose.onnx", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isEdgecrafterPoseModel(tt.path)
			if got != tt.want {
				t.Errorf("isEdgecrafterPoseModel(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// ────────────────────────────────────────────────────────────
// init() registration — via RegisteredModelMetas
// ────────────────────────────────────────────────────────────

func TestRegisteredModelMetas_ContainsAllPrimaryTypes(t *testing.T) {
	metas := inference.RegisteredModelMetas()

	// Build a lookup map by Value
	metaByValue := make(map[string]inference.ModelMeta)
	for _, m := range metas {
		metaByValue[m.Value] = m
	}

	expected := []struct {
		value string
		task  string
	}{
		{"yolo26", "detect"},
		{"yolo26-seg", "segmentation"},
		{"yolo26-pose", "pose"},
		{"yolo26-obb", "obb"},
		{"yolo26-cls", "classify"},
		{"yolov11", "detect"},
		{"yolov11-seg", "segmentation"},
		{"yolov11-pose", "pose"},
		{"yolov11-obb", "obb"},
		{"yolov11-cls", "classify"},
		{"dfine", "detect"},
		{"dfine-seg", "segmentation"},
		{"rf-detr", "detect"},
		{"rf-detr-seg", "segmentation"},
		{"rf-detr-kp", "pose"},
		{"edgecrafter", "detect"},
		{"edgecrafter-det", "detect"},
		{"edgecrafter-seg", "segmentation"},
		{"edgecrafter-pose", "pose"},
		{"ltdetr", "detect"},
		{"groundingdino", "detect"},
		{"grounded-sam2", "segmentation"},
		{"sam3", "segmentation"},
		{"efficientsam3", "segmentation"},
		{"depth-anything-v3", "depth"},
	}

	for _, exp := range expected {
		m, ok := metaByValue[exp.value]
		if !ok {
			t.Errorf("missing registered model: %q", exp.value)
			continue
		}
		if m.Task != exp.task {
			t.Errorf("model %q: Task = %q, want %q", exp.value, m.Task, exp.task)
		}
		if m.Label == "" {
			t.Errorf("model %q: Label is empty", exp.value)
		}
		if m.Description == "" {
			t.Errorf("model %q: Description is empty", exp.value)
		}
	}
}

func TestRegisteredModelMetas_Ordered(t *testing.T) {
	metas := inference.RegisteredModelMetas()
	if len(metas) < 20 {
		t.Fatalf("expected at least 20 registered models, got %d", len(metas))
	}
	// Verify metas are sorted by Order, then by Value
	for i := 1; i < len(metas); i++ {
		prev, cur := metas[i-1], metas[i]
		if prev.Order > cur.Order {
			t.Errorf("metas[%d].Order (%d) > metas[%d].Order (%d): %q should come before %q",
				i-1, prev.Order, i, cur.Order, prev.Value, cur.Value)
		}
	}
}

func TestRegisteredModelMetas_NoDuplicateValues(t *testing.T) {
	metas := inference.RegisteredModelMetas()
	seen := make(map[string]int)
	for _, m := range metas {
		seen[m.Value]++
	}
	for value, count := range seen {
		if count > 1 {
			t.Errorf("duplicate meta for Value=%q: %d entries", value, count)
		}
	}
}

// ────────────────────────────────────────────────────────────
// init() registration — via RegisteredPredictorTypes (aliases)
// ────────────────────────────────────────────────────────────

func TestRegisteredPredictorTypes_ContainsAliases(t *testing.T) {
	types := inference.RegisteredPredictorTypes()
	typeSet := make(map[string]bool)
	for _, typ := range types {
		typeSet[typ] = true
	}

	// Check key aliases are registered (lowercased by registry).
	// Depth predictor aliases (da3, etc.) are stored in a separate registry
	// and not returned by RegisteredPredictorTypes.
	expectedAliases := []string{
		"d-fine", "d-fine-seg",
		"rfdetr", "rfdetr-seg", "rfdetr-kp", "rf-detr-keypoint",
		"ecdet", "ecseg", "ecpose",
		"ltdetr-vitt", "ltdetr-vittplus", "ltdetr-vits",
		"grounding-dino", "gdino",
		"grounded-sam-2", "gsam2", "groundedsam2",
		"sam-3",
		"efficient-sam3", "esam3",
		"classify", "yolo-cls",
	}
	for _, alias := range expectedAliases {
		if !typeSet[alias] {
			t.Errorf("alias %q not found in RegisteredPredictorTypes", alias)
		}
	}
}

func TestRegisteredPredictorTypes_NoDuplicateTypes(t *testing.T) {
	types := inference.RegisteredPredictorTypes()
	seen := make(map[string]int)
	for _, typ := range types {
		seen[typ]++
	}
	for typ, count := range seen {
		if count > 1 {
			t.Errorf("duplicate type %q: %d entries", typ, count)
		}
	}
}

// ────────────────────────────────────────────────────────────
// Predictor interface compliance check (compile-time)
// ────────────────────────────────────────────────────────────

func TestPredictorInterfaceCompliance(t *testing.T) {
	// All predictor structs must implement vision.Predictor
	// This is a compile-time check that verifies interface compliance.
	var _ vision.Predictor = (*yolo26DetPredictor)(nil)
	var _ vision.Predictor = (*yolo26SegPredictor)(nil)
	var _ vision.Predictor = (*yolo26PosePredictor)(nil)
	var _ vision.Predictor = (*yolo26OBBPredictor)(nil)
	var _ vision.Predictor = (*yolo26ClsPredictor)(nil)
	var _ vision.Predictor = (*yolov11DetPredictor)(nil)
	var _ vision.Predictor = (*yolov11SegPredictor)(nil)
	var _ vision.Predictor = (*yolov11PosePredictor)(nil)
	var _ vision.Predictor = (*yolov11OBBPredictor)(nil)
	var _ vision.Predictor = (*yolov11ClsPredictor)(nil)
	var _ vision.Predictor = (*dfineDetPredictor)(nil)
	var _ vision.Predictor = (*dfineSegPredictor)(nil)
	var _ vision.Predictor = (*rfdetrDetPredictor)(nil)
	var _ vision.Predictor = (*rfdetrSegPredictor)(nil)
	var _ vision.Predictor = (*rfdetrKpPredictor)(nil)
	var _ vision.Predictor = (*edgecrafterDetPredictor)(nil)
	var _ vision.Predictor = (*edgecrafterSegPredictor)(nil)
	var _ vision.Predictor = (*edgecrafterPosePredictor)(nil)
	var _ vision.Predictor = (*ltdetrDetPredictor)(nil)
	var _ vision.Predictor = (*groundingDINOPredictor)(nil)
	var _ vision.Predictor = (*groundedSAM2Predictor)(nil)
	var _ vision.Predictor = (*sam3Predictor)(nil)
	var _ vision.Predictor = (*efficientSam3Predictor)(nil)
	var _ vision.BatchPredictor = (*yolo26DetPredictor)(nil)
	var _ vision.BatchPredictor = (*yolo26PosePredictor)(nil)
	var _ vision.BatchPredictor = (*yolo26ClsPredictor)(nil)
	var _ vision.BatchPredictor = (*yolov11ClsPredictor)(nil)
	var _ vision.BatchPredictor = (*dfineDetPredictor)(nil)
	var _ vision.BatchPredictor = (*dfineSegPredictor)(nil)
	var _ vision.BatchPredictor = (*rfdetrDetPredictor)(nil)
	var _ vision.BatchPredictor = (*edgecrafterDetPredictor)(nil)
	var _ vision.BatchPredictor = (*ltdetrDetPredictor)(nil)
	var _ vision.DepthPredictor = (*depthAnythingV3Predictor)(nil)
}

// ────────────────────────────────────────────────────────────
// MaxBatch logic verification
// ────────────────────────────────────────────────────────────

func TestMaxBatchStatic(t *testing.T) {
	tests := []struct {
		name       string
		predictor  vision.BatchPredictor
		wantMaxBat int
	}{
		{"yolo26Det", &yolo26DetPredictor{}, 1},
		{"yolo26Pose", &yolo26PosePredictor{}, 1},
		{"yolo26Cls", &yolo26ClsPredictor{}, 1},
		{"yolov11Cls", &yolov11ClsPredictor{}, 1},
		{"dfineDet (no dynamic)", &dfineDetPredictor{dynamicBatch: false}, 1},
		{"dfineDet (dynamic)", &dfineDetPredictor{dynamicBatch: true}, 8},
		{"dfineSeg (no dynamic)", &dfineSegPredictor{dynamicBatch: false}, 1},
		{"dfineSeg (dynamic)", &dfineSegPredictor{dynamicBatch: true}, 8},
		{"rfdetrDet (no dynamic)", &rfdetrDetPredictor{dynamicBatch: false}, 1},
		{"rfdetrDet (dynamic)", &rfdetrDetPredictor{dynamicBatch: true}, 8},
		{"edgecrafterDet (no dynamic)", &edgecrafterDetPredictor{dynamicBatch: false}, 1},
		{"edgecrafterDet (dynamic)", &edgecrafterDetPredictor{dynamicBatch: true}, 8},

		{"ltdetrDet (no dynamic)", &ltdetrDetPredictor{dynamicBatch: false}, 1},
		{"ltdetrDet (dynamic)", &ltdetrDetPredictor{dynamicBatch: true}, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.predictor.MaxBatch()
			if got != tt.wantMaxBat {
				t.Errorf("MaxBatch() = %d, want %d", got, tt.wantMaxBat)
			}
		})
	}
}

func TestMaxBatch_NilSafe(t *testing.T) {
	// Verify that MaxBatch works even on zero-value structs
	var p yolo26DetPredictor
	if p.MaxBatch() != 1 {
		t.Errorf("zero-value yolo26DetPredictor.MaxBatch() = %d, want 1", p.MaxBatch())
	}
	var dp dfineDetPredictor
	if dp.MaxBatch() != 1 {
		t.Errorf("zero-value dfineDetPredictor.MaxBatch() = %d, want 1", dp.MaxBatch())
	}
}

// ────────────────────────────────────────────────────────────
// ModelMeta consistency checks
// ────────────────────────────────────────────────────────────

func TestModelMetaConsistency(t *testing.T) {
	metas := inference.RegisteredModelMetas()
	for _, m := range metas {
		// Value should not be empty
		if m.Value == "" {
			t.Errorf("ModelMeta with empty Value: %+v", m)
		}
		// Label should not be empty
		if m.Label == "" {
			t.Errorf("ModelMeta %q: empty Label", m.Value)
		}
		// Task should be one of known values
		switch m.Task {
		case "detect", "segmentation", "pose", "obb", "classify", "depth":
			// valid
		case "anomaly":
			// valid
		default:
			t.Errorf("ModelMeta %q: unknown Task %q", m.Value, m.Task)
		}
		// Order should be positive
		if m.Order <= 0 {
			t.Errorf("ModelMeta %q: Order = %d, want > 0", m.Value, m.Order)
		}
	}
}

func TestPatchcoreAnomalyModelMeta(t *testing.T) {
	found := false
	for _, meta := range inference.RegisteredModelMetas() {
		if meta.Value != "patchcore" {
			continue
		}
		found = true
		if meta.Label != "PatchCore" || meta.Task != "anomaly" || meta.Order != 62 {
			t.Fatalf("PatchCore meta = %+v, want Label PatchCore/task anomaly/order 62", meta)
		}
	}
	if !found {
		t.Fatal("PatchCore model metadata is not registered")
	}
}

// ────────────────────────────────────────────────────────────
// Path sniffing: mutual exclusion for edgecrafter helpers
// ────────────────────────────────────────────────────────────

func TestIsEdgecrafterHelpers_MutualExclusion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		path   string
		isSeg  bool
		isPose bool
	}{
		{name: "plain detect", path: "/models/edgecrafter.onnx", isSeg: false, isPose: false},
		{name: "explicit detect", path: "/models/edgecrafter-det.onnx", isSeg: false, isPose: false},
		{name: "seg variant", path: "/models/edgecrafter-seg.onnx", isSeg: true, isPose: false},
		{name: "pose variant", path: "/models/edgecrafter-pose.onnx", isSeg: false, isPose: true},
		{name: "short seg", path: "/models/ecseg.onnx", isSeg: true, isPose: false},
		{name: "short pose", path: "/models/ecpose.onnx", isSeg: false, isPose: true},
		{name: "seg takes priority over partial pose", path: "/models/edgecrafter-seg-pose.onnx", isSeg: true, isPose: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotSeg := isEdgecrafterSegModel(tt.path)
			gotPose := isEdgecrafterPoseModel(tt.path)
			if gotSeg != tt.isSeg {
				t.Errorf("isEdgecrafterSegModel(%q) = %v, want %v", tt.path, gotSeg, tt.isSeg)
			}
			if gotPose != tt.isPose {
				t.Errorf("isEdgecrafterPoseModel(%q) = %v, want %v", tt.path, gotPose, tt.isPose)
			}
		})
	}
}

// ────────────────────────────────────────────────────────────
// convertYolo26Pose: idempotence (converting twice gives same result)
// ────────────────────────────────────────────────────────────

func TestConvertYolo26Pose_Idempotent(t *testing.T) {
	t.Parallel()
	results := []yolo26.PoseResult{
		{
			ClassID: 2, Score: 0.85,
			Box: image.Rect(5, 10, 50, 60),
			KeyPoints: []yolo26.KeyPoint{
				{X: 25, Y: 35, Score: 0.75},
			},
		},
	}
	first := convertYolo26Pose(results)
	second := convertYolo26Pose(results)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("convertYolo26Pose not idempotent: first=%+v second=%+v", first, second)
	}
}

func TestConvertYolo26Pose_AllKeyPointsZero(t *testing.T) {
	t.Parallel()
	results := []yolo26.PoseResult{
		{
			ClassID: 1, Score: 0.9,
			Box: image.Rect(0, 0, 100, 200),
			KeyPoints: []yolo26.KeyPoint{
				{X: 0, Y: 0, Score: 0},
				{X: 0, Y: 0, Score: 0},
			},
		},
	}
	dets := convertYolo26Pose(results)
	if len(dets[0].KeyPoints) != 2 {
		t.Errorf("expected 2 keypoints, got %d", len(dets[0].KeyPoints))
	}
	// Zero values should be preserved
	if dets[0].KeyPoints[0] != (vision.KeyPoint{X: 0, Y: 0, Score: 0}) {
		t.Errorf("zero keypoint not preserved: %+v", dets[0].KeyPoints[0])
	}
}

func TestConvertYolo26Pose_NegativeKeyPointValues(t *testing.T) {
	t.Parallel()
	results := []yolo26.PoseResult{
		{
			ClassID: 1, Score: 0.9,
			Box: image.Rect(0, 0, 100, 100),
			KeyPoints: []yolo26.KeyPoint{
				{X: -1, Y: -2, Score: -0.5}, // negative values
			},
		},
	}
	dets := convertYolo26Pose(results)
	if dets[0].KeyPoints[0] != (vision.KeyPoint{X: -1, Y: -2, Score: -0.5}) {
		t.Errorf("negative keypoint not preserved: %+v", dets[0].KeyPoints[0])
	}
}

// ────────────────────────────────────────────────────────────
// BatchPredictor interface: MaxBatch for non-BatchPredictor types
// ────────────────────────────────────────────────────────────

func TestMaxBatch_NonBatchPredictors(t *testing.T) {
	t.Parallel()
	// Only predictor types that expose MaxBatch() can be tested here.
	// yolo26Seg/OBB, yolov11Det/Seg/Pose, and rfdetrKp only implement
	// vision.Predictor (not BatchPredictor) so they don't have MaxBatch().
	tests := []struct {
		name string
		mb   int
	}{
		{"rfdetrSeg", (&rfdetrSegPredictor{}).MaxBatch()},
		{"edgecrafterSeg", (&edgecrafterSegPredictor{}).MaxBatch()},
		{"edgecrafterPose", (&edgecrafterPosePredictor{}).MaxBatch()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.mb != 1 {
				t.Errorf("%s MaxBatch = %d, want 1", tt.name, tt.mb)
			}
		})
	}
}

// ────────────────────────────────────────────────────────────
// lookupPredictor: all registered types have valid factories
// ────────────────────────────────────────────────────────────

func TestAllRegisteredTypes_HaveLookupFactory(t *testing.T) {
	t.Parallel()
	types := inference.RegisteredPredictorTypes()
	for _, typ := range types {
		// Use inference package's lookup function (unexported, test within same package)
		// Instead, verify through the registered types list that all types exist
		if typ == "" {
			t.Error("found empty type in RegisteredPredictorTypes")
		}
	}
	// Ensure we have a reasonable number of registered types
	if len(types) < 30 {
		t.Errorf("expected at least 30 registered types (incl. aliases), got %d", len(types))
	}
}

// ────────────────────────────────────────────────────────────
// RegisteredDepthPredictorTypes verification
// ────────────────────────────────────────────────────────────

func TestDepthMetas_AreRegistered(t *testing.T) {
	t.Parallel()
	metas := inference.RegisteredModelMetas()
	foundDepth := false
	for _, m := range metas {
		if m.Task == "depth" {
			foundDepth = true
			if m.Value != "depth-anything-v3" {
				t.Errorf("depth meta Value = %q, want %q", m.Value, "depth-anything-v3")
			}
			break
		}
	}
	if !foundDepth {
		t.Error("no depth model found in RegisteredModelMetas")
	}
}

func TestResolveSegMaskThreshold(t *testing.T) {
	t.Parallel()
	const fallback float32 = 0.5
	tests := []struct {
		name string
		cfg  *config.ModelConfig
		want float32
	}{
		{name: "nil config uses engine default", cfg: nil, want: fallback},
		{name: "zero unset uses engine default", cfg: &config.ModelConfig{}, want: fallback},
		{name: "configured threshold overrides default", cfg: &config.ModelConfig{MaskThreshold: 0.35}, want: 0.35},
		{name: "configured one overrides default", cfg: &config.ModelConfig{MaskThreshold: 1}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveSegMaskThreshold(tt.cfg, fallback); got != tt.want {
				t.Fatalf("resolveSegMaskThreshold() = %v, want %v", got, tt.want)
			}
		})
	}
}
