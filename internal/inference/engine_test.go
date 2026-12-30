package inference

import (
	"errors"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// NewWorker default config
// ──────────────────────────────────────────────────────────────────────────

func TestNewWorker_DefaultConfig(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	cfg := DefaultWorkerConfig()
	w := NewWorker(engine, cfg)

	if w.maxBatch != 4 {
		t.Errorf("maxBatch = %d, want 4", w.maxBatch)
	}
	if w.batchTimeout != 10*time.Millisecond {
		t.Errorf("batchTimeout = %v, want 10ms", w.batchTimeout)
	}
	if w.predictTimeout != 30*time.Second {
		t.Errorf("predictTimeout = %v, want 30s", w.predictTimeout)
	}
	if cap(w.taskQueue) != 32 {
		t.Errorf("taskQueue capacity = %d, want 32", cap(w.taskQueue))
	}
}

func TestNewWorker_ZeroPredictTimeoutDefaults(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	cfg := &WorkerConfig{
		QueueSize:      8,
		MaxBatch:       2,
		BatchTimeout:   5 * time.Millisecond,
		PredictTimeout: 0, // zero -> should default to 30s
	}
	w := NewWorker(engine, cfg)
	if w.predictTimeout != 30*time.Second {
		t.Errorf("predictTimeout = %v, want 30s", w.predictTimeout)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Worker Submit / QueueDepth
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_Submit_Success(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	cfg := &WorkerConfig{QueueSize: 8, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond}
	w := NewWorker(engine, cfg)

	task := &types.InferenceTask{
		ChannelID: "ch1", FrameID: 1, ModelKey: "test",
		Image: newTestImage(),
	}
	err := w.Submit(task)
	if err != nil {
		t.Fatalf("Submit returned error: %v", err)
	}
	if depth := w.QueueDepth(); depth != 1 {
		t.Errorf("QueueDepth = %d, want 1", depth)
	}
}

func TestWorker_Submit_BacklogDropBehavior(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	cfg := &WorkerConfig{QueueSize: 2, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond}
	w := NewWorker(engine, cfg)

	// Fill queue with 2 tasks. queueLen=2 > queueSize/2=1, so drop-oldest runs.
	// The oldest is dropped and the new task is added, so queue stays at 2.
	task1 := &types.InferenceTask{ChannelID: "ch1", FrameID: 1, Image: newTestImage()}
	if err := w.Submit(task1); err != nil {
		t.Fatalf("first Submit returned error: %v", err)
	}
	task2 := &types.InferenceTask{ChannelID: "ch1", FrameID: 2, Image: newTestImage()}
	if err := w.Submit(task2); err != nil {
		t.Fatalf("second Submit returned error: %v", err)
	}
	// At this point queue has 2 items (fill capacity)
	if depth := w.QueueDepth(); depth != 2 {
		t.Fatalf("expected queue depth 2, got %d", depth)
	}

	// Third submit: queueLen=2 > 1, so drop-oldest runs (drops FrameID=1),
	// then adds new task. Queue stays at 2.
	task3 := &types.InferenceTask{ChannelID: "ch1", FrameID: 3, Image: newTestImage()}
	err := w.Submit(task3)
	if err != nil {
		t.Fatalf("third Submit returned error (oldest should be dropped): %v", err)
	}
	// Depth should still be 2 (oldest dropped, new added)
	if depth := w.QueueDepth(); depth != 2 {
		t.Errorf("expected queue depth 2 after drop+add, got %d", depth)
	}
}

func TestWorker_Submit_DropsOldestWhenBacklogged(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	// QueueSize=4, threshold is 4/2=2
	cfg := &WorkerConfig{QueueSize: 4, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond}
	w := NewWorker(engine, cfg)

	// Fill to threshold+1 to trigger drop-oldest behavior
	for i := 0; i < 3; i++ {
		task := &types.InferenceTask{ChannelID: "ch1", FrameID: int64(i), Image: newTestImage()}
		if err := w.Submit(task); err != nil {
			t.Fatalf("Submit #%d returned error: %v", i, err)
		}
	}
	// Queue should have 3 items
	if depth := w.QueueDepth(); depth != 3 {
		t.Errorf("expected depth 3 after filling, got %d", depth)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Worker Callbacks
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_RegisterCallback(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	called := 0
	var mu sync.Mutex
	w.RegisterCallback("ch1", func(r *types.InferenceResult) {
		mu.Lock()
		called++
		mu.Unlock()
	})

	val, ok := w.callbacks.Load("ch1")
	if !ok {
		t.Fatal("callback not found")
	}
	list := val.(*callbackList)
	list.mu.Lock()
	count := len(list.cbs)
	list.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 callback, got %d", count)
	}
}

func TestWorker_RegisterCallbackWithID_Upsert(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	// Register with ID
	w.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})

	val, ok := w.callbacks.Load("ch1")
	if !ok {
		t.Fatal("callback not found")
	}
	list := val.(*callbackList)
	list.mu.Lock()
	count := len(list.cbs)
	list.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 callback after register, got %d", count)
	}
}

func TestWorker_RegisterCallbackWithID_UpsertReplaces(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	// Register twice with same ID; second should replace the first
	w.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})
	w.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})

	val, ok := w.callbacks.Load("ch1")
	if !ok {
		t.Fatal("callback not found")
	}
	list := val.(*callbackList)
	list.mu.Lock()
	count := len(list.cbs)
	list.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 callback after upsert, got %d", count)
	}

	// sendResult is synchronous, so the second callback runs inline
	result := &types.InferenceResult{ChannelID: "ch1"}
	w.sendResult(result)
}

