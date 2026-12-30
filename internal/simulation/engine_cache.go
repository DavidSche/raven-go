package simulation

import (
	"context"
	"errors"
	"image"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// cachedEngine 包装 inference.Engine，附加 LRU/TTL 元数据与串行化锁。
//
// ONNX Runtime session 非线程安全，同一 Engine 并发 Predict 会触发内部状态竞争，
// 因此每个 cachedEngine 持有独立 sync.Mutex，调用方通过 Predict 方法进入临界区。
//
// stopped 置位表示底层 Engine 已被销毁（drain/淘汰/TTL 过期），此时仍持有本条目引用
// 的 goroutine（如排队等待 ce.mu 的 Predict）必须快速失败，不得触碰已销毁的 session。
//
// 字段锁归属（跨锁审计结论，新增访问必须遵循）：
//   - engine/key：构造后只读（engine 经 c.mu 发布入 map，读取经 ce.mu）
//   - lastUsed/stopped：全部访问经 ce.mu（touchLocked/touch 写、lastUsedAt 读、Predict/destroyEngine）
//   - seq：全部访问经 c.mu（GetOrCreate 持锁分配、evictLocked 持锁读取）
type cachedEngine struct {
	engine   inference.Engine
	key      string
	lastUsed time.Time
	seq      int64 // 插入序号：lastUsed 时钟粒度相同时（Windows 高负载下可能退化）打破 LRU 平局
	stopped  bool  // 底层 Engine 已销毁；Predict 持锁检查，置位后返回 ErrCacheStopped
	mu       sync.Mutex
}

// Predict 在持锁状态下调用底层 Engine.Predict，保证串行。
//
// 若条目已停止（底层 Engine 被 drain/淘汰/TTL 销毁），直接返回 ErrCacheStopped，
// 封堵"排队等待 ce.mu 的 Predict 在销毁后才拿到锁、对已销毁 session 执行"的边界：
// 销毁路径（destroyEngine）先置位 stopped 再 Destroy，Predict 拿到锁后必然先看到 stopped。
func (ce *cachedEngine) Predict(img image.Image) ([]*types.Detection, error) {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	if ce.stopped {
		return nil, ErrCacheStopped
	}
	ce.touchLocked()
	return ce.engine.Predict(img)
}

// touchLocked 更新最近使用时间。调用方必须已持有 ce.mu（Predict 路径）。
func (ce *cachedEngine) touchLocked() {
	ce.lastUsed = time.Now()
}

// touch 更新最近使用时间（内部加锁）。供 GetOrCreate 命中路径使用：该路径持 c.mu，
// 若直接在 c.mu 下写 ce.lastUsed，会与 Predict 在 ce.mu 下的写入构成数据竞争
// （time.Time 为多字结构，无锁读写可能撕裂出损坏值）。统一经 ce.mu 后所有访问互斥。
func (ce *cachedEngine) touch() {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	ce.touchLocked()
}

// lastUsedAt 读取最近使用时间（内部加锁）。供 LRU 淘汰、TTL 过期与 Snapshot 等
// map 级决策使用——与 Predict/touch 的写入互斥，封堵 lastUsed 跨锁读写的既有数据竞争。
func (ce *cachedEngine) lastUsedAt() time.Time {
	ce.mu.Lock()
	defer ce.mu.Unlock()
	return ce.lastUsed
}

// EngineCache 以 LRU + idle TTL 双策略缓存 inference.Engine 实例。
//
// 设计要点：
//   - maxEntries: 缓存上限，超出后淘汰 lastUsed 最早的项（LRU）
//   - idleTTL:    空闲存活时长，超过后由后台清理 goroutine 销毁
//   - 每个 cachedEngine 自带 sync.Mutex 串行化 Predict
//   - 锁序：c.mu → ce.mu（GetOrCreate 命中/淘汰/TTL/Snapshot 在 c.mu 临界区内取 ce.mu）；
//     ce.mu 临界区（Predict/destroyEngine）内绝不取 c.mu，且 Engine 回调不触缓存——无死锁环
type EngineCache struct {
	maxEntries int
	idleTTL    time.Duration
	mu         sync.Mutex
	entries    map[string]*cachedEngine
	sf         singleflight.Group
	nextSeq    int64            // 单调插入序号，见 cachedEngine.seq
	now        func() time.Time // 可注入时钟（默认 time.Now），测试钉住 TTL 边界用
	log        *zap.SugaredLogger

	// 后台清理 goroutine 生命周期管理（M18 模式，与 notification.Service 对齐）：
	//   - startOnce：StartCleanup 幂等（重复调用安全，首次生效）
	//   - stopOnce：  Stop 幂等（重复调用不重复销毁）
	//   - cleanupCancel：Stop 触发的内部取消（与外部 ctx 独立）
	//   - cleanupWg：   Stop 等待 goroutine 退出，保证无残留
	//   - stopped：    drain 后置位，缓存进入终态：拒绝新 GetOrCreate、StartCleanup 不再启动 goroutine
	startOnce     sync.Once
	stopOnce      sync.Once
	cleanupCancel context.CancelFunc
	cleanupWg     sync.WaitGroup
	stopped       bool
}

// ErrCacheStopped 缓存已停止（Stop 或 ctx 取消后）：拒绝创建新引擎（GetOrCreate），
// 且已取出条目的 Predict 同样快速失败（底层 Engine 可能已被销毁）。
var ErrCacheStopped = errors.New("engine cache is stopped")

// NewEngineCache 创建 EngineCache。
func NewEngineCache(maxEntries int, idleTTL time.Duration) *EngineCache {
	return &EngineCache{
		maxEntries: maxEntries,
		idleTTL:    idleTTL,
		entries:    make(map[string]*cachedEngine),
		now:        time.Now,
		log:        logger.With(zap.String("component", "simulation_engine_cache")),
	}
}

// GetOrCreate 查询缓存：命中则返回已有项（cacheHit=true）；
// 未命中则调用 create 构建新 Engine 并存入（cacheHit=false）。
// 构建失败时缓存不写入，错误透传给调用方。
//
// 使用 singleflight 去重并发 create 调用：同一 key 的并发 miss 只会触发一次
// Engine 构建，其余 goroutine 共享结果，避免 Engine 泄漏。
func (c *EngineCache) GetOrCreate(key string, create func() (inference.Engine, error)) (*cachedEngine, bool, error) {
	c.mu.Lock()
	if c.stopped {
		// 终态拒绝：停止后不再接纳新引擎（避免新插入条目无人 drain 而泄漏）
		c.mu.Unlock()
		return nil, false, ErrCacheStopped
	}
	if ce, ok := c.entries[key]; ok {
		ce.touch() // 经 ce.mu 写入，与 Predict 的写入互斥（见 cachedEngine.touch 注释）
		c.mu.Unlock()
		return ce, true, nil
	}
	c.mu.Unlock()

	v, err, _ := c.sf.Do(key, func() (any, error) {
		engine, err := create()
		if err != nil {
			return nil, err
		}

		ce := &cachedEngine{
			engine:   engine,
			key:      key,
			lastUsed: time.Now(),
		}

		c.mu.Lock()
		// 终态二次检查：create 期间缓存被 Stop/drain，刚构建的引擎不得入库，就地销毁
		if c.stopped {
			c.mu.Unlock()
			engine.Destroy()
			return nil, ErrCacheStopped
		}
		// Double-check：在 singleflight 执行期间，可能有另一轮已写入同 key 的条目
		if existing, ok := c.entries[key]; ok {
			c.mu.Unlock()
			engine.Destroy()
			return existing, nil
		}
		ce.seq = c.nextSeq // 持锁分配：singleflight 下不同 key 的 create 并发执行，锁外自增会数据竞争
		c.nextSeq++
		c.entries[key] = ce
		c.evictLocked()
		c.mu.Unlock()

		c.log.Infow("engine created and cached", "key", key, "total", len(c.entries))
		return ce, nil
	})
	if err != nil {
		return nil, false, err
	}
	return v.(*cachedEngine), false, nil
}

// evictLocked 在持锁状态下执行 LRU 淘汰。调用方必须持有 c.mu。
func (c *EngineCache) evictLocked() {
	for len(c.entries) > c.maxEntries {
		var oldestKey string
		var oldestTime time.Time
		var oldestSeq int64
		for k, ce := range c.entries {
			// lastUsed 严格更早 → 更旧；时钟粒度相同（相等）→ 插入序号更早者更旧，
			// 避免 map 无序迭代在时间戳相同时随机驱逐新项（既有 flaky：LRU 测试偶发丢失 b）
			// lastUsed 经 ce.mu 读取（与 Predict/touch 的写入互斥，见 lastUsedAt）
			lu := ce.lastUsedAt()
			if oldestKey == "" || lu.Before(oldestTime) ||
				(lu.Equal(oldestTime) && ce.seq < oldestSeq) {
				oldestKey = k
				oldestTime = lu
				oldestSeq = ce.seq
			}
		}
		if oldestKey == "" {
			return
		}
		ce := c.entries[oldestKey]
		delete(c.entries, oldestKey)
		c.mu.Unlock()
		c.destroyEngine(ce)
		c.log.Infow("engine evicted (LRU)", "key", oldestKey)
		c.mu.Lock()
	}
}

// StartCleanup 启动后台 goroutine，周期性扫描并销毁超过 idleTTL 的缓存项。
//
// 生命周期：ctx 被取消或调用 Stop() 时 goroutine 退出，并 drain 全部缓存引擎（逐个 Destroy）。
// 幂等：重复调用仅首次生效（startOnce），与 notification.Service.StartCleanup 语义一致。
func (c *EngineCache) StartCleanup(ctx context.Context, interval time.Duration) {
	c.startOnce.Do(func() {
		c.mu.Lock()
		if c.stopped {
			// 已停止的缓存不可复活清理 goroutine
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()

		cleanupCtx, cancel := context.WithCancel(ctx)
		// 持锁写入：Stop 可能在 StartCleanup 尚未返回时并发执行，
		// 两个 sync.Once 之间无跨字段同步，用 c.mu 保证 cancel 的读写有序。
		c.mu.Lock()
		c.cleanupCancel = cancel
		c.mu.Unlock()

		c.cleanupWg.Add(1)
		go func() {
			defer c.cleanupWg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-cleanupCtx.Done():
					// 退出前 drain：无论 ctx 取消还是 Stop 触发，缓存引擎都得到确定性销毁，
					// 避免 ONNX Runtime session 原生资源在服务关闭后仍驻留（主进程靠退出掩盖、
					// 测试/嵌入式场景为真实泄漏）。
					c.drain()
					return
				case <-ticker.C:
					c.cleanupExpired()
				}
			}
		}()
	})
}

