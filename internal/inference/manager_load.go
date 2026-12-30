package inference

import (
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
)

func (m *Manager) Warmup() error {
	m.log.Infow("starting model warmup")

	// 锁内快照、锁外执行：避免与 RegisterModel/UnregisterModel 并发写
	// workerPools（m.mu.Lock）时无锁迭代 map 造成数据竞争（与 GetLoadMetrics
	// 同类问题）。预测本身耗时，不能在持锁状态下进行。
	m.mu.RLock()
	pools := make([]*WorkerPool, 0, len(m.workerPools))
	keys := make([]string, 0, len(m.workerPools))
	for modelKey, pool := range m.workerPools {
		pools = append(pools, pool)
		keys = append(keys, modelKey)
	}
	m.mu.RUnlock()

	for idx, pool := range pools {
		modelKey := keys[idx]
		m.log.Infow("warming up model", "modelKey", modelKey)

		startTime := time.Now()
		modelCfg, cfgErr := m.GetModelConfig(modelKey)
		if cfgErr == nil && modelCfg.Task == "anomaly" {
			if anomalyEngine, ok := pool.workers[0].engine.(AnomalyWarmupEngine); ok {
				if err := anomalyEngine.WarmupAnomaly(modelCfg); err != nil {
					m.log.Warnw("anomaly model warmup failed", "modelKey", modelKey, "error", err)
					continue
				}
				m.log.Infow("anomaly model warmup complete", "modelKey", modelKey, "elapsed", time.Since(startTime).String())
				continue
			}
		}

		img := image.NewRGBA(image.Rect(0, 0, 640, 640))
		if modelCfg, err := m.GetModelConfig(modelKey); err == nil && modelCfg.InputSize > 0 {
			img = image.NewRGBA(image.Rect(0, 0, modelCfg.InputSize, modelCfg.InputSize))
		}

		done := make(chan struct{})
		var err error
		go func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("warmup panic: %v", r)
				}
				close(done)
			}()
			_, err = pool.workers[0].engine.Predict(img)
		}()

		select {
		case <-done:
		case <-time.After(60 * time.Second):
			err = fmt.Errorf("warmup timeout after 60s, possible CUDA hang")
		}

		if err != nil {
			m.log.Warnw("model warmup failed", "modelKey", modelKey, "error", err)
			continue
		}

		elapsed := time.Since(startTime)
		m.log.Infow("model warmup complete", "modelKey", modelKey, "elapsed", elapsed.String())
	}

	m.log.Infow("all model warmup complete")
	return nil
}