func TestWorker_UnregisterCallback(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	w.RegisterCallback("ch1", func(r *types.InferenceResult) {})
	w.UnregisterCallback("ch1")

	if _, ok := w.callbacks.Load("ch1"); ok {
		t.Errorf("expected callback to be unregistered")
	}
}

func TestWorker_UnregisterCallbackByID(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	w.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})
	w.RegisterCallbackWithID("ch1", "cb-2", func(r *types.InferenceResult) {})
	w.UnregisterCallbackByID("ch1", "cb-1")

	val, ok := w.callbacks.Load("ch1")
	if !ok {
		t.Fatal("expected remaining callback after partial unregister")
	}
	list := val.(*callbackList)
	list.mu.Lock()
	count := len(list.cbs)
	list.mu.Unlock()
	if count != 1 {
		t.Errorf("expected 1 callback after unregister, got %d", count)
	}
}

func TestWorker_UnregisterCallbackByID_RemovesEmptyList(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	w.RegisterCallbackWithID("ch1", "cb-1", func(r *types.InferenceResult) {})
	w.UnregisterCallbackByID("ch1", "cb-1")

	if _, ok := w.callbacks.Load("ch1"); ok {
		t.Errorf("expected empty callback list to be removed from sync.Map")
	}
}

func TestWorker_UnregisterCallbackByID_NonExistent(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())
	// Should not panic
	w.UnregisterCallbackByID("ch1", "non-existent")
}

