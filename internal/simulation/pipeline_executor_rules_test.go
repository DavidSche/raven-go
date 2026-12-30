package simulation

import (
	"context"
	"image"
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	_ "github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/types"
)

// init registers the rule_engine stage factory for integration tests.
// In production, this is done by pipeline.RegisterBuiltinStages() during startup.
func init() {
	pipeline.RegisterBuiltinStages()
}

// ─── mockEngine ──────────────────────────────────────────────────────────

// mockEngine implements inference.Engine for testing.
type mockEngine struct {
	predictFn  func(img image.Image) ([]*types.Detection, error)
	destroyFn  func()
	maxBatchFn func() int
}

func (m *mockEngine) Predict(img image.Image) ([]*types.Detection, error) {
	if m.predictFn != nil {
		return m.predictFn(img)
	}
	return nil, nil
}

func (m *mockEngine) Destroy() {
	if m.destroyFn != nil {
		m.destroyFn()
	}
}

func (m *mockEngine) MaxBatchSupport() int {
	if m.maxBatchFn != nil {
		return m.maxBatchFn()
	}
	return 1
}

// ─── test helpers ────────────────────────────────────────────────────────

// newTestExecutor creates a PipelineExecutor for integration testing.
// It uses a real config.Config and inference.Manager (with empty pool),
// plus a pre-populated EngineCache with the given mock engine.
//
// Strategy:
//  1. Create DefaultConfig with no models (NewManager succeeds with empty models)
//  2. Add a model config to cfg.AI.Models after creating Manager
//  3. Pre-populate EngineCache with the mock engine
//  4. Create PipelineExecutor with these dependencies
func newTestExecutor(t *testing.T, mock *mockEngine) *PipelineExecutor {
	t.Helper()

	cfg := config.DefaultConfig()
	// Ensure empty models map so NewManager doesn't try to load engines
	cfg.AI.Models = make(map[string]config.ModelConfig)

	mgr, err := inference.NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	// Add test model config AFTER creating Manager (Manager reads from config map)
	cfg.AI.Models["test-model"] = config.ModelConfig{
		Type:          "yolo26",
		ModelPath:     "",
		ConfThreshold: 0.25,
		IOUThreshold:  0.45,
		InputSize:     640,
		Task:          "detect",
	}

	// Pre-populate EngineCache with mock engine
	cache := NewEngineCache(10, time.Hour)
	// Compute the cache key that Execute will use
	baseCfg, _ := mgr.GetModelConfig("test-model")
	runtimeCfg := resolveRuntimeConfig(baseCfg, SimulationConfig{})
	cacheKey := computeCacheKey("test-model", runtimeCfg)
	cache.entries[cacheKey] = &cachedEngine{
		engine:   mock,
		key:      cacheKey,
		lastUsed: time.Now(),
	}

	executor := NewPipelineExecutor(mgr, NewEngineFactory(cfg), cache, cfg)
	return executor
}

// newTestImg creates a solid gray test image of the given size.
func newTestImg(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	return img
}

// newIntrusionROI creates a ROI polygon for intrusion detection.
// It covers a rectangular region in the center of the frame.
func newIntrusionROI() PipelineStageConfig {
	return PipelineStageConfig{
		Name:    "roi",
		Enabled: true,
		Params: map[string]any{
			"polygons": []any{
				map[string]any{
					"id":   "zone1",
					"name": "Intrusion Zone",
					"rule": "intrusion",
					"points": []any{
						[]any{float64(0.2), float64(0.2)},
						[]any{float64(0.8), float64(0.2)},
						[]any{float64(0.8), float64(0.8)},
						[]any{float64(0.2), float64(0.8)},
					},
				},
			},
		},
	}
}

