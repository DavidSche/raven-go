package inference

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-onnxruntime/vision"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ──────────────────────────────────────────────────────────────────────────
// Warmup 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_Warmup_Success 验证 Warmup 对每个模型执行一次推理且返回 nil。
func TestManager_Warmup_Success(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// Arrange: 给 test-model 配置 InputSize
	m.config.AI.Models["test-model"] = config.ModelConfig{
		Type:      "fake",
		InputSize: 64,
	}

	// 替换 pool 中 worker 的引擎为 fakeEngine 以便断言调用次数
	engine := &fakeEngine{}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	// Act
	err := m.Warmup()

	// Assert
	if err != nil {
		t.Errorf("expected nil error from Warmup, got: %v", err)
	}
	if engine.predictCount() != 1 {
		t.Errorf("expected 1 Predict call during warmup, got %d", engine.predictCount())
	}
}

// TestManager_Warmup_PredictError 验证 Warmup 在推理失败时仍返回 nil（仅 warn）。
func TestManager_Warmup_PredictError(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// Arrange: 引擎返回错误
	engine := &fakeEngine{err: errors.New("predict failed")}
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = engine
	}
	m.mu.Unlock()

	// Act: Warmup 应继续执行而非返回错误
	err := m.Warmup()

	// Assert
	if err != nil {
		t.Errorf("Warmup should not return error on predict failure, got: %v", err)
	}
	if engine.predictCount() != 1 {
		t.Errorf("expected 1 Predict call attempt, got %d", engine.predictCount())
	}
}

// TestManager_Warmup_PanicRecovery 验证 Warmup 能从引擎 panic 中恢复。
func TestManager_Warmup_PanicRecovery(t *testing.T) {
	t.Parallel()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	// Arrange: 用 panicEngine 替换 worker 引擎，Predict 会 panic
	m.mu.Lock()
	for _, pool := range m.workerPools {
		pool.workers[0].engine = &panickingEngine{}
	}
	m.mu.Unlock()

	// Act: Warmup 不应因 panic 而 fatal，应通过 recover 捕获并返回 nil
	err := m.Warmup()

	// Assert
	if err != nil {
		t.Errorf("Warmup should swallow panic and return nil, got: %v", err)
	}
}

// panickingEngine 实现 Engine 接口，Predict 时 panic。用于测试 panic 恢复。
type panickingEngine struct{}

func (e *panickingEngine) Predict(_ image.Image) ([]*types.Detection, error) {
	panic("simulated engine panic")
}

func (e *panickingEngine) Destroy() {}

func (e *panickingEngine) MaxBatchSupport() int { return 1 }

// TestManager_Warmup_ConcurrentMapWrite 验证 Warmup 迭代 workerPools
// 与 RegisterModel/UnregisterModel 的并发写（m.mu.Lock 下写 map）不产生数据竞争。
// 需在 go test -race 下运行：修复前会报 concurrent map iteration and map write。
func TestManager_Warmup_ConcurrentMapWrite(t *testing.T) {
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine 模拟 RegisterModel/UnregisterModel 并发写 workerPools。
	// 注意：必须写入独立的 pool 实例，不能复用 test-model 的 pool 指针，
	// 否则两个键指向同一 pool，Warmup 快照会重复预热（虽无害但测试不真实）。
	extraPool := NewWorkerPool(NewWorker(&fakeEngine{}, &WorkerConfig{
		QueueSize: 8, MaxBatch: 1, BatchTimeout: 10 * time.Millisecond, PredictTimeout: time.Second,
	}))
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			m.mu.Lock()
			m.workerPools["race-warm-model"] = extraPool
			m.mu.Unlock()

			m.mu.Lock()
			delete(m.workerPools, "race-warm-model")
			m.mu.Unlock()
		}
	}()

	// Act: 并发执行 Warmup（迭代 workerPools）
	err := m.Warmup()

	close(stop)
	<-done

	if err != nil {
		t.Errorf("expected nil error from Warmup, got: %v", err)
	}
}