// RegisterModel dynamically registers a model at runtime.
// It creates the inference engine, worker pool, and starts workers.
// If a model with the same key already exists, it is replaced (hot-swap).
func (m *Manager) RegisterModel(modelKey string, modelCfg *config.ModelConfig) error {
	useCUDA := m.config.AI.GetEffectiveUseCUDA()
	useCoreML := m.config.AI.GetEffectiveUseCoreML()
	onnxLibPath := m.config.AI.GetEffectiveOnnxLibPath()

	m.log.Infow("dynamically registering model",
		"modelKey", modelKey,
		"type", modelCfg.Type,
		"modelPath", modelCfg.ModelPath,
		"useCUDA", useCUDA,
		"useCoreML", useCoreML,
	)

	// Validate: create engine first (fails fast if model file/type invalid)
	engine, err := NewEngineFromConfigWithGlobalEP(modelCfg, useCUDA, useCoreML, onnxLibPath)
	if err != nil {
		return fmt.Errorf("failed to create engine for model %s: %w", modelKey, err)
	}
	// GO-02: 与启动路径一致，动态注册的模型同样加在飞调用守卫。
	engine = guardEngine(engine)

	numWorkers := m.config.Runtime.Inference.NumWorkers
	if numWorkers <= 0 {
		numWorkers = 1
	}
	if useCUDA && numWorkers > 2 {
		numWorkers = 2
	}

	workers := make([]*Worker, 0, numWorkers)
	for i := 0; i < numWorkers; i++ {
		maxBatch := m.config.Runtime.Inference.MaxBatch
		if useCUDA && maxBatch > 2 {
			maxBatch = 2
		}
		engineMaxBatch := engine.MaxBatchSupport()
		if maxBatch > engineMaxBatch {
			m.log.Infow("capping worker maxBatch to model's batch support",
				"modelKey", modelKey,
				"configuredMaxBatch", maxBatch,
				"engineMaxBatch", engineMaxBatch,
			)
			maxBatch = engineMaxBatch
		}
		workerCfg := &WorkerConfig{
			QueueSize:    m.config.Runtime.Inference.QueueSize,
			MaxBatch:     maxBatch,
			BatchTimeout: time.Duration(m.config.Runtime.Inference.BatchTimeout) * time.Millisecond,
		}
		workers = append(workers, NewWorker(engine, workerCfg))
	}

	for _, w := range workers {
		w.SetNotifier(m)
	}

	pool := NewWorkerPool(workers...)

	// 注册 + 启动原子化：running 检查、map 写入、pool.Start() 必须在同一把锁内完成。
	// 若在锁外检查 m.running，会与 Stop()/StopWithTimeout() 的 m.running=false 写入
	// （m.mu.Lock）形成数据竞争；且可能先读到 running=true 启动 pool，随后 Stop()
	// 抢先快照 workerPools，导致新 pool 已启动却不在停止快照中（worker goroutine 泄漏）。
	// 锁内调用 pool.Start() 与 Manager.Start() 的既有模式一致（仅 spawn goroutine，非重操作）。
	// config.AI.Models 写入同样必须在锁内：GetModelConfig/ListModels 在 m.mu.RLock 下
	// 读取该 map，锁外写入会触发 "concurrent map read and map write" fatal。
	m.mu.Lock()
	oldPool, exists := m.workerPools[modelKey]
	m.workerPools[modelKey] = pool
	m.config.AI.Models[modelKey] = *modelCfg
	if m.running {
		pool.Start()
	}
	m.mu.Unlock()

	if exists && oldPool != nil {
		m.log.Infow("stopping old worker pool for model hot-swap", "modelKey", modelKey)
		oldPool.Stop()
	}

	m.log.Infow("model registered successfully", "modelKey", modelKey, "workerCount", numWorkers)
	return nil
}

// UnregisterModel dynamically removes a model at runtime.
// It stops the worker pool and releases resources.
//
// Depth 模型也在此统一处理：depth 引擎由 RegisterDepthEngine 写入 depthEngines
// （不在 workerPools 中），若只查 workerPools 会直接返回 "not found"，导致引擎
// 永久驻留 depthEngines 且不调用 Destroy()（与修复前的 workerPools 同类泄漏）。
// API 的 DeleteModel / ToggleModel / SaveModel 禁用路径以及 scanner 的 DB 保存
// 失败回滚（scanner.go registerModel）均通过 UnregisterModel 释放资源。
func (m *Manager) UnregisterModel(modelKey string) error {
	// config.AI.Models 的 delete 与 workerPools/depthEngines 的 delete 在同一临界区内：
	// GetModelConfig/ListModels 在 m.mu.RLock 下读取该 map，锁外删除会触发
	// "concurrent map read and map write" fatal。
	m.mu.Lock()
	pool, poolExists := m.workerPools[modelKey]
	engine, engineExists := m.depthEngines[modelKey]
	if !poolExists && !engineExists {
		m.mu.Unlock()
		return fmt.Errorf("model %s not found", modelKey)
	}
	if poolExists {
		delete(m.workerPools, modelKey)
	}
	if engineExists {
		delete(m.depthEngines, modelKey)
	}
	delete(m.config.AI.Models, modelKey)
	m.mu.Unlock()

	if pool != nil {
		pool.Stop()
	}
	if engine != nil {
		engine.Destroy()
	}

	m.log.Infow("model unregistered", "modelKey", modelKey)
	return nil
}

