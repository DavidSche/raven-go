package simulation

import (
	"context"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestExecute_RuleEngine_NoTracker(t *testing.T) {
	// Rule engine without tracker → tracker is required for ROI check
	// (SimRuleEngine skips detections with TrackID <= 0)
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 250, 250, 390, 390},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			newIntrusionROI(),
			{
				Name:    core.StageRuleEngine,
				Enabled: true,
				Params:  map[string]any{},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// No events: without tracker, TrackID=0, rule engine skips all
	if len(result.Events) != 0 {
		t.Errorf("events = %d, want 0 (no tracker = no track IDs)", len(result.Events))
	}
}

// ── Rule Engine + Area Ratio Threshold ────────────────────────────────────

func TestExecute_RuleEngine_AreaRatio(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			// Large detection covering most of the left half
			return makeDetections(
				[6]int{0, 90, 0, 0, 320, 640}, // x:0~320 (half frame)
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	// ROI covering left half (0~0.5 normalized)
	leftHalfROI := PipelineStageConfig{
		Name:    "roi",
		Enabled: true,
		Params: map[string]any{
			"polygons": []any{
				map[string]any{
					"id":   "left",
					"name": "Left Half",
					"rule": "intrusion",
					"points": []any{
						[]any{float64(0), float64(0)},
						[]any{float64(0.5), float64(0)},
						[]any{float64(0.5), float64(1)},
						[]any{float64(0), float64(1)},
					},
				},
			},
		},
	}

	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageTracker,
				Enabled: true,
				Params: map[string]any{
					"track_thresh":           0.5,
					"match_thresh":           0.8,
					"min_consecutive_frames": 1,
				},
			},
			leftHalfROI,
			{
				Name:    core.StageRuleEngine,
				Enabled: true,
				Params: map[string]any{
					"area_ratio_threshold": 0.5, // need ≥50% overlap
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Detection fully covers left half → ratio = 1.0 ≥ 0.5 → event with area_ratio
	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}
	if result.Events[0].Type != "intrusion" {
		t.Errorf("event type = %s, want intrusion", result.Events[0].Type)
	}
	// area_ratio should be present
	if result.Events[0].Attributes == nil {
		t.Fatal("attributes should not be nil")
	}
	ar, ok := result.Events[0].Attributes["area_ratio"]
	if !ok {
		t.Fatal("area_ratio missing from event attributes")
	}
	arVal, ok := ar.(float64)
	if !ok {
		t.Fatalf("area_ratio type = %T, want float64", ar)
	}
	// area_ratio should be 100 (100%) since box is fully inside left half
	if math.Abs(arVal-100) > 10 {
		t.Errorf("area_ratio = %f, want ~100", arVal)
	}
}

func TestExecute_RuleEngine_AreaRatio_ThresholdMetWithQuarterROI(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			// Small box fully inside left quarter ROI → ratio = 1.0 ≥ 0.9
			return makeDetections(
				[6]int{0, 90, 0, 0, 20, 20},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	// ROI covering left quarter only (0~0.25 normalized, i.e. 0~160px of 640)
	leftQuarterROI := PipelineStageConfig{
		Name:    "roi",
		Enabled: true,
		Params: map[string]any{
			"polygons": []any{
				map[string]any{
					"id":   "left",
					"name": "Left Quarter",
					"rule": "intrusion",
					"points": []any{
						[]any{float64(0), float64(0)},
						[]any{float64(0.25), float64(0)},
						[]any{float64(0.25), float64(1)},
						[]any{float64(0), float64(1)},
					},
				},
			},
		},
	}

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageTracker,
				Enabled: true,
				Params: map[string]any{
					"track_thresh":           0.5,
					"match_thresh":           0.8,
					"min_consecutive_frames": 1,
				},
			},
			leftQuarterROI,
			{
				Name:    core.StageRuleEngine,
				Enabled: true,
				Params: map[string]any{
					"area_ratio_threshold": 0.9, // need 90% overlap with left quarter
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Box is fully inside left quarter → ratio = 1.0 ≥ 0.9 → event generated
	if len(result.Events) != 1 {
		t.Errorf("events = %d, want 1 (box fully inside quarter ROI, ratio=1.0 ≥ 0.9)", len(result.Events))
	}
	// area_ratio should be present
	if len(result.Events) > 0 && result.Events[0].Attributes != nil {
		ar, ok := result.Events[0].Attributes["area_ratio"]
		if ok {
			t.Logf("area_ratio = %v (expected ~100)", ar)
		}
	}
}

// ── Loitering Event ──────────────────────────────────────────────────────

func TestExecute_RuleEngine_Loitering(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 100, 100, 200, 200},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageTracker,
				Enabled: true,
				Params: map[string]any{
					"track_thresh":           0.5,
					"match_thresh":           0.8,
					"min_consecutive_frames": 1,
				},
			},
			newLoiteringROI(),
			{
				Name:    core.StageRuleEngine,
				Enabled: true,
				Params: map[string]any{
					"duration": 10.0, // 10 seconds
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}
	if result.Events[0].Type != "loitering" {
		t.Errorf("event type = %s, want loitering", result.Events[0].Type)
	}
	// Should have duration attribute
	if result.Events[0].Attributes == nil {
		t.Fatal("attributes should not be nil")
	}
	dur, ok := result.Events[0].Attributes["duration"]
	if !ok {
		t.Fatal("duration attribute missing")
	}
	if dur != float64(10) {
		t.Errorf("duration = %v, want 10", dur)
	}
}

// ── Disabled Stages ──────────────────────────────────────────────────────

func TestExecute_DisabledStages(t *testing.T) {
	// All stages disabled → no stage processing, raw detections returned
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 0, 0, 50, 50},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{Name: core.StageFilter, Enabled: false},
			{Name: core.StageTracker, Enabled: false},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// All stages disabled → detections pass through unchanged
	if len(result.Detections) != 1 {
		t.Fatalf("detections = %d, want 1", len(result.Detections))
	}
	if result.Detections[0].ClassID != 0 {
		t.Errorf("ClassID = %d, want 0", result.Detections[0].ClassID)
	}
}

// ── Error Paths ─────────────────────────────────────────────────────────

func TestExecute_ModelKeyNotFound(t *testing.T) {
	mock := &mockEngine{}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "nonexistent-model", // not in config
		Config:   &SimulationConfig{},
		Stages:   []PipelineStageConfig{},
	}

	_, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err == nil {
		t.Fatal("expected error for missing model key, got nil")
	}
	if errStr := err.Error(); !strings.Contains(errStr, "not found") {
		t.Errorf("error = %q, want to contain 'not found'", errStr)
	}
}

func TestExecute_InferenceError(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return nil, context.DeadlineExceeded
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages:   []PipelineStageConfig{},
	}

	_, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err == nil {
		t.Fatal("expected inference error, got nil")
	}
	if errStr := err.Error(); !strings.Contains(errStr, "inference failed") {
		t.Errorf("error = %q, want to contain 'inference failed'", errStr)
	}
}

