package inference

import (
	"fmt"
	"image"
	"sync"
	"sync/atomic"

	"github.com/DavidSche/raven-go/pkg/types"
)

type WorkerPool struct {
	workers  []*Worker
	current  uint64
	directMu sync.Mutex
	stopOnce sync.Once
}

func NewWorkerPool(workers ...*Worker) *WorkerPool {
	return &WorkerPool{
		workers: workers,
	}
}

func (p *WorkerPool) Next() *Worker {
	n := atomic.AddUint64(&p.current, 1)
	return p.workers[(n-1)%uint64(len(p.workers))]
}

func (p *WorkerPool) TotalQueueDepth() int {
	total := 0
	for _, w := range p.workers {
		total += w.QueueDepth()
	}
	return total
}

func (p *WorkerPool) Start() {
	for _, w := range p.workers {
		w.Start()
	}
}

func (p *WorkerPool) Stop() {
	p.stopOnce.Do(func() {
		for _, w := range p.workers {
			w.Stop()
		}
		// A pool can contain several workers sharing one engine. Stop every worker
		// first so Destroy is a post-quiescence operation and happens only once.
		if len(p.workers) > 0 {
			p.workers[0].engine.Destroy()
		}
	})
}

func (p *WorkerPool) DirectPredict(img image.Image) ([]*types.Detection, error) {
	if len(p.workers) == 0 {
		return nil, fmt.Errorf("no workers available")
	}
	p.directMu.Lock()
	defer p.directMu.Unlock()
	return p.workers[0].engine.Predict(img)
}

func (p *WorkerPool) RegisterCallback(channelID string, callback func(*types.InferenceResult)) {
	for _, w := range p.workers {
		w.RegisterCallback(channelID, callback)
	}
}

func (p *WorkerPool) RegisterCallbackWithID(channelID string, callbackID string, callback func(*types.InferenceResult)) {
	for _, w := range p.workers {
		w.RegisterCallbackWithID(channelID, callbackID, callback)
	}
}

func (p *WorkerPool) UnregisterCallback(channelID string) {
	for _, w := range p.workers {
		w.UnregisterCallback(channelID)
	}
}

func (p *WorkerPool) UnregisterCallbackByID(channelID string, callbackID string) {
	for _, w := range p.workers {
		w.UnregisterCallbackByID(channelID, callbackID)
	}
}

// MaxBatchSupport returns the maximum batch size supported by the engine in this pool.
func (p *WorkerPool) MaxBatchSupport() int {
	if len(p.workers) == 0 {
		return 1
	}
	return p.workers[0].engine.MaxBatchSupport()
}

// GetModelMaxBatchSupport returns the maximum batch size supported by the specified model.
func (m *Manager) GetModelMaxBatchSupport(modelKey string) int {
	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()
	if !exists {
		return 1
	}
	return pool.MaxBatchSupport()
}

// HasModel checks if a model is currently loaded in the inference manager.
// 同时检查检测 worker pool 与 depth 引擎（depth 模型经 RegisterDepthEngine 写入
// depthEngines，不在 workerPools 中）。与 UnregisterModel 的双 map 清理语义对称：
// 若只查 workerPools，depth 模型会错误地报告未加载。
func (m *Manager) HasModel(modelKey string) bool {
	m.mu.RLock()
	_, poolExists := m.workerPools[modelKey]
	_, engineExists := m.depthEngines[modelKey]
	m.mu.RUnlock()
	return poolExists || engineExists
}

// GetDepthEngine returns the depth engine for the given model key.
// Returns a NoopDepthEngine fallback if no depth engine is registered.
func (m *Manager) GetDepthEngine(modelKey string) DepthEngine {
	m.mu.RLock()
	engine := m.depthEngines[modelKey]
	m.mu.RUnlock()
	if engine != nil {
		return engine
	}
	return &NoopDepthEngine{}
}