// newLoiteringROI creates a ROI polygon for loitering detection.
func newLoiteringROI() PipelineStageConfig {
	return PipelineStageConfig{
		Name:    "roi",
		Enabled: true,
		Params: map[string]any{
			"polygons": []any{
				map[string]any{
					"id":   "zone1",
					"name": "Loitering Zone",
					"rule": "loitering",
					"points": []any{
						[]any{float64(0), float64(0)},
						[]any{float64(1), float64(0)},
						[]any{float64(1), float64(1)},
						[]any{float64(0), float64(1)},
					},
				},
			},
		},
	}
}

// makeDetections creates test detections from the given specs.
// Each spec: classID, score, x1, y1, x2, y2 (pixel coordinates).
func makeDetections(specs ...[6]int) []*types.Detection {
	dets := make([]*types.Detection, len(specs))
	for i, s := range specs {
		dets[i] = &types.Detection{
			ClassID:   s[0],
			ClassName: "",
			Score:     float32(s[1]) / 100,
			Box:       image.Rect(s[2], s[3], s[4], s[5]),
		}
	}
	return dets
}

// ─── Tests ───────────────────────────────────────────────────────────────

// ── 基础路径 ──────────────────────────────────────────────────────────────

func TestExecute_NoStages(t *testing.T) {
	// No pipeline stages configured → only inference, raw detections returned
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 85, 100, 100, 200, 200},
				[6]int{1, 92, 300, 300, 400, 400},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{}, // EngineCache path
		Stages:   []PipelineStageConfig{},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Should have 2 detections
	if len(result.Detections) != 2 {
		t.Fatalf("detections = %d, want 2", len(result.Detections))
	}
	// No tracks (no tracker stage)
	if len(result.Tracks) != 0 {
		t.Errorf("tracks = %d, want 0", len(result.Tracks))
	}
	// No events (no rule engine stage)
	if len(result.Events) != 0 {
		t.Errorf("events = %d, want 0", len(result.Events))
	}

	// should detect cache hit (pre-populated) and have inference timing
	if !result.EngineCacheHit {
		t.Error("EngineCacheHit should be true (cache was pre-populated)")
	}
	if result.InferenceMs <= 0 {
		t.Logf("InferenceMs = %d (may be 0 in mock if execution is very fast)", result.InferenceMs)
	}

	// Verify normalized coordinates
	d0 := result.Detections[0]
	if math.Abs(float64(d0.X1-100.0/640)) > 0.001 {
		t.Errorf("det0 X1 = %f, want ~0.15625", d0.X1)
	}
	if d0.ClassID != 0 {
		t.Errorf("det0 ClassID = %d, want 0", d0.ClassID)
	}
	if d1 := result.Detections[1]; d1.ClassID != 1 {
		t.Errorf("det1 ClassID = %d, want 1", d1.ClassID)
	}
}

func TestExecute_VerifyFrameSize(t *testing.T) {
	// Verify that imgW/imgH parameters override image bounds
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 0, 0, 500, 500},
			), nil
		},
	}
	executor := newTestExecutor(t, mock)

	// Image is 640x640, but we pass imgW=1920, imgH=1080
	// Normalized coordinates should use 1920x1080
	img := newTestImg(640, 640)
	cfg := SimulationPipelineConfig{
		ModelKey: "test-model",
		Config:   &SimulationConfig{},
		Stages:   []PipelineStageConfig{},
	}

	result, err := executor.Execute(context.Background(), img, 1920, 1080, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Detections) != 1 {
		t.Fatalf("detections = %d, want 1", len(result.Detections))
	}

	d0 := result.Detections[0]
	expectedX2 := float32(500.0) / 1920
	expectedY2 := float32(500.0) / 1080
	if math.Abs(float64(d0.X2-expectedX2)) > 0.001 {
		t.Errorf("X2 = %f, want %f (using 1920 width)", d0.X2, expectedX2)
	}
	if math.Abs(float64(d0.Y2-expectedY2)) > 0.001 {
		t.Errorf("Y2 = %f, want %f (using 1080 height)", d0.Y2, expectedY2)
	}
}

// ── Filter Stage ─────────────────────────────────────────────────────────