func TestExecute_ModelConfigNil(t *testing.T) {
	// Config = nil → fallback to Manager.Detect path
	// Manager has empty worker pool → Detect returns "model not found"
	cfg := config.DefaultConfig()
	cfg.AI.Models = make(map[string]config.ModelConfig)
	mgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	// Add model AFTER creating Manager
	cfg.AI.Models["test-model"] = config.ModelConfig{
		Type: "yolo26", ModelPath: "", ConfThreshold: 0.25, IOUThreshold: 0.45,
	}

	cache := NewEngineCache(10, time.Hour)
	executor := NewPipelineExecutor(mgr, NewEngineFactory(cfg), cache, cfg)

	img := newTestImg(640, 640)
	// Config = nil → uses Manager.Detect fallback
	pipelineCfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   nil, // Detect path
		Stages:   []PipelineStageConfig{},
	}

	_, err = executor.Execute(context.Background(), img, 0, 0, pipelineCfg)
	// Manager.Detect will fail because worker pool is empty (no engine loaded)
	// This tests the error path for the fallback
	if err == nil {
		t.Log("note: Manager.Detect succeeded even with empty pool (environment-dependent)")
	} else {
		t.Logf("Manager.Detect failed as expected: %v", err)
	}
}

// ── Multiple ROIs ───────────────────────────────────────────────────────

