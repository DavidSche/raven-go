package inference

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/DavidSche/raven-onnxruntime/vision/manifest"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/clock"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/types"
)

func monotonicNow() int64 { return clock.Now() }

type Engine interface {
	Predict(img image.Image) ([]*types.Detection, error)
	Destroy()
	MaxBatchSupport() int
}

type callbackEntry struct {
	id string
	fn func(*types.InferenceResult)
}

type callbackList struct {
	mu  sync.Mutex
	cbs []callbackEntry
}

type BatchEngine interface {
	Engine
	PredictBatch(imgs []image.Image) ([][]*types.Detection, error)
}

type Detector interface {
	Detect(img image.Image) ([]*types.Detection, error)
	Close()
}

type Worker struct {
	engine         Engine
	taskQueue      chan *types.InferenceTask
	resultQueue    chan *types.InferenceResult
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	maxBatch       int
	batchTimeout   time.Duration
	predictTimeout time.Duration
	callbacks      sync.Map
	frameCount     int64
	logInterval    int64
	queueSize      int
	dropCount      int64
	dropMu         sync.Mutex
	batchDisabled  bool
	notifier       WorkerNotifier
	log            *zap.SugaredLogger
}

type WorkerNotifier interface {
	InferenceTimeout(scenarioID, message string, meta map[string]any)
	InferenceWorkerPanic(scenarioID, message string, meta map[string]any)
}

type WorkerConfig struct {
	QueueSize      int
	MaxBatch       int
	BatchTimeout   time.Duration
	PredictTimeout time.Duration
}

func DefaultWorkerConfig() *WorkerConfig {
	return &WorkerConfig{
		QueueSize:      32,
		MaxBatch:       4,
		BatchTimeout:   10 * time.Millisecond,
		PredictTimeout: 30 * time.Second,
	}
}

func NewWorker(engine Engine, cfg *WorkerConfig) *Worker {
	ctx, cancel := context.WithCancel(context.Background())
	predictTimeout := cfg.PredictTimeout
	if predictTimeout <= 0 {
		predictTimeout = 30 * time.Second
	}
	return &Worker{
		engine:         engine,
		taskQueue:      make(chan *types.InferenceTask, cfg.QueueSize),
		resultQueue:    make(chan *types.InferenceResult, cfg.QueueSize),
		ctx:            ctx,
		cancel:         cancel,
		maxBatch:       cfg.MaxBatch,
		batchTimeout:   cfg.BatchTimeout,
		predictTimeout: predictTimeout,
		logInterval:    60,
		queueSize:      cfg.QueueSize,
		log: logger.With(
			zap.String("component", "inference_worker"),
		),
	}
}

func (w *Worker) SetNotifier(n WorkerNotifier) { w.notifier = n }

func (w *Worker) Start() {
	w.wg.Add(1)
	go w.processLoop()
}

func (w *Worker) Stop() {
	w.cancel()
	w.wg.Wait()
	close(w.taskQueue)
	for {
		select {
		case result, ok := <-w.resultQueue:
			if !ok {
				goto drained
			}
			types.ReleaseInferenceResult(result)
		default:
			goto drained
		}
	}
drained:
	close(w.resultQueue)
}

func (w *Worker) Submit(task *types.InferenceTask) error {
	queueLen := len(w.taskQueue)
	if queueLen > w.queueSize/2 {
		select {
		case old := <-w.taskQueue:
			w.dropMu.Lock()
			w.dropCount++
			dropCount := w.dropCount
			w.dropMu.Unlock()
			metrics.RecordFrameDrop(old.ChannelID, "worker_drop_oldest")
			if dropCount%100 == 0 {
				w.log.Debugw("queue backlog, oldest frame dropped",
					"queueLen", queueLen,
					"queueSize", w.queueSize,
					"droppedFrameID", old.FrameID,
					"newFrameID", task.FrameID,
					"totalDropped", dropCount,
				)
			}
		default:
		}
	}

	select {
	case w.taskQueue <- task:
		return nil
	default:
		w.dropMu.Lock()
		w.dropCount++
		w.dropMu.Unlock()
		metrics.RecordFrameDrop(task.ChannelID, "worker_full")
		return fmt.Errorf("task queue full")
	}
}

