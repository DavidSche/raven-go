package inference

import (
	"errors"
	"image"
	"reflect"
	"sync"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// newPredictorEngine
// ──────────────────────────────────────────────────────────────────────────

func TestNewPredictorEngine_NilGetClassName(t *testing.T) {
	t.Parallel()
	p := &fakePredictor{}
	e := newPredictorEngine(p, vision.NoPrompt(), nil)
	if e.getClassName == nil {
		t.Fatal("getClassName should not be nil after newPredictorEngine")
	}
	if e.getClassName(0) != "" {
		t.Errorf("default getClassName should return empty string, got %q", e.getClassName(0))
	}
}

func TestNewPredictorEngine_CustomGetClassName(t *testing.T) {
	t.Parallel()
	p := &fakePredictor{}
	nameMap := map[int]string{1: "cat", 2: "dog"}
	resolver := func(id int) string { return nameMap[id] }
	e := newPredictorEngine(p, vision.NoPrompt(), resolver)
	if e.getClassName(1) != "cat" || e.getClassName(2) != "dog" {
		t.Errorf("getClassName should use custom resolver")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// predictorEngine.Predict
// ──────────────────────────────────────────────────────────────────────────

func TestPredictorEngine_Predict_Success(t *testing.T) {
	t.Parallel()
	fp := &fakePredictor{
		dets: []vision.Detection{
			{ClassID: 1, ClassName: "cat", Score: 0.95, Box: image.Rect(0, 0, 100, 100)},
		},
	}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)
	img := newTestImage()

	dets, err := e.Predict(img)
	if err != nil {
		t.Fatalf("Predict returned error: %v", err)
	}
	if len(dets) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(dets))
	}
	if dets[0].ClassID != 1 || dets[0].ClassName != "cat" || dets[0].Score != 0.95 {
		t.Errorf("unexpected detection: %+v", dets[0])
	}
}

func TestPredictorEngine_Predict_PropagatesError(t *testing.T) {
	t.Parallel()
	fp := &fakePredictor{err: errors.New("inference failed")}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)

	dets, err := e.Predict(newTestImage())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !contains(err.Error(), "inference failed") {
		t.Errorf("expected 'inference failed', got: %v", err)
	}
	if dets != nil {
		t.Errorf("expected nil detections on error")
	}
}

func TestPredictorEngine_Predict_UsesDefaultPrompt(t *testing.T) {
	t.Parallel()
	// Verify that the default prompt (TextPrompt) is passed through to Predict.
	var capturedPrompt vision.Prompt
	fp := &fakePredictor{
		predictFn: func(img image.Image, prompt vision.Prompt) ([]vision.Detection, error) {
			capturedPrompt = prompt
			return nil, nil
		},
	}
	e := newPredictorEngine(fp, vision.TextPrompt("person", "car"), nil)
	_, _ = e.Predict(newTestImage())

	if len(capturedPrompt.Texts) != 2 {
		t.Fatalf("expected 2 prompt texts, got %d", len(capturedPrompt.Texts))
	}
	if capturedPrompt.Texts[0] != "person" || capturedPrompt.Texts[1] != "car" {
		t.Errorf("unexpected prompt texts: %v", capturedPrompt.Texts)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// predictorEngine.PredictBatch
// ──────────────────────────────────────────────────────────────────────────

func TestPredictorEngine_PredictBatch_NotSupported(t *testing.T) {
	t.Parallel()
	// fakePredictor does NOT implement BatchPredictor
	fp := &fakePredictor{}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)

	_, err := e.PredictBatch([]image.Image{newTestImage(), newTestImage()})
	if err == nil {
		t.Fatal("expected ErrBatchNotSupported, got nil")
	}
	if !errors.Is(err, vision.ErrBatchNotSupported) {
		t.Errorf("expected ErrBatchNotSupported, got: %v", err)
	}
}

func TestPredictorEngine_PredictBatch_Success(t *testing.T) {
	t.Parallel()
	// Use a predictor that also implements BatchPredictor (fakePredictor supports both via fakeBatchPredictor)
	fp := &fakeBatchPredictor{
		dets: []vision.Detection{
			{ClassID: 1, ClassName: "cat", Score: 0.9},
		},
	}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)

	imgs := []image.Image{newTestImage(), newTestImage()}
	results, err := e.PredictBatch(imgs)
	if err != nil {
		t.Fatalf("PredictBatch returned error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 batch results, got %d", len(results))
	}
	if len(results[0]) != 1 || results[0][0].ClassName != "cat" {
		t.Errorf("unexpected batch result[0]: %+v", results[0])
	}
}

