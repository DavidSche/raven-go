package inference

import (
	"context"
	"image"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// 测试用桩对象（fake/stub）
// ──────────────────────────────────────────────────────────────────────────

// fakeEngine 实现 Engine 接口，记录调用次数并返回可配置结果。
type fakeEngine struct {
	mu           sync.Mutex
	dets         []*types.Detection
	err          error
	maxBatch     int
	predictCalls int
	destroyCalls int
	predictFn    func(img image.Image) ([]*types.Detection, error)
}

func (e *fakeEngine) Predict(img image.Image) ([]*types.Detection, error) {
	e.mu.Lock()
	e.predictCalls++
	e.mu.Unlock()
	if e.predictFn != nil {
		return e.predictFn(img)
	}
	if e.err != nil {
		return nil, e.err
	}
	// 返回切片副本以避免外部修改影响内部状态
	out := make([]*types.Detection, len(e.dets))
	copy(out, e.dets)
	return out, nil
}

func (e *fakeEngine) Destroy() {
	e.mu.Lock()
	e.destroyCalls++
	e.mu.Unlock()
}

func (e *fakeEngine) MaxBatchSupport() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.maxBatch <= 0 {
		return 1
	}
	return e.maxBatch
}

func (e *fakeEngine) predictCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.predictCalls
}

func (e *fakeEngine) destroyCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.destroyCalls
}

// fakeBatchEngine 同时实现 Engine 和 BatchEngine 接口。
type fakeBatchEngine struct {
	*fakeEngine
	batchDets  [][]*types.Detection
	batchErr   error
	batchCalls int
	batchMu    sync.Mutex
}

func (e *fakeBatchEngine) PredictBatch(imgs []image.Image) ([][]*types.Detection, error) {
	e.batchMu.Lock()
	e.batchCalls++
	e.batchMu.Unlock()
	if e.batchErr != nil {
		return nil, e.batchErr
	}
	return e.batchDets, nil
}

// fakePredictor 实现 vision.Predictor，用于注册到注册表中测试 RegisterModel。
type fakePredictor struct {
	mu        sync.Mutex
	dets      []vision.Detection
	err       error
	destroyed int
	predCalls int
	// predictFn 如果非 nil，Predict 会委托给它（用于测试 Prompt 传递）。
	predictFn func(img image.Image, prompt vision.Prompt) ([]vision.Detection, error)
}

func (p *fakePredictor) Predict(img image.Image, prompt vision.Prompt) ([]vision.Detection, error) {
	p.mu.Lock()
	p.predCalls++
	p.mu.Unlock()
	if p.predictFn != nil {
		return p.predictFn(img, prompt)
	}
	if p.err != nil {
		return nil, p.err
	}
	return p.dets, nil
}

func (p *fakePredictor) Destroy() {
	p.mu.Lock()
	p.destroyed++
	p.mu.Unlock()
}

// fakeDepthPredictor 实现 vision.DepthPredictor，用于注册到注册表中测试 RegisterDepthEngine。
type fakeDepthPredictor struct {
	mu        sync.Mutex
	dm        *vision.DepthMap
	err       error
	destroyed int
}

func (p *fakeDepthPredictor) PredictDepth(img image.Image) (*vision.DepthMap, error) {
	if p.err != nil {
		return nil, p.err
	}
	return p.dm, nil
}

func (p *fakeDepthPredictor) Destroy() {
	p.mu.Lock()
	p.destroyed++
	p.mu.Unlock()
}

// fakeNotifier 实现 Notifier 接口，记录所有通知调用。
type fakeNotifier struct {
	mu         sync.Mutex
	timeouts   []notifCall
	panics     []notifCall
	engineErrs []notifCall
}

type notifCall struct {
	scenarioID string
	message    string
	meta       map[string]any
}

func (n *fakeNotifier) InferenceTimeout(scenarioID, message string, meta map[string]any) {
	n.mu.Lock()
	n.timeouts = append(n.timeouts, notifCall{scenarioID, message, meta})
	n.mu.Unlock()
}

func (n *fakeNotifier) InferenceWorkerPanic(scenarioID, message string, meta map[string]any) {
	n.mu.Lock()
	n.panics = append(n.panics, notifCall{scenarioID, message, meta})
	n.mu.Unlock()
}

func (n *fakeNotifier) InferenceEngineError(message string, meta map[string]any) {
	n.mu.Lock()
	n.engineErrs = append(n.engineErrs, notifCall{"", message, meta})
	n.mu.Unlock()
}

func (n *fakeNotifier) timeoutCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.timeouts)
}

func (n *fakeNotifier) panicCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.panics)
}

// ──────────────────────────────────────────────────────────────────────────
// 测试常量与工厂注册
// ──────────────────────────────────────────────────────────────────────────

const (
	fakePredictorType = "fakedetect" // 注册到 detection 注册表的伪类型
	fakeDepthType     = "fakedepth"  // 注册到 depth 注册表的伪类型
)

var fakeFactoryRegistered sync.Once

