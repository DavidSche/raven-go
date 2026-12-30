package inference

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/scheduler"
)

type Manager struct {
	workerPools  map[string]*WorkerPool
	depthEngines map[string]DepthEngine // depth estimation engines (keyed by model key)
	defaultModel string
	config       *config.Config
	scheduler    *scheduler.Scheduler
	batchBuilder *scheduler.FairBatchBuilder
	loadCtrl     *scheduler.LoadController
	adaptiveCtrl *scheduler.AdaptiveController
	notifier     Notifier
	mu           sync.RWMutex
	running      bool
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	log          *zap.SugaredLogger
}

// Notifier 推理模块通知接口
type Notifier interface {
	InferenceTimeout(scenarioID, message string, meta map[string]any)
	InferenceWorkerPanic(scenarioID, message string, meta map[string]any)
	InferenceEngineError(message string, meta map[string]any)
}

// NewManager 创建推理管理器。
//
// 模型加载失败语义（P0 边界设备韧性，2026-09-18 真实场景演示发现）：
//   - 单条坏模型记录（文件缺失/类型未知/引擎初始化失败）降级跳过，
//     不中止平台启动——否则一条过期记录可让整个服务无法启动；
//   - 全部模型失败时才返回聚合错误（空转平台比启动失败更危险）；
//   - DefaultModel 未加载成功时确定性回退到已加载模型（见 pickFallbackDefault）。
func NewManager(cfg *config.Config) (*Manager, error) {
	log := logger.With(zap.String("component", "inference_manager"))

	log.Infow("initializing inference manager", "modelCount", len(cfg.AI.Models))

	workerPools := make(map[string]*WorkerPool)
	depthEngines := make(map[string]DepthEngine)
	skipped := make([]string, 0) // 降级跳过的模型清单（modelKey: 原因）

	for modelKey, modelCfg := range cfg.AI.Models {
		useCUDA := cfg.AI.GetEffectiveUseCUDA()
		useCoreML := cfg.AI.GetEffectiveUseCoreML()
		onnxLibPath := cfg.AI.GetEffectiveOnnxLibPath()

		log.Infow("loading model",
			"modelKey", modelKey,
			"description", modelCfg.Description,
			"type", modelCfg.Type,
			"modelPath", modelCfg.ModelPath,
			"useCUDA", useCUDA,
			"useCoreML", useCoreML,
			"onnxLibPath", onnxLibPath,
		)

		startTime := time.Now()

		// Depth models use a separate engine type (DepthEngine) and are not
		// registered in the detection worker pool.
		if modelCfg.Task == "depth" {
			depthEngine, err := NewDepthEngineFromConfigEP(&modelCfg, useCUDA, useCoreML, onnxLibPath)
			if err != nil {
				// 降级跳过：不中止启动，进入 skipped 清单（全部失败才在循环外报错）
				log.Errorw("depth model load failed (skipped)", "modelKey", modelKey, "error", err)
				skipped = append(skipped, fmt.Sprintf("%s: %v", modelKey, err))
				continue
			}
			depthEngines[modelKey] = depthEngine
			elapsed := time.Since(startTime)
			log.Infow("depth model loaded", "modelKey", modelKey, "elapsed", elapsed.String())
			continue
		}

		engine, err := NewEngineFromConfigWithGlobalEP(&modelCfg, useCUDA, useCoreML, onnxLibPath)
		if err != nil {
			// 降级跳过：不中止启动，进入 skipped 清单（全部失败才在循环外报错）
			log.Errorw("model load failed (skipped)", "modelKey", modelKey, "error", err)
			skipped = append(skipped, fmt.Sprintf("%s: %v", modelKey, err))
			continue
		}

		// GO-02: 所有 worker 共享同一个 ONNX session，必须共用同一个守卫，
		// 才能在超时后整体隔离该 session 并安全销毁。
		engine = guardEngine(engine)

		elapsed := time.Since(startTime)
		log.Infow("model loaded", "modelKey", modelKey, "elapsed", elapsed.String())

		numWorkers := cfg.Runtime.Inference.NumWorkers
		if numWorkers <= 0 {
			numWorkers = 1
		}

		if useCUDA && numWorkers > 2 {
			numWorkers = 2
			log.Infow("CUDA mode: capping workers to 2", "modelKey", modelKey)
		}

		workers := make([]*Worker, 0, numWorkers)
		for i := 0; i < numWorkers; i++ {
			maxBatch := cfg.Runtime.Inference.MaxBatch
			if useCUDA && maxBatch > 2 {
				maxBatch = 2
			}
			// Clamp maxBatch to the model's actual batch support.
			// Models exported with fixed batch=1 (most YOLO exports) cannot
			// handle batch>1, so we must prevent the worker from ever
			// attempting batch inference with an unsupported size.
			engineMaxBatch := engine.MaxBatchSupport()
			if maxBatch > engineMaxBatch {
				log.Infow("capping worker maxBatch to model's batch support",
					"modelKey", modelKey,
					"configuredMaxBatch", maxBatch,
					"engineMaxBatch", engineMaxBatch,
				)
				maxBatch = engineMaxBatch
			}
			workerCfg := &WorkerConfig{
				QueueSize:      cfg.Runtime.Inference.QueueSize,
				MaxBatch:       maxBatch,
				BatchTimeout:   time.Duration(cfg.Runtime.Inference.BatchTimeout) * time.Millisecond,
				PredictTimeout: time.Duration(cfg.Runtime.Inference.PredictTimeout) * time.Millisecond,
			}
			workers = append(workers, NewWorker(engine, workerCfg))
		}

		workerPools[modelKey] = NewWorkerPool(workers...)
		log.Infow("worker pool created", "modelKey", modelKey, "workerCount", numWorkers)
	}

	// 默认模型失效兑底：DefaultModel 未加载成功时回退到已加载模型，
	// 避免 SubmitTask/Detect 系列对所有请求返回 model not found。
	if _, ok := workerPools[cfg.AI.DefaultModel]; !ok && len(workerPools) > 0 {
		effective := pickFallbackDefault(workerPools, cfg.AI.DefaultModel)
		log.Warnw("default model not loaded; falling back",
			"configuredDefault", cfg.AI.DefaultModel,
			"effectiveDefault", effective,
		)
		cfg.AI.DefaultModel = effective
	}

	// 全部模型失败：返回聚合错误（保留逐条原因，便于诊断）
	if len(workerPools) == 0 && len(depthEngines) == 0 && len(cfg.AI.Models) > 0 {
		return nil, fmt.Errorf("all %d model(s) failed to load: %s",
			len(cfg.AI.Models), strings.Join(skipped, "; "))
	}
	if len(skipped) > 0 {
		log.Warnw("some models failed to load and were skipped",
			"skippedCount", len(skipped),
			"failedModels", skipped,
		)
	}

	ctx, cancel := context.WithCancel(context.Background())

	log.Infow("inference manager initialized", "modelCount", len(workerPools), "skippedCount", len(skipped))

	// Compute the minimum MaxBatchSupport across all models.
	// This constrains the batch builder and adaptive controller so they
	// never request a batch size that any model cannot handle.
	globalMaxBatch := 0
	for _, pool := range workerPools {
		mbs := pool.MaxBatchSupport()
		if globalMaxBatch == 0 || mbs < globalMaxBatch {
			globalMaxBatch = mbs
		}
	}
	if globalMaxBatch <= 0 {
		globalMaxBatch = 1
	}

	schedCfg := &scheduler.SchedulerConfig{
		MaxQueuePerChannel: cfg.Runtime.Scheduling.MaxQueuePerChannel,
		OutputQueueSize:    cfg.Runtime.Scheduling.OutputQueueSize,
		Strategy:           parseScheduleStrategy(cfg.Runtime.Scheduling.Strategy),
		Weights:            cfg.Runtime.Scheduling.Weights,
	}
	sched := scheduler.NewScheduler(schedCfg)

	bbCfg := &scheduler.FairBatchBuilderConfig{
		MaxBatch:          cfg.Runtime.Batching.MaxBatch,
		MaxPerChannel:     cfg.Runtime.Batching.MaxPerChannel,
		Timeout:           time.Duration(cfg.Runtime.Batching.Timeout) * time.Millisecond,
		OutputSize:        cfg.Runtime.Batching.OutputSize,
		MaxFrameGap:       cfg.Runtime.Batching.MaxFrameGap,
		MaxWaitPerChannel: time.Duration(cfg.Runtime.Batching.MaxWaitPerChannel) * time.Millisecond,
	}
	// Clamp batch builder's MaxBatch to the global model batch limit
	if bbCfg.MaxBatch > globalMaxBatch {
		log.Infow("clamping batch builder MaxBatch to global model batch limit",
			"configuredMaxBatch", bbCfg.MaxBatch,
			"globalMaxBatch", globalMaxBatch,
		)
		bbCfg.MaxBatch = globalMaxBatch
	}
	bb := scheduler.NewFairBatchBuilder(sched.Output(), bbCfg)

	lcCfg := &scheduler.LoadControllerConfig{
		GlobalMaxFPS:         cfg.Runtime.LoadControl.GlobalMaxFPS,
		GlobalDropRatio:      cfg.Runtime.LoadControl.GlobalDropRatio,
		MaxQueueDepth:        cfg.Runtime.Scheduling.OutputQueueSize,
		OverlayMaxAge:        time.Duration(cfg.Runtime.LoadControl.OverlayMaxAge) * time.Millisecond,
		PerChannelFPS:        cfg.Runtime.LoadControl.MaxFPSPerChannel,
		BacklogThresholdHigh: cfg.Runtime.LoadControl.BacklogThresholdHigh,
		BacklogThresholdLow:  cfg.Runtime.LoadControl.BacklogThresholdLow,
		LatencyThresholdHigh: time.Duration(cfg.Runtime.LoadControl.LatencyThresholdHigh) * time.Millisecond,
		LatencyThresholdLow:  time.Duration(cfg.Runtime.LoadControl.LatencyThresholdLow) * time.Millisecond,
	}
	lc := scheduler.NewLoadController(lcCfg)

	var adaptiveCtrl *scheduler.AdaptiveController
	if cfg.Runtime.Adaptive.Enabled {
		acCfg := &scheduler.AdaptiveControllerConfig{
			HighWaterMark:   cfg.Runtime.Adaptive.HighWaterMark,
			LowWaterMark:    cfg.Runtime.Adaptive.LowWaterMark,
			BaseBatch:       cfg.Runtime.Adaptive.BaseBatch,
			MaxBatchLimit:   cfg.Runtime.Adaptive.MaxBatchLimit,
			MinBatch:        cfg.Runtime.Adaptive.MinBatch,
			AdjustInterval:  time.Duration(cfg.Runtime.Adaptive.AdjustInterval) * time.Millisecond,
			MinWeightFactor: cfg.Runtime.Adaptive.MinWeightFactor,
		}

		if cfg.AI.GetEffectiveUseCUDA() || cfg.AI.GetEffectiveUseCoreML() {
			if acCfg.BaseBatch > 2 {
				acCfg.BaseBatch = 2
			}
			if acCfg.MaxBatchLimit > 2 {
				acCfg.MaxBatchLimit = 2
			}
			if acCfg.AdjustInterval < 500*time.Millisecond {
				acCfg.AdjustInterval = 500 * time.Millisecond
			}
			log.Infow("CUDA mode: adaptive controller tuned for stability",
				"baseBatch", acCfg.BaseBatch,
				"maxBatchLimit", acCfg.MaxBatchLimit,
				"adjustInterval", acCfg.AdjustInterval.String(),
			)
		}

		// Clamp adaptive controller batch limits to the global model batch limit.
		// This prevents the controller from ever requesting a batch size that
		// any loaded model cannot handle.
		if acCfg.MaxBatchLimit > globalMaxBatch {
			log.Infow("clamping adaptive MaxBatchLimit to global model batch limit",
				"configuredMaxBatchLimit", acCfg.MaxBatchLimit,
				"globalMaxBatch", globalMaxBatch,
			)
			acCfg.MaxBatchLimit = globalMaxBatch
		}
		if acCfg.BaseBatch > globalMaxBatch {
			acCfg.BaseBatch = globalMaxBatch
		}

		adaptiveCtrl = scheduler.NewAdaptiveController(sched, bb, lc, acCfg)

		if cfg.Runtime.Scheduling.Strategy == "weighted" || cfg.Runtime.Scheduling.Strategy == "priority" {
			for chID, w := range cfg.Runtime.Scheduling.Weights {
				adaptiveCtrl.RegisterChannel(chID, w)
			}
		}

		log.Infow("adaptive controller enabled",
			"highWaterMark", acCfg.HighWaterMark,
			"lowWaterMark", acCfg.LowWaterMark,
			"baseBatch", acCfg.BaseBatch,
			"adjustInterval", acCfg.AdjustInterval.String(),
		)
	}

	return &Manager{
		workerPools:  workerPools,
		depthEngines: depthEngines,
		defaultModel: cfg.AI.DefaultModel,
		config:       cfg,
		scheduler:    sched,
		batchBuilder: bb,
		loadCtrl:     lc,
		adaptiveCtrl: adaptiveCtrl,
		ctx:          ctx,
		cancel:       cancel,
		log:          log,
	}, nil
}

