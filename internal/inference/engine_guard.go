package inference

// engine_guard.go — 推理引擎的在飞调用记账与超时降级（GO-02）。
//
// 背景：Worker 的 predictTimeout 分支只是「放弃等待」，native 的 Predict 调用仍在
// ONNX Runtime session 内继续执行。若不处理：
//  1. Worker 主循环立刻处理下一帧，对同一个 session 再次进入 native 代码，
//     超时（CUDA hang / 驱动复位）场景下会出现结果错配甚至 native 崩溃；
//  2. 后续 Unload/Reload 调用 engine.Destroy() 时，被遗弃的调用仍在使用 session，
//     属于 native use-after-free。
//
// guardedEngine 把两件事收敛到一处：
//   - 超时 → MarkDegraded：后续 Predict 快速失败（ErrEngineDegraded），
//     不再向已知不健康的 session 压入并发调用，等待模型重载恢复；
//   - Destroy → 先等待在飞调用归零（有上限）再销毁 session。

import (
	"errors"
	"image"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ErrEngineDegraded 表示底层 ONNX session 已被判定为不健康（Predict 超时后
// native 调用仍未返回）。恢复方式是重载模型（Manager.UnregisterModel+RegisterModel）。
var ErrEngineDegraded = errors.New("inference engine degraded after predict timeout; reload the model to recover")

// engineDrainTimeout 是 Destroy 等待在飞推理调用的上限。
// 真挂死的 native 调用无法安全回收；进程正在退出/重载，超过上限后记录错误并继续，
// 否则关闭路径会被永久阻塞。
const engineDrainTimeout = 30 * time.Second

type guardedEngine struct {
	Engine

	inflight atomic.Int64
	degraded atomic.Bool

	mu         sync.Mutex
	closed     bool
	drained    chan struct{} // 在飞调用归零时关闭（仅在 Destroy 等待期间非 nil）
	degradeLog sync.Once
}

// guardEngine 返回「保留底层引擎原有可选接口集合」的守卫包装。
//
// 关键点：Worker / Manager 通过类型断言发现可选能力
//
//	AnomalyTaskPredictor（异常检测任务路径）
//	AnomalyWarmupEngine  （异常模型预热）
//	BatchEngine          （批量推理）
//
// 若统一包一层只实现 Engine 的结构体，这些断言会静默失败：
// 异常引擎会被当成普通检测引擎，走 Predict() 得到
// 「anomaly direct prediction is unsupported」；批量能力也会丢失。
// 因此按接口组合返回不同包装，且不额外实现未具备的接口。
func guardEngine(e Engine) Engine {
	_, isAnomaly := e.(AnomalyTaskPredictor)
	_, isWarmup := e.(AnomalyWarmupEngine)
	_, isBatch := e.(BatchEngine)

	switch {
	case isAnomaly && isWarmup:
		return &guardedAnomalyWarmupEngine{guardedAnomalyEngine{guardedEngine{Engine: e}}}
	case isAnomaly:
		return &guardedAnomalyEngine{guardedEngine{Engine: e}}
	case isBatch:
		return &guardedBatchEngine{guardedEngine{Engine: e}}
	default:
		return &guardedEngine{Engine: e}
	}
}

type guardedBatchEngine struct {
	guardedEngine
}

func (g *guardedBatchEngine) PredictBatch(imgs []image.Image) ([][]*types.Detection, error) {
	if err := g.begin(); err != nil {
		return nil, err
	}
	defer g.end()
	return g.Engine.(BatchEngine).PredictBatch(imgs)
}

// guardedAnomalyEngine 保留 AnomalyTaskPredictor 断言。
type guardedAnomalyEngine struct {
	guardedEngine
}

func (g *guardedAnomalyEngine) PredictAnomalyTask(task *types.InferenceTask) (*AnomalyPrediction, error) {
	if err := g.begin(); err != nil {
		return nil, err
	}
	defer g.end()
	return g.Engine.(AnomalyTaskPredictor).PredictAnomalyTask(task)
}

// guardedAnomalyWarmupEngine 额外保留 AnomalyWarmupEngine 断言（预热路径）。
type guardedAnomalyWarmupEngine struct {
	guardedAnomalyEngine
}

func (g *guardedAnomalyWarmupEngine) WarmupAnomaly(modelCfg *config.ModelConfig) error {
	// 预热只读模型权重、不参与帧循环，直接转发；失败语义与底层一致。
	return g.Engine.(AnomalyWarmupEngine).WarmupAnomaly(modelCfg)
}

// begin 登记一次在飞调用；引擎已关闭或已降级时快速失败。
func (g *guardedEngine) begin() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrEngineDegraded
	}
	if g.degraded.Load() {
		return ErrEngineDegraded
	}
	g.inflight.Add(1)
	return nil
}

func (g *guardedEngine) end() {
	g.inflight.Add(-1)
	if g.inflight.Load() > 0 {
		return
	}
	g.mu.Lock()
	if g.drained != nil {
		close(g.drained)
		g.drained = nil
	}
	g.mu.Unlock()
}

func (g *guardedEngine) Predict(img image.Image) ([]*types.Detection, error) {
	if err := g.begin(); err != nil {
		return nil, err
	}
	defer g.end()
	return g.Engine.Predict(img)
}

// MarkDegraded 由 Worker 在 predictTimeout 触发时调用。
// 之后同一引擎上的 Predict 都会返回 ErrEngineDegraded，避免并发进入不健康的 session。
func (g *guardedEngine) MarkDegraded(reason string) {
	if g.degraded.Swap(true) {
		return
	}
	g.degradeLog.Do(func() {
		log.Printf("[ERROR] inference engine marked degraded (%s); further predictions are rejected until the model is reloaded", reason)
	})
}

// Degraded 返回当前引擎是否已降级（供健康检查/测试使用）。
func (g *guardedEngine) Degraded() bool { return g.degraded.Load() }

// Destroy 先等待在飞调用归零，再销毁底层 session（避免 native use-after-free）。
func (g *guardedEngine) Destroy() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	var drained chan struct{}
	if g.inflight.Load() > 0 {
		drained = make(chan struct{})
		g.drained = drained
	}
	g.mu.Unlock()

	if drained != nil {
		select {
		case <-drained:
			log.Printf("[WARN] inference engine destroy waited for in-flight predict calls to finish")
		case <-time.After(engineDrainTimeout):
			log.Printf("[ERROR] inference engine destroy: %d predict call(s) still in flight after %s; destroying session anyway",
				g.inflight.Load(), engineDrainTimeout)
		}
	}
	g.Engine.Destroy()
}

// markEngineDegraded 通知引擎守卫：本次超时后引擎不可再用。
// 非守卫包装（测试/自定义引擎）静默忽略。
func markEngineDegraded(engine Engine, reason string) {
	if g, ok := engine.(interface{ MarkDegraded(string) }); ok {
		g.MarkDegraded(reason)
	}
}

// engineDegraded 报告引擎是否已被隔离（未包装的引擎视为健康）。
func engineDegraded(engine Engine) bool {
	if g, ok := engine.(interface{ Degraded() bool }); ok {
		return g.Degraded()
	}
	return false
}
