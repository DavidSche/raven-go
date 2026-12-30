package cvat

import (
	"sync"
	"time"
)

// lockEntry — 带引用计数和最后访问时间的锁条目
type lockEntry struct {
	mu         sync.Mutex
	refCount   int64     // 引用计数：>0 时不允许回收
	lastAccess time.Time // 最后访问时间
}

// JobLockManager — Job 级互斥锁（引用计数 + TTL 清理）
// 保证同一个 Job 的 PATCH annotations 串行执行
type JobLockManager struct {
	locks   map[int]*lockEntry
	mu      sync.Mutex
	ttl     time.Duration // 默认 30min
	cleanup *time.Ticker
	stopCh  chan struct{}
}

// NewJobLockManager 创建 Job 锁管理器
func NewJobLockManager(ttl time.Duration) *JobLockManager {
	if ttl == 0 {
		ttl = 30 * time.Minute
	}
	m := &JobLockManager{
		locks:  make(map[int]*lockEntry),
		ttl:    ttl,
		stopCh: make(chan struct{}),
	}
	m.cleanup = time.NewTicker(5 * time.Minute)
	go m.cleanupLoop()
	return m
}

// Acquire 获取 Job 锁（增加引用计数，返回释放函数）
// 用法：release := mgr.Acquire(jobID); defer release()
func (m *JobLockManager) Acquire(jobID int) (release func()) {
	m.mu.Lock()
	entry, ok := m.locks[jobID]
	if !ok {
		entry = &lockEntry{lastAccess: time.Now()}
		m.locks[jobID] = entry
	}
	entry.refCount++
	entry.lastAccess = time.Now()
	m.mu.Unlock()

	entry.mu.Lock()

	released := false
	return func() {
		if released {
			return
		}
		released = true
		entry.mu.Unlock()

		m.mu.Lock()
		entry.refCount--
		entry.lastAccess = time.Now()
		m.mu.Unlock()
	}
}

// Stop 停止清理协程
func (m *JobLockManager) Stop() {
	close(m.stopCh)
	m.cleanup.Stop()
}

// cleanupLoop 定期清理超时且无引用的锁条目
func (m *JobLockManager) cleanupLoop() {
	for {
		select {
		case <-m.stopCh:
			return
		case <-m.cleanup.C:
			m.cleanExpired()
		}
	}
}

// cleanExpired 清理超过 TTL 且 refCount==0 的条目
func (m *JobLockManager) cleanExpired() {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()

	for id, entry := range m.locks {
		if entry.refCount == 0 && now.Sub(entry.lastAccess) > m.ttl {
			delete(m.locks, id)
		}
	}
}