func TestPredictorEngine_PredictBatch_UsesDefaultPrompt(t *testing.T) {
	t.Parallel()
	var capturedPrompt vision.Prompt
	fp := &fakeBatchPredictor{
		predictBatchFn: func(imgs []image.Image, prompt vision.Prompt) ([][]vision.Detection, error) {
			capturedPrompt = prompt
			out := make([][]vision.Detection, len(imgs))
			return out, nil
		},
	}
	e := newPredictorEngine(fp, vision.TextPrompt("default-caption"), nil)
	_, _ = e.PredictBatch([]image.Image{newTestImage()})

	if len(capturedPrompt.Texts) != 1 || capturedPrompt.Texts[0] != "default-caption" {
		t.Errorf("expected prompt to be passed through, got: %v", capturedPrompt.Texts)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// predictorEngine.MaxBatchSupport
// ──────────────────────────────────────────────────────────────────────────

func TestPredictorEngine_MaxBatchSupport_NoBatchPredictor(t *testing.T) {
	t.Parallel()
	fp := &fakePredictor{} // doesn't implement BatchPredictor
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)
	if mb := e.MaxBatchSupport(); mb != 1 {
		t.Errorf("MaxBatchSupport = %d, want 1", mb)
	}
}

func TestPredictorEngine_MaxBatchSupport_BatchPredictor(t *testing.T) {
	t.Parallel()
	fp := &fakeBatchPredictor{maxBatch: 8}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)
	if mb := e.MaxBatchSupport(); mb != 8 {
		t.Errorf("MaxBatchSupport = %d, want 8", mb)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// predictorEngine.Destroy
// ──────────────────────────────────────────────────────────────────────────

func TestPredictorEngine_Destroy(t *testing.T) {
	t.Parallel()
	fp := &fakePredictor{}
	e := newPredictorEngine(fp, vision.NoPrompt(), nil)
	e.Destroy()
	if fp.destroyed != 1 {
		t.Errorf("expected predictor.Destroy() called 1 time, got %d", fp.destroyed)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// convertDetections
// ──────────────────────────────────────────────────────────────────────────

func TestConvertDetections_Empty(t *testing.T) {
	t.Parallel()
	result := convertDetections(nil, func(int) string { return "" })
	if len(result) != 0 {
		t.Errorf("expected empty result, got %d", len(result))
	}
}

func TestConvertDetections_FillsClassName(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{ClassID: 10, Score: 0.8, Box: image.Rect(0, 0, 50, 50)},
	}
	nameMap := map[int]string{10: "person"}
	result := convertDetections(src, func(id int) string { return nameMap[id] })
	if len(result) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(result))
	}
	if result[0].ClassName != "person" {
		t.Errorf("ClassName = %q, want 'person'", result[0].ClassName)
	}
}

func TestConvertDetections_PreservesPreFilledClassName(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{ClassID: 10, ClassName: "already-filled", Score: 0.8},
	}
	result := convertDetections(src, func(int) string { return "should-not-call" })
	if result[0].ClassName != "already-filled" {
		t.Errorf("ClassName = %q, want 'already-filled'", result[0].ClassName)
	}
}

func TestConvertDetections_ConvertsKeyPoints(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{
			ClassID: 1, Score: 0.9,
			KeyPoints: []vision.KeyPoint{
				{X: 10, Y: 20, Score: 0.85},
				{X: 30, Y: 40, Score: 0.75},
			},
		},
	}
	result := convertDetections(src, func(int) string { return "" })
	if len(result[0].KeyPoints) != 2 {
		t.Fatalf("expected 2 keypoints, got %d", len(result[0].KeyPoints))
	}
	if result[0].KeyPoints[0] != (types.KeyPoint{X: 10, Y: 20, Score: 0.85}) {
		t.Errorf("KeyPoints[0] = %+v", result[0].KeyPoints[0])
	}
	if result[0].KeyPoints[1] != (types.KeyPoint{X: 30, Y: 40, Score: 0.75}) {
		t.Errorf("KeyPoints[1] = %+v", result[0].KeyPoints[1])
	}
}

func TestConvertDetections_NoKeyPoints(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{ClassID: 1, Score: 0.9, KeyPoints: nil},
	}
	result := convertDetections(src, func(int) string { return "" })
	if result[0].KeyPoints != nil {
		t.Errorf("expected nil KeyPoints, got %v", result[0].KeyPoints)
	}
}

func TestConvertDetections_ConvertsCorners(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{
			ClassID: 1, Score: 0.9,
			Corners: []vision.Corner{
				{X: 10, Y: 20},
				{X: 90, Y: 25},
				{X: 95, Y: 80},
				{X: 12, Y: 75},
			},
		},
	}
	result := convertDetections(src, func(int) string { return "" })
	if len(result[0].Corners) != 4 {
		t.Fatalf("expected 4 corners, got %d", len(result[0].Corners))
	}
	want := []types.Corner{{X: 10, Y: 20}, {X: 90, Y: 25}, {X: 95, Y: 80}, {X: 12, Y: 75}}
	for i := range want {
		if result[0].Corners[i] != want[i] {
			t.Errorf("Corners[%d] = %+v, want %+v", i, result[0].Corners[i], want[i])
		}
	}
}