// TestManager_RegisterModel_ConcurrentStop 验证 RegisterModel 读取 m.running
// 与 Stop() 写入 m.running=false 并发时不产生数据竞争。
// 需在 go test -race 下运行：修复前会报 data race on m.running（锁外读）。
// 注意：并发注册必须使用不同 key，避免热替换路径（oldPool.Stop()）与 Stop()
// 对同一 pool 双重调用 Worker.Stop()（非幂等，close(closed channel) panic）。
func TestManager_RegisterModel_ConcurrentStop(t *testing.T) {
	registerFakePredictors()
	m := newTestManager(t)

	if err := m.Start(); err != nil {
		t.Fatalf("Start() returned error: %v", err)
	}

	stop := make(chan struct{})
	done := make(chan struct{})

	// 注册 goroutine：模拟 RegisterModel 并发读取 m.running（修复前无锁）
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			modelCfg := &config.ModelConfig{Type: fakePredictorType, InputSize: 64}
			_ = m.RegisterModel(fmt.Sprintf("race-reg-%d", i), modelCfg)
		}
	}()

	// Act: 并发执行 Stop（写入 m.running=false）
	m.Stop()

	close(stop)
	<-done

	if m.IsRunning() {
		t.Errorf("expected manager to not be running after Stop()")
	}

	// 启动过的默认模型 pool 必须已被 Stop 停止（ctx 已取消），证明无泄漏
	m.mu.RLock()
	pool := m.workerPools["test-model"]
	m.mu.RUnlock()
	if pool != nil && len(pool.workers) > 0 && pool.workers[0].ctx.Err() == nil {
		t.Errorf("expected test-model worker ctx to be cancelled after Stop()")
	}
}

// TestManager_GetModelConfig_ConcurrentMapWrite 验证 GetModelConfig/ListModels
// 读取 m.config.AI.Models 与 RegisterModel/UnregisterModel 并发写该 map 不产生
// 数据竞争。需在 go test -race 下运行：修复前会报 concurrent map read and map
// write（config.AI.Models 的写入在 m.mu 临界区外）。
func TestManager_GetModelConfig_ConcurrentMapWrite(t *testing.T) {
	registerFakePredictors()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine：模拟 RegisterModel/UnregisterModel 并发写 m.config.AI.Models
	// 注意：使用递增唯一 key，避免热替换路径（oldPool.Stop()）与 UnregisterModel
	// 对同一 pool 双重调用 Worker.Stop()（非幂等，close(closed channel) panic）。
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			key := fmt.Sprintf("race-config-%d", i)
			modelCfg := &config.ModelConfig{Type: fakePredictorType, InputSize: 64}
			_ = m.RegisterModel(key, modelCfg)
			_ = m.UnregisterModel(key)
		}
	}()

	// 读 goroutine：模拟 API 层调用 GetModelConfig/ListModels（修复前无锁读）
	for i := 0; i < 2000; i++ {
		_ = m.ListModels()
		_, _ = m.GetModelConfig("test-model")
	}

	close(stop)
	<-done
}

// ──────────────────────────────────────────────────────────────────────────
// UnregisterModel 测试
// ──────────────────────────────────────────────────────────────────────────