func (w *Worker) QueueDepth() int { return len(w.taskQueue) }

func (w *Worker) RegisterCallback(channelID string, callback func(*types.InferenceResult)) {
	w.RegisterCallbackWithID(channelID, channelID, callback)
}

func (w *Worker) RegisterCallbackWithID(channelID string, callbackID string, callback func(*types.InferenceResult)) {
	val, _ := w.callbacks.LoadOrStore(channelID, &callbackList{})
	list := val.(*callbackList)
	list.mu.Lock()
	for i, cb := range list.cbs {
		if cb.id == callbackID {
			list.cbs[i].fn = callback
			list.mu.Unlock()
			return
		}
	}
	list.cbs = append(list.cbs, callbackEntry{id: callbackID, fn: callback})
	list.mu.Unlock()
}

func (w *Worker) UnregisterCallback(channelID string) {
	w.callbacks.Delete(channelID)
}

func (w *Worker) UnregisterCallbackByID(channelID string, callbackID string) {
	val, ok := w.callbacks.Load(channelID)
	if !ok {
		return
	}
	list := val.(*callbackList)
	list.mu.Lock()
	for i, cb := range list.cbs {
		if cb.id == callbackID {
			list.cbs = append(list.cbs[:i], list.cbs[i+1:]...)
			break
		}
	}
	if len(list.cbs) == 0 {
		w.callbacks.Delete(channelID)
	}
	list.mu.Unlock()
}

func (w *Worker) processLoop() {
	defer w.wg.Done()

	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					w.log.Errorw("worker processLoop panic, will restart", "error", r)
					if w.notifier != nil {
						w.notifier.InferenceWorkerPanic("", fmt.Sprintf("inference worker panic: %v", r), map[string]any{"panic": fmt.Sprintf("%v", r)})
					}
				}
			}()

			batch := make([]*types.InferenceTask, 0, w.maxBatch)
			timer := time.NewTimer(w.batchTimeout)
			defer timer.Stop()

			for {
				select {
				case <-w.ctx.Done():
					if len(batch) > 0 {
						w.processBatch(batch)
					}
					return

				case task, ok := <-w.taskQueue:
					if !ok {
						return
					}
					batch = append(batch, task)
					if len(batch) >= w.maxBatch {
						w.processBatch(batch)
						batch = batch[:0]
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
						timer.Reset(w.batchTimeout)
					}

				case <-timer.C:
					if len(batch) > 0 {
						w.processBatch(batch)
						batch = batch[:0]
					}
					timer.Reset(w.batchTimeout)
				}
			}
		}()

		select {
		case <-w.ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *Worker) processBatch(tasks []*types.InferenceTask) {
	if _, isAnomaly := w.engine.(AnomalyTaskPredictor); isAnomaly {
		for _, task := range tasks {
			w.processAnomalyTask(task)
		}
		return
	}

	if len(tasks) > 1 && !w.batchDisabled {
		if batchEngine, ok := w.engine.(BatchEngine); ok {
			if w.processBatchWithEngine(batchEngine, tasks) {
				return
			}
		}
	}

	for _, task := range tasks {
		start := time.Now()

		if task.Image == nil && task.Frame == nil {
			w.log.Warnw("empty frame in inference task", "channelID", task.ChannelID, "frameID", task.FrameID)
			r := types.AcquireInferenceResult()
			r.ChannelID = task.ChannelID
			r.FrameID = task.FrameID
			r.ModelKey = task.ModelKey
			r.TaskType = task.TaskType
			r.StreamPTS = task.StreamPTS
			r.Error = fmt.Errorf("empty frame")
			r.Timestamp = time.Now()
			w.sendResult(r)
			continue
		}

		var img image.Image
		if task.Image != nil {
			img = task.Image
		}

		detections, err := w.safePredict(img)
		elapsed := time.Since(start)

		w.frameCount++
		if err != nil {
			w.log.Warnw("inference prediction failed",
				"channelID", task.ChannelID,
				"frameID", task.FrameID,
				"error", err,
			)
		} else if w.frameCount%w.logInterval == 0 {
			w.log.Debugw("inference result",
				"channelID", task.ChannelID,
				"frameID", task.FrameID,
				"detectionCount", len(detections),
				"elapsed", elapsed.String(),
			)
		}

		frameWidth, frameHeight := 0, 0
		if img != nil {
			bounds := img.Bounds()
			frameWidth = bounds.Dx()
			frameHeight = bounds.Dy()
		}

		result := types.AcquireInferenceResult()
		result.ChannelID = task.ChannelID
		result.FrameID = task.FrameID
		result.ModelKey = task.ModelKey
		result.TaskType = task.TaskType
		result.Detections = detections
		result.ProcessTime = elapsed
		result.Timestamp = time.Now()
		result.FrameCaptureTime = task.CaptureTime
		result.StreamPTS = task.StreamPTS
		result.Error = err
		result.FrameWidth = frameWidth
		result.FrameHeight = frameHeight
		result.ROIOffset = task.ROIOffset
		result.IsROI = task.IsROI
		result.ROITrackID = task.ROITrackID

		w.sendResult(result)
	}
}