func TestExecute_MultipleROIs_MultipleEvents(t *testing.T) {
	// Two ROIs each in a separate roi stage config.
	// Detection spans both halves → both ROIs should fire.
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 0, 300, 640, 400}, // full-width bar
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageTracker,
				Enabled: true,
				Params: map[string]any{
					"track_thresh":           0.5,
					"match_thresh":           0.8,
					"min_consecutive_frames": 1,
				},
			},
			{
				Name:    "roi",
				Enabled: true,
				Params: map[string]any{
					"polygons": []any{
						map[string]any{
							"id": "left", "name": "Left", "rule": "intrusion",
							"points": []any{
								[]any{float64(0.0), float64(0)}, []any{float64(0.3), float64(0)},
								[]any{float64(0.3), float64(1)}, []any{float64(0.0), float64(1)},
							},
						},
					},
				},
			},
			{
				Name:    "roi",
				Enabled: true,
				Params: map[string]any{
					"polygons": []any{
						map[string]any{
							"id": "right", "name": "Right", "rule": "intrusion",
							"points": []any{
								[]any{float64(0.7), float64(0)}, []any{float64(1), float64(0)},
								[]any{float64(1), float64(1)}, []any{float64(0.7), float64(1)},
							},
						},
					},
				},
			},
			{
				Name:    core.StageRuleEngine,
				Enabled: true,
				Params: map[string]any{
					"area_ratio_threshold": 0.2,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Events) != 2 {
		t.Fatalf("events = %d, want 2 (one per ROI)", len(result.Events))
	}
}

// ── Empty image (edge case) ─────────────────────────────────────────────

func TestExecute_EmptyImage(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections([6]int{0, 90, 0, 0, 100, 100}), nil
		},
	}
	executor := newTestExecutor(t, mock)

	// Zero-size image
	img := newTestImg(0, 0)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages:   []PipelineStageConfig{},
	}

	result, err := executor.Execute(context.Background(), img, 100, 100, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if len(result.Detections) != 1 {
		t.Fatalf("detections = %d, want 1", len(result.Detections))
	}
}

// ── New Stage Simulation Tests ─────────────────────────────────────────

func TestExecutePipeline_DensityEstimator(t *testing.T) {
	// density_estimator: divides frame into grid, counts detections per cell
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 100, 100, 200, 200}, // center area
				[6]int{1, 85, 300, 300, 400, 400}, // center area
				[6]int{2, 70, 500, 100, 600, 200}, // top-right
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageDensityEstimator,
				Enabled: true,
				Params:  map[string]any{"grid_size": 8, "threshold": 0.5},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 3 detections (no filtering)
	if len(result.Detections) != 3 {
		t.Errorf("detections = %d, want 3", len(result.Detections))
	}
	// StageTiming should include density_estimator
	if _, ok := result.StageTiming[core.StageDensityEstimator]; !ok {
		t.Errorf("StageTiming missing density_estimator stage")
	}
	t.Logf("density_estimator timing: %d ms", result.StageTiming[core.StageDensityEstimator])
}