func TestExecute_FilterStage(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 0, 0, 50, 50},       // keeps (minConf=0.3)
				[6]int{1, 20, 100, 100, 150, 150}, // filtered out (score too low)
				[6]int{2, 85, 200, 200, 250, 250}, // keeps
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
				Name:    core.StageFilter,
				Enabled: true,
				Params: map[string]any{
					"min_conf":     0.3,
					"min_box_size": 0,
					"max_objects":  0,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if len(result.Detections) != 2 {
		t.Fatalf("filter stage: detections = %d, want 2", len(result.Detections))
	}
	if result.Detections[0].ClassID != 0 {
		t.Errorf("first detection class = %d, want 0", result.Detections[0].ClassID)
	}
}

// ── Tracker + Filter ──────────────────────────────────────────────────────

func TestExecute_TrackerAndFilter(t *testing.T) {
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			return makeDetections(
				[6]int{0, 90, 0, 0, 100, 100},
				[6]int{1, 85, 200, 200, 300, 300},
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
				Name:    core.StageFilter,
				Enabled: true,
				Params: map[string]any{
					"min_conf":     0.3,
					"min_box_size": 0,
				},
			},
		},
	}

	result, err := executor.Execute(context.Background(), img, 0, 0, cfg)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	// Tracker should assign TrackIDs to detections
	if len(result.Detections) != 2 {
		t.Fatalf("detections = %d, want 2", len(result.Detections))
	}
	// TrackInfo should be populated
	if len(result.Tracks) == 0 {
		t.Error("tracks should be non-empty when tracker is enabled")
	}
	// Each track should have a unique ID
	seenIDs := make(map[int]bool)
	for _, tr := range result.Tracks {
		if seenIDs[tr.ID] {
			t.Errorf("duplicate track ID: %d", tr.ID)
		}
		seenIDs[tr.ID] = true
	}
	// StageTiming should include tracker and filter
	if _, ok := result.StageTiming[core.StageTracker]; !ok {
		t.Errorf("StageTiming missing tracker stage")
	}
	if _, ok := result.StageTiming[core.StageFilter]; !ok {
		t.Errorf("StageTiming missing filter stage")
	}
}

// ── Rule Engine + ROI (center-point) ──────────────────────────────────────

func TestExecute_RuleEngine_ROI_CenterPoint(t *testing.T) {
	// Detection inside ROI → should generate intrusion event
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			// Detection center at (320,320) which is inside ROI (0.2~0.8 normalized)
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
			{
				Name:    core.StageTracker,
				Enabled: true,
				Params: map[string]any{
					"track_thresh":           0.5,
					"match_thresh":           0.8,
					"min_consecutive_frames": 1,
				},
			},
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

	// Should have 1 intrusion event (detection center inside ROI)
	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1 (intrusion)", len(result.Events))
	}
	if result.Events[0].Type != "intrusion" {
		t.Errorf("event type = %s, want intrusion", result.Events[0].Type)
	}
	if result.Events[0].ROIID != "zone1" {
		t.Errorf("ROI ID = %s, want zone1", result.Events[0].ROIID)
	}
	if result.Events[0].TrackID <= 0 {
		t.Errorf("event TrackID = %d, want > 0", result.Events[0].TrackID)
	}
	// area_ratio should NOT be present (center-point mode)
	if _, ok := result.Events[0].Attributes["area_ratio"]; ok {
		t.Error("area_ratio should not be present in center-point mode")
	}
}

func TestExecute_RuleEngine_ROI_Outside(t *testing.T) {
	// Detection outside ROI → no event
	mock := &mockEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			// Detection at top-left corner, clearly outside ROI (0.2~0.8)
			return makeDetections(
				[6]int{0, 90, 0, 0, 30, 30},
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

	// No events (detection outside ROI)
	if len(result.Events) != 0 {
		t.Errorf("events = %d, want 0 (detection outside ROI)", len(result.Events))
	}
}