func (w *Worker) processAnomalyTask(task *types.InferenceTask) {
	if task == nil {
		return
	}
	inferenceStart := monotonicNow()
	start := time.Now()
	prediction, err := w.safePredictAnomaly(task)
	inferenceEnd := monotonicNow()
	elapsed := time.Since(start)

	w.frameCount++
	if errors.Is(err, ErrEngineDegraded) {
		w.log.Debugw("anomaly inference skipped: engine degraded (reload model to recover)",
			"channelID", task.ChannelID, "frameID", task.FrameID)
	} else if err != nil {
		w.log.Warnw("anomaly inference failed",
			"channelID", task.ChannelID,
			"frameID", task.FrameID,
			"error", err,
		)
	} else if w.frameCount%w.logInterval == 0 {
		regionCount := 0
		if prediction != nil && prediction.Summary != nil {
			regionCount = prediction.Summary.RegionCount
		}
		w.log.Debugw("anomaly inference result",
			"channelID", task.ChannelID,
			"frameID", task.FrameID,
			"regionCount", regionCount,
			"elapsed", elapsed.String(),
		)
	}

	frameWidth, frameHeight := 0, 0
	if task.Image != nil {
		bounds := task.Image.Bounds()
		frameWidth = bounds.Dx()
		frameHeight = bounds.Dy()
	}

	result := types.AcquireInferenceResult()
	result.ChannelID = task.ChannelID
	result.FrameID = task.FrameID
	result.ModelKey = task.ModelKey
	result.TaskType = task.TaskType
	result.ProcessTime = elapsed
	result.Timestamp = time.Now()
	result.FrameCaptureTime = task.CaptureTime
	result.StreamPTS = task.StreamPTS
	result.Error = err
	result.FrameWidth = frameWidth
	result.FrameHeight = frameHeight
	if prediction != nil {
		result.Detections = prediction.Detections
		result.Anomaly = prediction.Summary
		summary := prediction.Summary
		summary.Timeline.FrameReceivedMonotonicNS = task.AnomalyFrameReceivedMonotonicNS
		summary.Timeline.DecodeMonotonicNS = task.AnomalyDecodeMonotonicNS
		summary.Timeline.EnqueueMonotonicNS = task.AnomalyEnqueueMonotonicNS
		summary.Timeline.InferenceStartMonotonicNS = inferenceStart
		summary.Timeline.InferenceEndMonotonicNS = inferenceEnd
		summary.Timeline.DecisionMonotonicNS = monotonicNow()
		summary.Timeline.DecodeLatencyMS = durationDeltaMS(task.AnomalyFrameReceivedMonotonicNS, task.AnomalyDecodeMonotonicNS)
		summary.Timeline.DecodeToEnqueueMS = durationDeltaMS(task.AnomalyDecodeMonotonicNS, task.AnomalyEnqueueMonotonicNS)
		summary.Timeline.QueueWaitMS = durationDeltaMS(task.AnomalyEnqueueMonotonicNS, inferenceStart)
	}

	w.sendResult(result)
}

