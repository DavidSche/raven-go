package scenario

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/seed"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/fsnotify/fsnotify"
	"go.uber.org/zap"
)

// PackageWatcher 监听 scene_packages 目录变化，自动增量同步到数据库
type PackageWatcher struct {
	store       store.Store
	watcher     *fsnotify.Watcher
	done        chan struct{}
	stopOnce    sync.Once
	mu          sync.Mutex
	debounce    time.Duration
	packagesDir string
	log         *zap.SugaredLogger
}

// NewPackageWatcher 创建场景包目录监听器
func NewPackageWatcher(s store.Store, packagesDir string) (*PackageWatcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	pw := &PackageWatcher{
		store:       s,
		watcher:     watcher,
		done:        make(chan struct{}),
		debounce:    2 * time.Second,
		packagesDir: packagesDir,
		log:         logger.With(zap.String("component", "package-watcher")),
	}

	return pw, nil
}

// Start 启动目录监听
func (pw *PackageWatcher) Start(ctx context.Context) error {
	// M20: 根目录监听失败时返回 error，不再静默失效
	if err := pw.watcher.Add(pw.packagesDir); err != nil {
		return fmt.Errorf("failed to watch scene_packages dir %s: %w", pw.packagesDir, err)
	}

	// 监听已有的子目录
	dirs := listSubDirs(pw.packagesDir)
	for _, dir := range dirs {
		if err := pw.watcher.Add(dir); err != nil {
			pw.log.Warnw("failed to watch scene_packages subdir", "dir", dir, "error", err)
		}
	}

	go pw.watchLoop(ctx)

	pw.log.Infow("scene_packages watcher started", "dir", pw.packagesDir)
	return nil
}

// Stop 停止目录监听（幂等，重复调用安全）
func (pw *PackageWatcher) Stop() {
	pw.stopOnce.Do(func() {
		close(pw.done)
		_ = pw.watcher.Close()
	})
}

func (pw *PackageWatcher) watchLoop(ctx context.Context) {
	var debounceTimer *time.Timer
	var debounceC <-chan time.Time

	// M20: 定期 fallback 全量 sync（每 5 分钟），兜底 fsnotify 丢事件
	fallbackTicker := time.NewTicker(5 * time.Minute)
	defer fallbackTicker.Stop()

	for {
		select {
		case <-pw.done:
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			return

		case <-ctx.Done():
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			return

		case event, ok := <-pw.watcher.Events:
			if !ok {
				return
			}
			if event.Has(fsnotify.Create) || event.Has(fsnotify.Write) || event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
				// 新建子目录时添加监听
				if event.Has(fsnotify.Create) {
					if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
						_ = pw.watcher.Add(event.Name)
					}
				}
				// 防抖：重置定时器
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				debounceTimer = time.NewTimer(pw.debounce)
				debounceC = debounceTimer.C
			}

		case err, ok := <-pw.watcher.Errors:
			if !ok {
				return
			}
			pw.log.Warnw("scene_packages watcher error", "error", err)
			// M19: watcher 错误后也触发防抖 sync 兜底（内核队列溢出等可能丢事件）
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.NewTimer(pw.debounce)
			debounceC = debounceTimer.C

		case <-debounceC:
			// M19: sync 失败时安排一次重试
			if err := pw.sync(ctx); err != nil {
				pw.log.Warnw("sync failed, scheduling retry", "error", err)
				debounceTimer = time.NewTimer(pw.debounce)
				debounceC = debounceTimer.C
			} else {
				debounceC = nil
			}

		case <-fallbackTicker.C:
			// M20: 定期 fallback 全量 sync
			if err := pw.sync(ctx); err != nil {
				pw.log.Warnw("fallback sync failed", "error", err)
			}
		}
	}
}

func (pw *PackageWatcher) sync(ctx context.Context) error {
	pw.mu.Lock()
	defer pw.mu.Unlock()

	if err := seed.SyncScenePackagesFromDir(ctx, pw.store, pw.packagesDir); err != nil {
		pw.log.Warnw("failed to sync scene_packages", "error", err)
		return err
	}
	pw.log.Debugw("scene_packages synced successfully")
	return nil
}

// listSubDirs 列出目录下的子目录
func listSubDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, filepath.Join(dir, entry.Name()))
		}
	}
	return dirs
}