// registerFakePredictors 注册测试用 predictor 工厂（幂等，全局只注册一次）。
// 注册后可在 RegisterModel/RegisterDepthEngine 测试中通过设置
// ModelConfig.Type=fakePredictorType/fakeDepthType 来绕过真实 ONNX 模型加载。
func registerFakePredictors() {
	fakeFactoryRegistered.Do(func() {
		RegisterPredictor(
			ModelMeta{Value: fakePredictorType, Label: "FakeDetect", Task: "detect", Order: 999},
			func(cfg *config.ModelConfig) (vision.Predictor, error) {
				return &fakePredictor{}, nil
			},
		)
		RegisterDepthPredictor(
			ModelMeta{Value: fakeDepthType, Label: "FakeDepth", Task: "depth", Order: 999},
			func(cfg *config.ModelConfig) (vision.DepthPredictor, error) {
				return &fakeDepthPredictor{}, nil
			},
		)
	})
}

// ──────────────────────────────────────────────────────────────────────────
// 测试用 Manager 构造助手
// ──────────────────────────────────────────────────────────────────────────

// newTestManager 构造一个使用 fakeEngine 的 Manager 实例，但不调用 Start。
// 调用者可根据需要在测试中调用 m.Start() / m.Stop()。
//
// 该助手绕过 NewManager 的真实模型加载逻辑，允许在没有 ONNX Runtime / GPU
// 的环境下测试 Manager 的所有方法。
func newTestManager(tb testLogger) *Manager {
	tb.Helper()
	return newTestManagerWithDefaultModel(tb, "test-model")
}

// newTestManagerWithDefaultModel 构造指定默认模型的测试 Manager。
func newTestManagerWithDefaultModel(tb testLogger, defaultModel string) *Manager {
	tb.Helper()
	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: defaultModel,
		},
		Runtime: config.RuntimeConfig{
			Inference: config.InferenceConfig{
				NumWorkers:     1,
				MaxBatch:       1,
				QueueSize:      8,
				BatchTimeout:   10,
				PredictTimeout: 1000,
			},
			Scheduling: config.SchedulingConfig{
				Strategy:           "roundrobin",
				MaxQueuePerChannel: 4,
				OutputQueueSize:    8,
				Weights:            map[string]int{},
			},
			Batching: config.BatchingConfig{
				MaxBatch:      1,
				MaxPerChannel: 1,
				Timeout:       10,
				OutputSize:    8,
			},
		},
		Channel: config.ChannelConfig{MaxChannels: 4},
	}

	schedCfg := &scheduler.SchedulerConfig{
		MaxQueuePerChannel: 4,
		OutputQueueSize:    8,
		Strategy:           scheduler.RoundRobin,
		// 提供 non-nil Weights 以便 AdaptiveController.RegisterChannel
		// 能向 scheduler.weights 写入（否则会 panic on nil map）。
		Weights: map[string]int{},
	}
	sched := scheduler.NewScheduler(schedCfg)

	bbCfg := &scheduler.FairBatchBuilderConfig{
		MaxBatch:          1,
		MaxPerChannel:     1,
		Timeout:           10 * time.Millisecond,
		OutputSize:        8,
		MaxWaitPerChannel: 50 * time.Millisecond,
	}
	bb := scheduler.NewFairBatchBuilder(sched.Output(), bbCfg)

	lcCfg := &scheduler.LoadControllerConfig{
		GlobalMaxFPS:         0,
		MaxQueueDepth:        8,
		BacklogThresholdHigh: 16,
		BacklogThresholdLow:  4,
	}
	lc := scheduler.NewLoadController(lcCfg)

	engine := &fakeEngine{}
	workerCfg := &WorkerConfig{
		QueueSize:      8,
		MaxBatch:       1,
		BatchTimeout:   10 * time.Millisecond,
		PredictTimeout: 1 * time.Second,
	}
	worker := NewWorker(engine, workerCfg)
	pool := NewWorkerPool(worker)

	ctx, cancel := context.WithCancel(context.Background())

	return &Manager{
		workerPools:  map[string]*WorkerPool{defaultModel: pool},
		depthEngines: map[string]DepthEngine{},
		defaultModel: defaultModel,
		config:       cfg,
		scheduler:    sched,
		batchBuilder: bb,
		loadCtrl:     lc,
		ctx:          ctx,
		cancel:       cancel,
		log:          logger.With(zap.String("component", "test_inference_manager")),
	}
}

// newMinimalManager 构造一个最小的 Manager，仅初始化必需的字段，
// 不创建 scheduler / batchBuilder / loadCtrl。用于测试 SubmitTask 的
// "无 scheduler 直接派发" 路径以及错误分支。
func newMinimalManager(tb testLogger) *Manager {
	tb.Helper()
	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: "test-model",
		},
		Channel: config.ChannelConfig{MaxChannels: 4},
	}
	engine := &fakeEngine{}
	workerCfg := &WorkerConfig{
		QueueSize:      8,
		MaxBatch:       1,
		BatchTimeout:   10 * time.Millisecond,
		PredictTimeout: 1 * time.Second,
	}
	worker := NewWorker(engine, workerCfg)
	pool := NewWorkerPool(worker)

	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		workerPools:  map[string]*WorkerPool{"test-model": pool},
		depthEngines: map[string]DepthEngine{},
		defaultModel: "test-model",
		config:       cfg,
		ctx:          ctx,
		cancel:       cancel,
		log:          logger.With(zap.String("component", "test_inference_manager")),
	}
}

// newTestImage 创建一个小的测试图像。
func newTestImage() image.Image {
	return image.NewRGBA(image.Rect(0, 0, 10, 10))
}

// testLogger 是 *testing.T 的最小子集，便于助手接受 t 或 tb。
type testLogger interface {
	Helper()
	Cleanup(func())
	Logf(format string, args ...any)
}