func durationDeltaMS(from, to int64) *float64 {
	if from == 0 || to < from {
		return nil
	}
	ms := float64(to-from) / float64(time.Millisecond)
	return &ms
}

func (w *Worker) safePredictAnomaly(task *types.InferenceTask) (prediction *AnomalyPrediction, err error) {
	if engineDegraded(w.engine) {
		// 引擎已因超时隔离：不再启动新的 native 调用（GO-02）。
		return nil, ErrEngineDegraded
	}
	engine, ok := w.engine.(AnomalyTaskPredictor)
	if !ok {
		return nil, fmt.Errorf("engine does not implement the anomaly task contract")
	}

	type result struct {
		prediction *AnomalyPrediction
		err        error
	}
	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{nil, fmt.Errorf("anomaly inference panic: %v", r)}
			}
		}()
		p, e := engine.PredictAnomalyTask(task)
		ch <- result{p, e}
	}()

	if r, ok := awaitResult(ch, w.predictTimeout); ok {
		return r.prediction, r.err
	} else {
		// GO-02: 超时后 native 调用仍在 session 内执行 → 隔离引擎，
		// 禁止后续帧并发进入同一 session。
		markEngineDegraded(w.engine, "anomaly predict timeout")
		w.log.Errorw("anomaly inference timeout",
			"channelID", task.ChannelID,
			"frameID", task.FrameID,
			"timeout", w.predictTimeout.String(),
		)
		if w.notifier != nil {
			w.notifier.InferenceTimeout("", fmt.Sprintf("anomaly inference timeout after %s", w.predictTimeout.String()), map[string]any{"timeout": w.predictTimeout.String()})
		}
		return nil, fmt.Errorf("anomaly inference timeout after %s", w.predictTimeout.String())
	}
}

func (w *Worker) safePredict(img image.Image) (detections []*types.Detection, err error) {
	if engineDegraded(w.engine) {
		return nil, ErrEngineDegraded
	}
	type result struct {
		dets []*types.Detection
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{nil, fmt.Errorf("inference panic: %v", r)}
			}
		}()
		dets, e := w.engine.Predict(img)
		ch <- result{dets, e}
	}()

	if r, ok := awaitResult(ch, w.predictTimeout); ok {
		return r.dets, r.err
	} else {
		// GO-02: 放弃等待后 native 调用仍在跑，必须先隔离引擎再进入下一帧。
		markEngineDegraded(w.engine, "predict timeout")
		w.log.Errorw("inference timeout - possible CUDA/ONNX hang",
			"channelID", "unknown",
			"timeout", w.predictTimeout.String(),
		)
		if w.notifier != nil {
			w.notifier.InferenceTimeout("", fmt.Sprintf("inference timeout after %s, possible ONNX hang", w.predictTimeout.String()), map[string]any{"timeout": w.predictTimeout.String()})
		}
		return nil, fmt.Errorf("inference timeout after %s, possible ONNX hang", w.predictTimeout.String())
	}
}