// Stop 终止后台清理 goroutine（等待其退出）并销毁缓存中的全部引擎。
//
// 幂等：重复调用不重复销毁（stopOnce）。即使从未调用过 StartCleanup 也可安全调用
// （无 goroutine 可等，仅 drain 现存条目）。Stop 后缓存进入终态：为空、拒绝新插入
// （GetOrCreate 返回 ErrCacheStopped）、StartCleanup 不再启动 goroutine。
func (c *EngineCache) Stop() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		cancel := c.cleanupCancel
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		c.cleanupWg.Wait()
		c.drain()
	})
}

// drain 清空缓存并逐个销毁引擎（经 destroyEngine：置位 stopped + 等待 in-flight Predict）。
// 关闭路径无新请求，ce.mu 等待只会极短。
func (c *EngineCache) drain() {
	c.mu.Lock()
	entries := c.entries
	c.entries = make(map[string]*cachedEngine)
	c.stopped = true // 终态：后续 GetOrCreate/StartCleanup 一律拒绝
	c.mu.Unlock()

	for _, ce := range entries {
		c.destroyEngine(ce)
		c.log.Infow("engine destroyed on shutdown", "key", ce.key)
	}
}

// destroyEngine 销毁单个条目：全程持 ce.mu，先置位 stopped 再 Destroy。
// 两个作用：
//  1. 等待可能的 in-flight Predict 完成后才销毁底层 session（避免 Destroy 与运行中的
//     Predict 竞争）；
//  2. 置位 stopped 后，排队等待 ce.mu 的 Predict 拿到锁时必然看到 stopped 而快速失败，
//     封堵"对已销毁引擎执行"的边界。
func (c *EngineCache) destroyEngine(ce *cachedEngine) {
	ce.mu.Lock()
	ce.stopped = true
	ce.engine.Destroy()
	ce.mu.Unlock()
}