// RegisterModelByTask 根据模型任务类型路由注册：depth 任务注册到深度引擎
// （RegisterDepthEngine），其余注册到检测/分割/姿态 worker pool（RegisterModel）。
//
// 背景：检测注册表（predReg）无法解析 depth 类型，调用方若对 depth 模型误调
// RegisterModel 必然加载失败。此前 API 的 SaveModel/ToggleModel/UpdateModel 均
// 无条件调用 RegisterModel，导致 depth 模型：1) 保存/启用/更新必然失败；2) 修复
// UnregisterModel 清理 depthEngines 后，更新路径会先销毁旧引擎再重载失败，
// 使 depth 模型引擎丢失。统一入口可避免调用方各自判断 Task。
func (m *Manager) RegisterModelByTask(modelKey string, modelCfg *config.ModelConfig) error {
	if modelCfg != nil && modelCfg.Task == "depth" {
		return m.RegisterDepthEngine(modelKey, modelCfg)
	}
	return m.RegisterModel(modelKey, modelCfg)
}

// RegisterDepthEngine dynamically registers a depth engine at runtime.
func (m *Manager) RegisterDepthEngine(modelKey string, modelCfg *config.ModelConfig) error {
	useCUDA := m.config.AI.GetEffectiveUseCUDA()
	useCoreML := m.config.AI.GetEffectiveUseCoreML()
	onnxLibPath := m.config.AI.GetEffectiveOnnxLibPath()

	m.log.Infow("dynamically registering depth model",
		"modelKey", modelKey,
		"type", modelCfg.Type,
		"modelPath", modelCfg.ModelPath,
	)

	depthEngine, err := NewDepthEngineFromConfigEP(modelCfg, useCUDA, useCoreML, onnxLibPath)
	if err != nil {
		return fmt.Errorf("failed to create depth engine for model %s: %w", modelKey, err)
	}

	m.mu.Lock()
	oldEngine, exists := m.depthEngines[modelKey]
	m.depthEngines[modelKey] = depthEngine
	// config.AI.Models 写入在锁内：与 GetModelConfig/ListModels 的 RLock 读取保持一致，
	// 避免 "concurrent map read and map write" 数据竞争。
	m.config.AI.Models[modelKey] = *modelCfg
	m.mu.Unlock()

	if exists && oldEngine != nil {
		m.log.Infow("destroying old depth engine for hot-swap", "modelKey", modelKey)
		oldEngine.Destroy()
	}

	m.log.Infow("depth model registered successfully", "modelKey", modelKey)
	return nil
}

// NewDepthEngineFromConfig creates a DepthEngine based on the model config type.
//
// 通过 depth 注册表查找工厂（models 子包通过 init() 注册）。
// 未命中时返回明确错误，不再静默降级。
func NewDepthEngineFromConfig(cfg *config.ModelConfig, useCUDA bool, onnxLibPath string) (DepthEngine, error) {
	return NewDepthEngineFromConfigEP(cfg, useCUDA, false, onnxLibPath)
}

// NewDepthEngineFromConfigEP 同上，额外透传 CoreML 开关。
func NewDepthEngineFromConfigEP(cfg *config.ModelConfig, useCUDA, useCoreML bool, onnxLibPath string) (DepthEngine, error) {
	resolved := *cfg
	resolved.UseCUDA = &useCUDA
	resolved.UseCoreML = &useCoreML
	resolved.OnnxLibPath = onnxLibPath

	factory, ok := lookupDepthPredictor(resolved.Type)
	if !ok {
		return nil, fmt.Errorf("unsupported depth model type %q (not in depth registry)", resolved.Type)
	}
	predictor, err := factory(&resolved)
	if err != nil {
		return nil, err
	}
	return &depthEngineAdapter{p: predictor}, nil
}