func parseScheduleStrategy(s string) scheduler.ScheduleStrategy {
	switch s {
	case "weighted":
		return scheduler.Weighted
	case "priority":
		return scheduler.Priority
	default:
		return scheduler.RoundRobin
	}
}

// pickFallbackDefault 在 DefaultModel 未加载时选择确定性的回退默认模型：
// 优先 detection pool 中的 "default" 键（种子默认人体检测），否则取字典序
// 最小的已加载键。不使用 map 遍历序，保证多次启动行为一致。
func pickFallbackDefault(pools map[string]*WorkerPool, configured string) string {
	if _, ok := pools["default"]; ok {
		return "default"
	}
	keys := make([]string, 0, len(pools))
	for k := range pools {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return keys[0]
	}
	return configured
}

// SetNotifier 设置通知服务
func (m *Manager) SetNotifier(n Notifier) {
	m.notifier = n
	// 将 notifier 传递给所有已存在的 Worker
	m.mu.RLock()
	for _, pool := range m.workerPools {
		for _, w := range pool.workers {
			w.SetNotifier(m)
		}
	}
	m.mu.RUnlock()
}

// InferenceTimeout 实现 WorkerNotifier 接口
func (m *Manager) InferenceTimeout(scenarioID, message string, meta map[string]any) {
	if m.notifier != nil {
		m.notifier.InferenceTimeout(scenarioID, message, meta)
	}
}