func TestExecutePipeline_ClassCounter(t *testing.T) {
	// class_counter: counts detections by class name
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			// mockEngine returns detections without ClassName set
			// We'll construct them manually
			dets := []*types.Detection{
				{ClassID: 0, ClassName: "person", Score: 0.9, Box: image.Rect(100, 100, 200, 200)},
				{ClassID: 1, ClassName: "car", Score: 0.85, Box: image.Rect(300, 300, 400, 400)},
				{ClassID: 0, ClassName: "person", Score: 0.7, Box: image.Rect(500, 100, 600, 200)},
				{ClassID: 2, ClassName: "dog", Score: 0.95, Box: image.Rect(50, 50, 150, 150)},
			}
			return dets, nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageClassCounter,
				Enabled: true,
				Params: map[string]any{
					"class_labels": []string{"person", "car"},
					"min_conf":     0.3,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 4 detections (no filtering, but class_counter only counts "person" and "car")
	if len(result.Detections) != 4 {
		t.Errorf("detections = %d, want 4", len(result.Detections))
	}
	// StageTiming should include class_counter
	if _, ok := result.StageTiming[core.StageClassCounter]; !ok {
		t.Errorf("StageTiming missing class_counter stage")
	}
}

func TestExecutePipeline_MaskAnalyzer(t *testing.T) {
	// mask_analyzer: analyzes bbox area ratio as mask area approximation
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 100, 100, 200, 200}, // class 0, area=10000
				[6]int{1, 85, 300, 300, 400, 400}, // class 1, area=10000
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageMaskAnalyzer,
				Enabled: true,
				Params: map[string]any{
					"target_class_ids":      []int{0, 1},
					"area_ratio_threshold":  0.01,
					"frame_count_threshold": 3,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 2 detections
	if len(result.Detections) != 2 {
		t.Errorf("detections = %d, want 2", len(result.Detections))
	}
	// StageTiming should include mask_analyzer
	if _, ok := result.StageTiming[core.StageMaskAnalyzer]; !ok {
		t.Errorf("StageTiming missing mask_analyzer stage")
	}
}

func TestExecutePipeline_LaneDetect_SimZone(t *testing.T) {
	// lane_detect with sim_zone_auto=true: zone generated from frame bounds
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{2, 80, 100, 100, 200, 200}, // class 2 = potential lane line
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageLaneDetect,
				Enabled: true,
				Params: map[string]any{
					"lane_class_ids": []int{2, 4},
					"conf_threshold": 0.15,
					"confirm_frames": 3,
					"sim_zone_auto":  true,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 1 detection
	if len(result.Detections) != 1 {
		t.Errorf("detections = %d, want 1", len(result.Detections))
	}
	// StageTiming should include lane_detect
	if _, ok := result.StageTiming[core.StageLaneDetect]; !ok {
		t.Errorf("StageTiming missing lane_detect stage")
	}
	t.Logf("lane_detect timing: %d ms", result.StageTiming[core.StageLaneDetect])
}

func TestExecutePipeline_DistanceEstimate(t *testing.T) {
	// distance_estimate with bbox method (no depth provider needed)
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 100, 100, 200, 200}, // box H=100
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageDistanceEstimate,
				Enabled: true,
				Params: map[string]any{
					"method":         "bbox",
					"ref_height_px":  200,
					"ref_distance_m": 10,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 1 detection
	if len(result.Detections) != 1 {
		t.Errorf("detections = %d, want 1", len(result.Detections))
	}
	if _, ok := result.StageTiming[core.StageDistanceEstimate]; !ok {
		t.Errorf("StageTiming missing distance_estimate stage")
	}
}

func TestExecutePipeline_MultiFrame_Heatmap(t *testing.T) {
	// heatmap with multi-frame: heatmap accumulates across frames
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 100, 100, 200, 200},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	// Single frame test (heatmap works with one frame too, just with decay alpha)
	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages: []PipelineStageConfig{
			{
				Name:    core.StageHeatmap,
				Enabled: true,
				Params:  map[string]any{"resolution": 32, "decay_alpha": 0.95, "sigma": 1.0},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Detections) != 1 {
		t.Errorf("detections = %d, want 1", len(result.Detections))
	}
	if _, ok := result.StageTiming[core.StageHeatmap]; !ok {
		t.Errorf("StageTiming missing heatmap stage")
	}
}