// ──────────────────────────────────────────────────────────────────────────
// Worker sendResult
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_sendResult_InvokesCallbacks(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	callCh := make(chan *types.InferenceResult, 1)
	w.RegisterCallback("ch1", func(r *types.InferenceResult) {
		callCh <- r
	})

	result := &types.InferenceResult{ChannelID: "ch1", FrameID: 42}
	w.sendResult(result)

	select {
	case received := <-callCh:
		if received.FrameID != 42 {
			t.Errorf("FrameID = %d, want 42", received.FrameID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for callback invocation")
	}
}

func TestWorker_sendResult_ResultInQueue(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	result := &types.InferenceResult{ChannelID: "ch1", FrameID: 1}
	w.sendResult(result)

	select {
	case r := <-w.resultQueue:
		if r.FrameID != 1 {
			t.Errorf("FrameID = %d, want 1", r.FrameID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected result in result queue")
	}
}

func TestWorker_sendResult_CallbackPanicRecovery(t *testing.T) {
	t.Parallel()
	w := NewWorker(&fakeEngine{}, DefaultWorkerConfig())

	// Register a callback that panics
	w.RegisterCallback("ch1", func(r *types.InferenceResult) {
		panic("callback panic")
	})

	result := &types.InferenceResult{ChannelID: "ch1", FrameID: 1}
	// Should not panic despite callback panic
	w.sendResult(result)
}

// ──────────────────────────────────────────────────────────────────────────
// Worker safePredict
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_safePredict_Success(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{
		dets: []*types.Detection{{ClassID: 1, ClassName: "cat"}},
	}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	dets, err := w.safePredict(newTestImage())
	if err != nil {
		t.Fatalf("safePredict returned error: %v", err)
	}
	if len(dets) != 1 || dets[0].ClassName != "cat" {
		t.Errorf("unexpected detections: %+v", dets)
	}
}

func TestWorker_safePredict_PropagatesEngineError(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{err: errors.New("engine error")}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	dets, err := w.safePredict(newTestImage())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !contains(err.Error(), "engine error") {
		t.Errorf("expected 'engine error', got: %v", err)
	}
	if dets != nil {
		t.Errorf("expected nil detections on error")
	}
}

func TestWorker_safePredict_RecoversPanic(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{
		predictFn: func(img image.Image) ([]*types.Detection, error) {
			panic("onnx crash")
		},
	}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	dets, err := w.safePredict(newTestImage())
	if err == nil {
		t.Fatal("expected panic error, got nil")
	}
	if !contains(err.Error(), "panic") {
		t.Errorf("expected panic error, got: %v", err)
	}
	if dets != nil {
		t.Errorf("expected nil detections after panic")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Worker safePredictBatch
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_safePredictBatch_Success(t *testing.T) {
	t.Parallel()
	engine := &fakeBatchEngine{
		fakeEngine: &fakeEngine{},
		batchDets: [][]*types.Detection{
			{{ClassID: 1}},
			{{ClassID: 2}},
		},
	}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	dets, err := w.safePredictBatch(engine, []image.Image{newTestImage(), newTestImage()})
	if err != nil {
		t.Fatalf("safePredictBatch returned error: %v", err)
	}
	if len(dets) != 2 {
		t.Fatalf("expected 2 batch results, got %d", len(dets))
	}
	if len(dets[0]) != 1 || dets[0][0].ClassID != 1 {
		t.Errorf("unexpected batch result[0]: %+v", dets[0])
	}
}

func TestWorker_safePredictBatch_RecoversPanic(t *testing.T) {
	t.Parallel()
	engine := &fakeBatchEngine{
		fakeEngine: &fakeEngine{},
	}
	// Override PredictBatch to panic
	engine.batchErr = nil // clear error
	// We can't easily override a method on fakeBatchEngine to panic.
	// Instead test that the safePredictBatch goroutine recovers from engine.PredictBatch panic.
	// Use an engine whose PredictBatch panics.
	panickingEngine := &panickingBatchEngine{}
	w := NewWorker(panickingEngine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	dets, err := w.safePredictBatch(panickingEngine, []image.Image{newTestImage()})
	if err == nil {
		t.Fatal("expected panic error, got nil")
	}
	if !contains(err.Error(), "panic") {
		t.Errorf("expected panic error, got: %v", err)
	}
	if dets != nil {
		t.Errorf("expected nil detections after panic")
	}
}

// panickingBatchEngine panics on PredictBatch
type panickingBatchEngine struct{}

func (e *panickingBatchEngine) Predict(img image.Image) ([]*types.Detection, error) {
	return nil, nil
}
func (e *panickingBatchEngine) PredictBatch(imgs []image.Image) ([][]*types.Detection, error) {
	panic("batch panic")
}
func (e *panickingBatchEngine) Destroy()             {}
func (e *panickingBatchEngine) MaxBatchSupport() int { return 8 }

// ──────────────────────────────────────────────────────────────────────────
// Worker processBatch (single task)
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_processBatch_SingleTask(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{
		dets: []*types.Detection{{ClassID: 1, Score: 0.95}},
	}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	task := &types.InferenceTask{
		ChannelID: "ch-test", FrameID: 100, ModelKey: "model-a",
		Image: newTestImage(),
	}

	w.processBatch([]*types.InferenceTask{task})

	// Verify result in queue
	select {
	case result := <-w.resultQueue:
		if result.ChannelID != "ch-test" {
			t.Errorf("ChannelID = %q, want 'ch-test'", result.ChannelID)
		}
		if result.FrameID != 100 {
			t.Errorf("FrameID = %d, want 100", result.FrameID)
		}
		if result.Error != nil {
			t.Errorf("unexpected error: %v", result.Error)
		}
		if len(result.Detections) != 1 {
			t.Errorf("expected 1 detection, got %d", len(result.Detections))
		}
		if result.FrameWidth == 0 || result.FrameHeight == 0 {
			t.Errorf("expected non-zero frame dimensions, got %dx%d", result.FrameWidth, result.FrameHeight)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for result")
	}

	// Verify engine.Predict was called
	if engine.predictCount() != 1 {
		t.Errorf("expected 1 Predict call, got %d", engine.predictCount())
	}
}

func TestWorker_processBatch_NilImage(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	task := &types.InferenceTask{
		ChannelID: "ch-nil", FrameID: 99, ModelKey: "model-a",
		// Image == nil
	}

	w.processBatch([]*types.InferenceTask{task})

	select {
	case result := <-w.resultQueue:
		if result.Error == nil {
			t.Errorf("expected 'empty frame' error for nil image")
		} else if !contains(result.Error.Error(), "empty frame") {
			t.Errorf("expected 'empty frame' error, got: %v", result.Error)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for result")
	}
}

func TestWorker_processBatch_InvokesCallback(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{
		dets: []*types.Detection{{ClassID: 1}},
	}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	callCh := make(chan *types.InferenceResult, 1)
	w.RegisterCallback("ch-cb", func(r *types.InferenceResult) {
		callCh <- r
	})

	task := &types.InferenceTask{
		ChannelID: "ch-cb", FrameID: 5, Image: newTestImage(),
	}
	w.processBatch([]*types.InferenceTask{task})

	select {
	case result := <-callCh:
		if result.FrameID != 5 {
			t.Errorf("FrameID = %d, want 5", result.FrameID)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for callback")
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Worker processBatchWithEngine
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_processBatchWithEngine_Success(t *testing.T) {
	t.Parallel()
	fakeEng := &fakeBatchEngine{
		fakeEngine: &fakeEngine{},
		batchDets: [][]*types.Detection{
			{{ClassID: 1, Score: 0.9}},
			{{ClassID: 2, Score: 0.8}},
		},
	}
	w := NewWorker(fakeEng, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	tasks := []*types.InferenceTask{
		{ChannelID: "ch1", FrameID: 1, Image: newTestImage()},
		{ChannelID: "ch1", FrameID: 2, Image: newTestImage()},
	}

	ok := w.processBatchWithEngine(fakeEng, tasks)
	if !ok {
		t.Fatal("processBatchWithEngine returned false, expected true")
	}

	// Should have 2 results
	for i := 0; i < 2; i++ {
		select {
		case result := <-w.resultQueue:
			if result.Error != nil {
				t.Errorf("result %d had error: %v", i, result.Error)
			}
		case <-time.After(100 * time.Millisecond):
			t.Fatal("timeout waiting for result")
		}
	}
}

func TestWorker_processBatchWithEngine_ResultCountMismatch(t *testing.T) {
	t.Parallel()
	fakeEng := &fakeBatchEngine{
		fakeEngine: &fakeEngine{},
		// Return only 1 result for 2 tasks -> mismatch
		batchDets: [][]*types.Detection{{{ClassID: 1}}},
	}
	w := NewWorker(fakeEng, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	tasks := []*types.InferenceTask{
		{ChannelID: "ch1", FrameID: 1, Image: newTestImage()},
		{ChannelID: "ch1", FrameID: 2, Image: newTestImage()},
	}

	ok := w.processBatchWithEngine(fakeEng, tasks)
	if ok {
		t.Fatal("expected false due to result count mismatch")
	}
}

func TestWorker_processBatchWithEngine_TooFewValidTasks(t *testing.T) {
	t.Parallel()
	fakeEng := &fakeBatchEngine{fakeEngine: &fakeEngine{}}
	w := NewWorker(fakeEng, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	// Only 1 valid image task -> batch engine should not be used
	tasks := []*types.InferenceTask{
		{ChannelID: "ch1", FrameID: 1, Image: newTestImage()},
	}

	ok := w.processBatchWithEngine(fakeEng, tasks)
	if ok {
		t.Fatal("expected false for <2 valid tasks")
	}
}

func TestWorker_processBatchWithEngine_NilImageOnly(t *testing.T) {
	t.Parallel()
	fakeEng := &fakeBatchEngine{fakeEngine: &fakeEngine{}}
	w := NewWorker(fakeEng, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	tasks := []*types.InferenceTask{
		{ChannelID: "ch1", FrameID: 1}, // no image
		{ChannelID: "ch1", FrameID: 2}, // no image
	}

	ok := w.processBatchWithEngine(fakeEng, tasks)
	if ok {
		t.Fatal("expected false when all tasks have nil image")
	}
}

func TestWorker_processBatchWithEngine_MixedNilAndValid(t *testing.T) {
	t.Parallel()
	fakeEng := &fakeBatchEngine{
		fakeEngine: &fakeEngine{},
		batchDets: [][]*types.Detection{
			{{ClassID: 1}},
			{{ClassID: 2}},
		},
	}
	w := NewWorker(fakeEng, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	tasks := []*types.InferenceTask{
		{ChannelID: "ch1", FrameID: 1, Image: newTestImage()}, // valid
		{ChannelID: "ch1", FrameID: 2},                        // nil image
		{ChannelID: "ch1", FrameID: 3, Image: newTestImage()}, // valid
	}

	ok := w.processBatchWithEngine(fakeEng, tasks)
	if !ok {
		t.Fatal("expected true for mixed batch")
	}

	// Should have 3 results (2 valid + 1 nil-image error)
	for i := 0; i < 3; i++ {
		select {
		case result := <-w.resultQueue:
			if result.FrameID == 2 {
				// nil-image task should have error
				if result.Error == nil {
					t.Errorf("nil-image task should have 'empty frame' error")
				}
			} else {
				if result.Error != nil {
					t.Errorf("valid task had error: %v", result.Error)
				}
			}
		case <-time.After(100 * time.Millisecond):
			t.Fatal("timeout waiting for result")
		}
	}
}

// ──────────────────────────────────────────────────────────────────────────
// shouldDisableBatchInference
// ──────────────────────────────────────────────────────────────────────────

func TestShouldDisableBatchInference(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
		{
			name: "unrelated error",
			err:  errors.New("some other error"),
			want: false,
		},
		{
			name: "batch dimension mismatch",
			err:  errors.New("Got invalid dimensions for input images: Expected: 1, Got: 2, index: 0"),
			want: true,
		},
		{
			name: "batch mismatch with additional context",
			err:  errors.New("some prefix: Got invalid dimensions for input images: Expected: 1, Got: 3, index: 0 - shape mismatch"),
			want: true,
		},
		{
			name: "missing 'index: 0'",
			err:  errors.New("Got invalid dimensions for input images: Expected: 1, Got: 2"),
			want: false,
		},
		{
			name: "missing 'Expected: 1'",
			err:  errors.New("Got invalid dimensions for input images: index: 0"),
			want: false,
		},
		{
			name: "missing 'Got invalid dimensions for input'",
			err:  errors.New("Expected: 1, Got: 2, index: 0"),
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldDisableBatchInference(tt.err)
			if got != tt.want {
				t.Errorf("shouldDisableBatchInference(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────
// Worker nil-image handling in processBatch (via single-task fallback)
// ──────────────────────────────────────────────────────────────────────────

func TestWorker_processBatch_NilImageDoesNotPanic(t *testing.T) {
	t.Parallel()
	engine := &fakeEngine{}
	w := NewWorker(engine, &WorkerConfig{QueueSize: 8, PredictTimeout: 5 * time.Second})

	// Both Image==nil && Frame==nil
	task := &types.InferenceTask{
		ChannelID: "ch-panic", FrameID: 0,
	}

	// Should not panic
	w.processBatch([]*types.InferenceTask{task})

	select {
	case result := <-w.resultQueue:
		if result.Error == nil {
			t.Errorf("expected error for nil image")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timeout waiting for result")
	}
}