// InferenceWorkerPanic 实现 WorkerNotifier 接口
func (m *Manager) InferenceWorkerPanic(scenarioID, message string, meta map[string]any) {
	if m.notifier != nil {
		m.notifier.InferenceWorkerPanic(scenarioID, message, meta)
	}
}

func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running {
		return fmt.Errorf("inference manager already running")
	}

	m.log.Infow("starting inference manager")

	m.loadCtrl.SetMetricsProvider(m)

	m.scheduler.Start()
	m.batchBuilder.Start()

	if m.adaptiveCtrl != nil {
		m.adaptiveCtrl.Start()
	}

	for modelKey, pool := range m.workerPools {
		pool.Start()
		m.log.Infow("worker pool started", "modelKey", modelKey, "workerCount", len(pool.workers))
	}

	m.wg.Add(1)
	go m.dispatchBatches()

	m.running = true
	m.log.Infow("inference manager started", "schedulerEnabled", true)

	return nil
}

func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	m.running = false
	m.mu.Unlock()

	m.log.Infow("stopping inference manager")

	m.cancel()

	m.batchBuilder.Stop()
	m.scheduler.Stop()

	if m.adaptiveCtrl != nil {
		m.adaptiveCtrl.Stop()
	}

	// 锁内快照、锁外停止：避免与 RegisterModel/UnregisterModel/RegisterDepthEngine
	// 并发写 workerPools/depthEngines（m.mu.Lock）时无锁迭代 map 造成数据竞争
	// （与 GetLoadMetrics 同类问题）。pool.Stop()/engine.Destroy() 耗时，不能持锁。
	m.mu.RLock()
	pools := make([]*WorkerPool, 0, len(m.workerPools))
	poolKeys := make([]string, 0, len(m.workerPools))
	for modelKey, pool := range m.workerPools {
		pools = append(pools, pool)
		poolKeys = append(poolKeys, modelKey)
	}
	engines := make([]DepthEngine, 0, len(m.depthEngines))
	engineKeys := make([]string, 0, len(m.depthEngines))
	for modelKey, engine := range m.depthEngines {
		engines = append(engines, engine)
		engineKeys = append(engineKeys, modelKey)
	}
	m.mu.RUnlock()

	for idx, pool := range pools {
		pool.Stop()
		m.log.Infow("worker pool stopped", "modelKey", poolKeys[idx])
	}

	for idx, engine := range engines {
		engine.Destroy()
		m.log.Infow("depth engine destroyed", "modelKey", engineKeys[idx])
	}

	m.wg.Wait()
	m.log.Infow("inference manager stopped")
}