// cleanupExpired 执行一轮 TTL 清理。
// 过期判定为严格大于（now.Sub(lastUsed) > idleTTL）：恰好等于 idleTTL 的条目保留。
// 时钟经构造函数注入；防御绕过构造函数的零值缓存（now 为 nil）。
func (c *EngineCache) cleanupExpired() {
	c.mu.Lock()
	// 防御零值缓存（绕过 NewEngineCache）：now 的补默认写入必须持 c.mu——
	// 否则并发 cleanupExpired 会同时写 c.now 构成数据竞争（生产缓存构造时已置位，
	// 此 guard 仅在零值缓存上触发）。
	if c.now == nil {
		c.now = time.Now
	}
	now := c.now()
	var expired []*cachedEngine
	for k, ce := range c.entries {
		if now.Sub(ce.lastUsedAt()) > c.idleTTL { // lastUsed 经 ce.mu 读取，与写入互斥
			expired = append(expired, ce)
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()

	for _, ce := range expired {
		c.destroyEngine(ce)
		c.log.Infow("engine expired (TTL)", "key", ce.key)
	}
}

// Snapshot 返回当前缓存项的 key 与 lastUsed 快照（仅供调试/观察，无生产调用点）。
// lastUsed 经 ce.mu 读取（与写入互斥）：若有 in-flight Predict 会按条目短暂等待，
// 因仅调试路径使用可接受。
func (c *EngineCache) Snapshot() []CacheEntryInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]CacheEntryInfo, 0, len(c.entries))
	for _, ce := range c.entries {
		out = append(out, CacheEntryInfo{Key: ce.key, LastUsed: ce.lastUsedAt()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastUsed.After(out[j].LastUsed) })
	return out
}

// CacheEntryInfo 缓存项观察信息。
type CacheEntryInfo struct {
	Key      string
	LastUsed time.Time
}