func (w *Worker) safePredictBatch(engine BatchEngine, imgs []image.Image) (detections [][]*types.Detection, err error) {
	if engineDegraded(engine) {
		return nil, ErrEngineDegraded
	}
	type result struct {
		dets [][]*types.Detection
		err  error
	}

	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{nil, fmt.Errorf("batch inference panic: %v", r)}
			}
		}()
		dets, e := engine.PredictBatch(imgs)
		ch <- result{dets, e}
	}()

	if r, ok := awaitResult(ch, w.predictTimeout); ok {
		return r.dets, r.err
	} else {
		markEngineDegraded(engine, "batch predict timeout")
		w.log.Errorw("batch inference timeout - possible CUDA/ONNX hang",
			"batchSize", len(imgs),
			"timeout", w.predictTimeout.String(),
		)
		return nil, fmt.Errorf("batch inference timeout after %s, possible ONNX hang", w.predictTimeout.String())
	}
}

// awaitResult 等待推理结果或超时。
// 使用可停止的 time.Timer（而非每帧 time.After）：正常路径下不残留待触发的定时器对象，
// 避免高帧率场景中定时器堆积与 GC 压力。
func awaitResult[T any](ch <-chan T, timeout time.Duration) (T, bool) {
	var zero T
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case v := <-ch:
		return v, true
	case <-timer.C:
		return zero, false
	}
}

func (w *Worker) sendResult(result *types.InferenceResult) {
	if v, ok := w.callbacks.Load(result.ChannelID); ok {
		list := v.(*callbackList)
		list.mu.Lock()
		cbs := make([]callbackEntry, len(list.cbs))
		copy(cbs, list.cbs)
		list.mu.Unlock()
		for _, cb := range cbs {
			if cb.fn != nil {
				func() {
					defer func() {
						if r := recover(); r != nil {
							w.log.Errorw("inference callback panic", "callbackID", cb.id, "channelID", result.ChannelID, "error", r)
						}
					}()
					cb.fn(result)
				}()
			}
		}
	}
	select {
	case w.resultQueue <- result:
	default:
		types.ReleaseInferenceResult(result)
	}
}

func (w *Worker) GetResultQueue() <-chan *types.InferenceResult {
	return w.resultQueue
}

func shouldDisableBatchInference(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Got invalid dimensions for input") &&
		strings.Contains(msg, "index: 0") &&
		strings.Contains(msg, "Expected: 1")
}

type ModelTypeInfo struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Task        string `json:"task"`
	Description string `json:"description"`
}

func ModelTypeList() []ModelTypeInfo {
	metas := RegisteredModelMetas()
	out := make([]ModelTypeInfo, 0, len(metas))
	for _, m := range metas {
		out = append(out, ModelTypeInfo{
			Value:       m.Value,
			Label:       m.Label,
			Task:        m.Task,
			Description: m.Description,
		})
	}
	return out
}

func InferTaskFromType(modelType string) string {
	for _, mt := range ModelTypeList() {
		if mt.Value == modelType {
			return mt.Task
		}
	}
	t := strings.ToLower(modelType)
	if t == "efficientad" || t == "efficient-ad" || t == "padim" || t == "patchcore" {
		return "anomaly"
	}
	if strings.Contains(t, "seg") || strings.Contains(t, "segmentation") {
		return "segmentation"
	}
	if strings.Contains(t, "pose") {
		return "pose"
	}
	if strings.Contains(t, "classify") || strings.Contains(t, "cls") {
		return "classify"
	}
	if strings.Contains(t, "obb") {
		return "obb"
	}
	if strings.Contains(t, "ltdetr") || strings.Contains(t, "dfine") {
		return "detect"
	}
	if strings.Contains(t, "groundingdino") || strings.Contains(t, "gdino") {
		return "detect"
	}
	if strings.Contains(t, "grounded-sam") || strings.Contains(t, "groundedsam") {
		return "segmentation"
	}
	if strings.Contains(t, "sam3") || strings.Contains(t, "sam2") {
		return "segmentation"
	}
	if strings.Contains(t, "depth") {
		return "depth"
	}
	return "detect"
}