func (m *Manager) StopWithTimeout(timeout time.Duration) error {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return nil
	}
	m.running = false
	m.mu.Unlock()

	m.log.Infow("stopping inference manager with timeout", "timeout", timeout.String())

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	m.cancel()

	m.batchBuilder.Stop()
	m.scheduler.Stop()

	if m.adaptiveCtrl != nil {
		m.adaptiveCtrl.Stop()
	}

	// 锁内快照、锁外并发停止：避免与 RegisterModel/UnregisterModel 并发写
	// workerPools（m.mu.Lock）时无锁迭代 map 造成数据竞争（与 GetLoadMetrics
	// 同类问题）。pool.Stop() 耗时，不能持锁。
	m.mu.RLock()
	pools := make([]*WorkerPool, 0, len(m.workerPools))
	poolKeys := make([]string, 0, len(m.workerPools))
	for modelKey, pool := range m.workerPools {
		pools = append(pools, pool)
		poolKeys = append(poolKeys, modelKey)
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	errChan := make(chan error, len(pools))

	for idx, pool := range pools {
		wg.Add(1)
		go func(key string, p *WorkerPool) {
			defer wg.Done()

			done := make(chan struct{})
			go func() {
				p.Stop()
				close(done)
			}()

			select {
			case <-done:
				m.log.Infow("worker pool stopped", "modelKey", key)
			case <-ctx.Done():
				errChan <- fmt.Errorf("worker pool %s stop timeout", key)
				m.log.Warnw("worker pool stop timeout", "modelKey", key)
			}
		}(poolKeys[idx], pool)
	}

	wg.Wait()
	close(errChan)

	errors := make([]error, 0, len(pools))
	for err := range errChan {
		errors = append(errors, err)
	}

	m.wg.Wait()

	if len(errors) > 0 {
		return fmt.Errorf("some worker pools failed to stop: %v", errors)
	}

	m.log.Infow("inference manager stopped")
	return nil
}