func TestConvertDetections_NoCorners(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{ClassID: 1, Score: 0.9, Corners: nil},
	}
	result := convertDetections(src, func(int) string { return "" })
	if result[0].Corners != nil {
		t.Errorf("expected nil Corners, got %v", result[0].Corners)
	}
}

func TestConvertDetections_PreservesMask(t *testing.T) {
	t.Parallel()
	mask := image.NewGray(image.Rect(0, 0, 5, 5))
	src := []vision.Detection{
		{ClassID: 1, Score: 0.9, Mask: mask},
	}
	result := convertDetections(src, func(int) string { return "" })
	if result[0].Mask != mask {
		t.Errorf("Mask not preserved: got %v, want %v", result[0].Mask, mask)
	}
}

func TestConvertDetections_OrderPreserved(t *testing.T) {
	t.Parallel()
	src := []vision.Detection{
		{ClassID: 0, Score: 0.5},
		{ClassID: 1, Score: 0.6},
		{ClassID: 2, Score: 0.7},
	}
	result := convertDetections(src, func(int) string { return "" })
	for i, d := range result {
		if d.ClassID != i {
			t.Errorf("result[%d].ClassID = %d, want %d", i, d.ClassID, i)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────
// depthEngineAdapter
// ──────────────────────────────────────────────────────────────────────────

func TestDepthEngineAdapter_PredictDepth_Success(t *testing.T) {
	t.Parallel()
	fd := &fakeDepthPredictor{
		dm: &vision.DepthMap{
			Depth:      []float32{0.5, 0.6, 0.7},
			Confidence: []float32{0.9, 0.8, 0.7},
			Width:      3,
			Height:     1,
			MinDepth:   0.5,
			MaxDepth:   0.7,
		},
	}
	a := &depthEngineAdapter{p: fd}

	result, err := a.PredictDepth(newTestImage())
	if err != nil {
		t.Fatalf("PredictDepth returned error: %v", err)
	}
	if !reflect.DeepEqual(result.Depth, []float32{0.5, 0.6, 0.7}) {
		t.Errorf("Depth = %v", result.Depth)
	}
	if !reflect.DeepEqual(result.Confidence, []float32{0.9, 0.8, 0.7}) {
		t.Errorf("Confidence = %v", result.Confidence)
	}
	if result.Width != 3 || result.Height != 1 {
		t.Errorf("Width/Height = %d/%d", result.Width, result.Height)
	}
	if result.MinDepth != 0.5 || result.MaxDepth != 0.7 {
		t.Errorf("MinDepth/MaxDepth = %f/%f", result.MinDepth, result.MaxDepth)
	}
}

func TestDepthEngineAdapter_PredictDepth_PropagatesError(t *testing.T) {
	t.Parallel()
	fd := &fakeDepthPredictor{err: errors.New("depth failed")}
	a := &depthEngineAdapter{p: fd}

	result, err := a.PredictDepth(newTestImage())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !contains(err.Error(), "depth failed") {
		t.Errorf("expected 'depth failed', got: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil result on error")
	}
}

func TestDepthEngineAdapter_Destroy(t *testing.T) {
	t.Parallel()
	fd := &fakeDepthPredictor{}
	a := &depthEngineAdapter{p: fd}
	a.Destroy()
	if fd.destroyed != 1 {
		t.Errorf("expected depthPredictor.Destroy() called 1 time, got %d", fd.destroyed)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// helper: fakeBatchPredictor implements both Predictor and BatchPredictor
// ──────────────────────────────────────────────────────────────────────────

type fakeBatchPredictor struct {
	mu             sync.Mutex
	dets           []vision.Detection
	err            error
	destroyed      int
	maxBatch       int
	predictBatchFn func(imgs []image.Image, prompt vision.Prompt) ([][]vision.Detection, error)
}

func (p *fakeBatchPredictor) Predict(img image.Image, _ vision.Prompt) ([]vision.Detection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return p.dets, nil
}

func (p *fakeBatchPredictor) PredictBatch(imgs []image.Image, prompt vision.Prompt) ([][]vision.Detection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.predictBatchFn != nil {
		return p.predictBatchFn(imgs, prompt)
	}
	if p.err != nil {
		return nil, p.err
	}
	out := make([][]vision.Detection, len(imgs))
	for i := range out {
		out[i] = p.dets
	}
	return out, nil
}

func (p *fakeBatchPredictor) MaxBatch() int {
	return p.maxBatch
}

func (p *fakeBatchPredictor) Destroy() {
	p.mu.Lock()
	p.destroyed++
	p.mu.Unlock()
}