func NewEngineFromConfigWithGlobal(cfg *config.ModelConfig, useCUDA bool, onnxLibPath string) (Engine, error) {
	return NewEngineFromConfigWithGlobalEP(cfg, useCUDA, false, onnxLibPath)
}

func NewEngineFromConfigWithGlobalEP(cfg *config.ModelConfig, useCUDA, useCoreML bool, onnxLibPath string) (Engine, error) {
	resolved := *cfg
	resolved.UseCUDA = &useCUDA
	resolved.UseCoreML = &useCoreML
	resolved.OnnxLibPath = onnxLibPath
	return NewEngineFromConfig(&resolved)
}

func NewEngineFromConfig(cfg *config.ModelConfig) (Engine, error) {
	log := logger.With(
		zap.String("component", "inference_engine"),
		zap.String("modelType", cfg.Type),
		zap.String("modelPath", cfg.ModelPath),
	)

	log.Infow("creating inference engine")

	if cfg.OnnxLibPath != "" {
		if _, err := os.Stat(cfg.OnnxLibPath); os.IsNotExist(err) {
			return nil, fmt.Errorf("ONNX Runtime DLL not found: %s", cfg.OnnxLibPath)
		}
	}
	if cfg.ModelPath != "" {
		if _, err := os.Stat(cfg.ModelPath); os.IsNotExist(err) {
			return nil, fmt.Errorf("model path not found: %s", cfg.ModelPath)
		}
	}

	effectiveType := cfg.Type
	if effectiveType == "" || strings.EqualFold(effectiveType, "auto") {
		if m, err := manifest.Load(cfg.ModelPath); err == nil && m.ModelType != "" {
			effectiveType = m.ModelType
			log.Infow("model type resolved from manifest.json",
				"originalType", cfg.Type,
				"resolvedType", effectiveType,
			)
		} else if effectiveType == "" {
			return nil, fmt.Errorf("model type is empty and no manifest.json found at %s", cfg.ModelPath)
		}
	}

	if factory, ok := lookupAnomalyPredictor(effectiveType); ok {
		predictor, err := factory(cfg)
		if err != nil {
			log.Errorw("anomaly engine creation failed", "error", err, "modelType", effectiveType, "modelPath", cfg.ModelPath, "onnxLibPath", cfg.OnnxLibPath)
			return nil, fmt.Errorf("failed to create anomaly inference engine (type=%s): %w", effectiveType, err)
		}
		engine, ok := predictor.(AnomalyEngine)
		if !ok {
			return nil, fmt.Errorf("anomaly predictor type %T does not implement the raven-go anomaly engine contract", predictor)
		}
		log.Infow("anomaly inference engine created via registry", "modelType", effectiveType)
		return engine, nil
	}

	factory, ok := lookupPredictor(effectiveType)
	if !ok {
		log.Errorw("unsupported model type", "modelType", effectiveType,
			"registeredTypes", RegisteredPredictorTypes(),
		)
		return nil, fmt.Errorf("unsupported model type %q (not in registry; registered: %v)",
			effectiveType, RegisteredPredictorTypes())
	}

	predictor, err := factory(cfg)
	if err != nil {
		log.Errorw("engine creation failed", "error", err,
			"modelType", effectiveType,
			"modelPath", cfg.ModelPath,
			"onnxLibPath", cfg.OnnxLibPath,
		)
		return nil, fmt.Errorf("failed to create inference engine (type=%s): %w", effectiveType, err)
	}

	prompt := vision.NoPrompt()
	if len(cfg.Captions) > 0 {
		prompt = vision.TextPrompt(cfg.Captions...)
	}
	log.Infow("inference engine created via registry", "modelType", effectiveType)
	return newPredictorEngine(predictor, prompt, types.GetClassName), nil
}