// TestManager_UnregisterModel_NotFound 验证删除不存在的模型返回错误。
func TestManager_UnregisterModel_NotFound(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	err := m.UnregisterModel("nonexistent")
	if err == nil {
		t.Fatal("expected error for unregistering missing model, got nil")
	}
	if !contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

// TestManager_UnregisterModel_Success 验证删除已存在模型后 HasModel 返回 false。
func TestManager_UnregisterModel_Success(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	if !m.HasModel("test-model") {
		t.Fatal("expected test-model to exist before unregister")
	}

	if err := m.UnregisterModel("test-model"); err != nil {
		t.Fatalf("UnregisterModel returned error: %v", err)
	}
	if m.HasModel("test-model") {
		t.Errorf("expected test-model to be removed after unregister")
	}
}

// trackedDepthPredictor 包装 fakeDepthPredictor 并在 Destroy 时回调计数，
// 用于验证 UnregisterModel 对 depth 引擎调用 Destroy()。
type trackedDepthPredictor struct {
	fakeDepthPredictor
	destroyFn func()
}

func (p *trackedDepthPredictor) Destroy() {
	p.fakeDepthPredictor.Destroy()
	if p.destroyFn != nil {
		p.destroyFn()
	}
}

// TestManager_RegisterModelByTask_RoutesDepth 验证 RegisterModelByTask 对
// depth 任务路由到 RegisterDepthEngine（而非 RegisterModel），避免检测注册表
// 解析失败。
func TestManager_RegisterModelByTask_RoutesDepth(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newMinimalManager(t)

	// depth 任务 → depthEngines
	depthCfg := &config.ModelConfig{Type: fakeDepthType, Task: "depth", InputSize: 256}
	if err := m.RegisterModelByTask("route-depth", depthCfg); err != nil {
		t.Fatalf("RegisterModelByTask(depth) returned error: %v", err)
	}
	m.mu.RLock()
	engine := m.depthEngines["route-depth"]
	_, inPool := m.workerPools["route-depth"]
	m.mu.RUnlock()
	if engine == nil {
		t.Error("expected depth engine registered for depth task")
	}
	if inPool {
		t.Error("depth task should NOT create a worker pool")
	}

	// 非 depth 任务 → workerPools
	detectCfg := &config.ModelConfig{Type: fakePredictorType, Task: "detect", InputSize: 64}
	if err := m.RegisterModelByTask("route-detect", detectCfg); err != nil {
		t.Fatalf("RegisterModelByTask(detect) returned error: %v", err)
	}
	m.mu.RLock()
	pool := m.workerPools["route-detect"]
	_, inDepth := m.depthEngines["route-detect"]
	m.mu.RUnlock()
	if pool == nil {
		t.Error("expected worker pool registered for detect task")
	}
	if inDepth {
		t.Error("detect task should NOT create a depth engine")
	}

	// 清理
	m.mu.RLock()
	e := m.depthEngines["route-depth"]
	p := m.workerPools["route-detect"]
	m.mu.RUnlock()
	if e != nil {
		e.Destroy()
	}
	if p != nil {
		p.Stop()
	}
}

// TestManager_UnregisterModel_DepthEngine 验证 UnregisterModel 同时清理
// depthEngines：修复前 depth 模型不在 workerPools 中，UnregisterModel 直接返回
// "not found"，导致 depth 引擎永久驻留 depthEngines 且不调用 Destroy()（与修复
// 前的 workerPools 同类泄漏）。API 的 DeleteModel/ToggleModel/SaveModel 禁用路径
// 以及 scanner 的 DB 保存失败回滚均经此释放资源。
func TestManager_UnregisterModel_DepthEngine(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	destroyed := 0
	RegisterDepthPredictor(
		ModelMeta{Value: "tracked-depth", Label: "TrackedDepth", Task: "depth", Order: 999},
		func(cfg *config.ModelConfig) (vision.DepthPredictor, error) {
			return &trackedDepthPredictor{
				destroyFn: func() {
					mu.Lock()
					destroyed++
					mu.Unlock()
				},
			}, nil
		},
	)
	m := newMinimalManager(t)

	modelCfg := &config.ModelConfig{Type: "tracked-depth", InputSize: 256}
	if err := m.RegisterDepthEngine("dynamic-depth-2", modelCfg); err != nil {
		t.Fatalf("RegisterDepthEngine returned error: %v", err)
	}
	m.mu.RLock()
	engine := m.depthEngines["dynamic-depth-2"]
	m.mu.RUnlock()
	if engine == nil {
		t.Fatal("expected depth engine to be registered")
	}
	if _, exists := m.config.AI.Models["dynamic-depth-2"]; !exists {
		t.Fatal("expected config.AI.Models to contain dynamic-depth-2")
	}

	// UnregisterModel 应成功（修复前返回 "not found"）
	if err := m.UnregisterModel("dynamic-depth-2"); err != nil {
		t.Fatalf("UnregisterModel returned error for depth engine: %v", err)
	}

	// map 条目被删除，config.AI.Models 同步清理
	m.mu.RLock()
	_, exists := m.depthEngines["dynamic-depth-2"]
	m.mu.RUnlock()
	if exists {
		t.Error("depth engine should be removed from depthEngines after UnregisterModel")
	}
	if _, exists := m.config.AI.Models["dynamic-depth-2"]; exists {
		t.Error("config.AI.Models entry should be removed after UnregisterModel")
	}

	// Destroy 被调用（资源释放）
	mu.Lock()
	defer mu.Unlock()
	if destroyed != 1 {
		t.Errorf("expected depth engine Destroy to be called once, got %d", destroyed)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// NewDepthEngineFromConfig 错误路径
// ──────────────────────────────────────────────────────────────────────────

// TestNewDepthEngineFromConfig_UnsupportedType 验证未注册的深度类型返回明确错误。
func TestNewDepthEngineFromConfig_UnsupportedType(t *testing.T) {
	t.Parallel()
	cfg := &config.ModelConfig{
		Type:      "nonexistent-depth-type-xyz",
		ModelPath: "", // 留空跳过文件检查
	}

	engine, err := NewDepthEngineFromConfig(cfg, false, "")
	if err == nil {
		if engine != nil {
			engine.Destroy()
		}
		t.Fatal("expected error for unsupported depth type, got nil")
	}
	if !contains(err.Error(), "unsupported depth model type") {
		t.Errorf("expected 'unsupported depth model type' error, got: %v", err)
	}
	if !contains(err.Error(), "not in depth registry") {
		t.Errorf("expected 'not in depth registry' hint, got: %v", err)
	}
}

// TestNewDepthEngineFromConfig_RegisteredType 验证已注册类型成功创建引擎。
func TestNewDepthEngineFromConfig_RegisteredType(t *testing.T) {
	t.Parallel()
	registerFakePredictors()

	cfg := &config.ModelConfig{
		Type:      fakeDepthType,
		ModelPath: "", // 留空跳过文件检查
	}

	engine, err := NewDepthEngineFromConfig(cfg, false, "")
	if err != nil {
		t.Fatalf("expected success for registered depth type, got error: %v", err)
	}
	if engine == nil {
		t.Fatal("expected non-nil depth engine")
	}
	// 应为 depthEngineAdapter 包装
	if _, ok := engine.(*depthEngineAdapter); !ok {
		t.Errorf("expected *depthEngineAdapter, got %T", engine)
	}
	engine.Destroy()
}

// ──────────────────────────────────────────────────────────────────────────
// RegisterModel / RegisterDepthEngine 测试（通过伪工厂绕过真实模型加载）
// ──────────────────────────────────────────────────────────────────────────

// TestManager_RegisterModel_WithFakeFactory 验证 RegisterModel 通过伪工厂成功注册。
func TestManager_RegisterModel_WithFakeFactory(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newMinimalManager(t)

	modelCfg := &config.ModelConfig{
		Type:      fakePredictorType,
		InputSize: 64,
	}

	// Act
	err := m.RegisterModel("dynamic-model", modelCfg)

	// Assert
	if err != nil {
		t.Fatalf("RegisterModel returned error: %v", err)
	}
	if !m.HasModel("dynamic-model") {
		t.Errorf("expected dynamic-model to be registered")
	}
	// config 也应被更新
	if _, exists := m.config.AI.Models["dynamic-model"]; !exists {
		t.Errorf("expected config.AI.Models to contain dynamic-model")
	}

	// 清理：手动停止新注册的 pool（避免 goroutine 泄漏）
	m.mu.RLock()
	pool := m.workerPools["dynamic-model"]
	m.mu.RUnlock()
	if pool != nil {
		pool.Stop()
	}
}

// TestManager_RegisterModel_HotSwap 验证 RegisterModel 替换已存在的模型（热更新）。
func TestManager_RegisterModel_HotSwap(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newMinimalManager(t)

	// 注册一次
	cfg1 := &config.ModelConfig{Type: fakePredictorType, InputSize: 64}
	if err := m.RegisterModel("swap-model", cfg1); err != nil {
		t.Fatalf("first RegisterModel failed: %v", err)
	}

	m.mu.RLock()
	firstPool := m.workerPools["swap-model"]
	m.mu.RUnlock()
	if firstPool == nil {
		t.Fatal("expected first pool to be created")
	}

	// 再次注册同一 key（热更新）
	cfg2 := &config.ModelConfig{Type: fakePredictorType, InputSize: 128}
	if err := m.RegisterModel("swap-model", cfg2); err != nil {
		t.Fatalf("second RegisterModel failed: %v", err)
	}

	m.mu.RLock()
	secondPool := m.workerPools["swap-model"]
	m.mu.RUnlock()

	// Assert: 池应被替换为新实例
	if secondPool == nil {
		t.Fatal("expected new pool after hot-swap")
	}
	if secondPool == firstPool {
		t.Errorf("expected pool to be replaced during hot-swap")
	}

	// 清理
	secondPool.Stop()
	// firstPool 已在 RegisterModel 中被 Stop
}

// TestManager_RegisterModel_RunningManager 验证 running 状态下注册的池会自动 Start。
func TestManager_RegisterModel_RunningManager(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newTestManager(t)
	t.Cleanup(func() { m.Stop() })

	if err := m.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	modelCfg := &config.ModelConfig{Type: fakePredictorType, InputSize: 64}
	if err := m.RegisterModel("runtime-model", modelCfg); err != nil {
		t.Fatalf("RegisterModel on running manager failed: %v", err)
	}
	if !m.HasModel("runtime-model") {
		t.Errorf("expected runtime-model to be registered")
	}
	// Manager.Stop() 会在 t.Cleanup 中停止该 pool
}

// TestManager_RegisterModel_InvalidType 验证未注册类型返回错误。
func TestManager_RegisterModel_InvalidType(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	modelCfg := &config.ModelConfig{
		Type:      "totally-unknown-type-xyz",
		ModelPath: "",
	}

	err := m.RegisterModel("bad-model", modelCfg)
	if err == nil {
		t.Fatal("expected error for unknown model type, got nil")
	}
	if m.HasModel("bad-model") {
		t.Errorf("expected bad-model to NOT be registered on failure")
	}
}

// TestManager_RegisterDepthEngine_WithFakeFactory 验证 RegisterDepthEngine 成功注册。
func TestManager_RegisterDepthEngine_WithFakeFactory(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newMinimalManager(t)

	modelCfg := &config.ModelConfig{
		Type:      fakeDepthType,
		InputSize: 256,
	}

	// Act
	err := m.RegisterDepthEngine("dynamic-depth", modelCfg)

	// Assert
	if err != nil {
		t.Fatalf("RegisterDepthEngine returned error: %v", err)
	}
	m.mu.RLock()
	engine := m.depthEngines["dynamic-depth"]
	m.mu.RUnlock()
	if engine == nil {
		t.Fatal("expected depth engine to be registered")
	}
	if _, exists := m.config.AI.Models["dynamic-depth"]; !exists {
		t.Errorf("expected config.AI.Models to contain dynamic-depth")
	}
	// 清理
	engine.Destroy()
}

// TestManager_RegisterDepthEngine_HotSwap 验证 RegisterDepthEngine 替换旧引擎。
func TestManager_RegisterDepthEngine_HotSwap(t *testing.T) {
	t.Parallel()
	registerFakePredictors()
	m := newMinimalManager(t)

	// 注册第一个
	cfg1 := &config.ModelConfig{Type: fakeDepthType}
	if err := m.RegisterDepthEngine("swap-depth", cfg1); err != nil {
		t.Fatalf("first RegisterDepthEngine failed: %v", err)
	}
	m.mu.RLock()
	firstEngine := m.depthEngines["swap-depth"]
	m.mu.RUnlock()

	// 热替换
	cfg2 := &config.ModelConfig{Type: fakeDepthType}
	if err := m.RegisterDepthEngine("swap-depth", cfg2); err != nil {
		t.Fatalf("second RegisterDepthEngine failed: %v", err)
	}
	m.mu.RLock()
	secondEngine := m.depthEngines["swap-depth"]
	m.mu.RUnlock()

	// Assert: 引擎应被替换
	if secondEngine == nil {
		t.Fatal("expected new engine after hot-swap")
	}
	if secondEngine == firstEngine {
		t.Errorf("expected engine to be replaced during hot-swap")
	}
	// 清理
	secondEngine.Destroy()
}

// TestManager_RegisterDepthEngine_InvalidType 验证未注册的深度类型返回错误。
func TestManager_RegisterDepthEngine_InvalidType(t *testing.T) {
	t.Parallel()
	m := newMinimalManager(t)

	modelCfg := &config.ModelConfig{
		Type:      "nonexistent-depth-type-xyz",
		ModelPath: "",
	}

	err := m.RegisterDepthEngine("bad-depth", modelCfg)
	if err == nil {
		t.Fatal("expected error for unknown depth type, got nil")
	}
	m.mu.RLock()
	_, exists := m.depthEngines["bad-depth"]
	m.mu.RUnlock()
	if exists {
		t.Errorf("expected bad-depth to NOT be registered on failure")
	}
}
