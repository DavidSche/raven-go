package cvat

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/logger"

	"go.uber.org/zap"
)

var (
	_ integration.Driver          = (*CvatDriver)(nil)
	_ integration.WebhookConsumer = (*CvatDriver)(nil)
	_ integration.HealthChecker   = (*CvatDriver)(nil)
)

// CvatDriver — CVAT 集成驱动
type CvatDriver struct {
	config  map[string]any
	service *integration.InferenceService
	client  *Client

	modelVersion string
	modelKey     string
	cvatURL      string
	authMode     string

	defaultThreshold  float64
	defaultCleanup    CleanupPolicy
	convMaskToPoly    bool
	maxConcurrentJobs int
	frameBatchSize    int
	dataDir           string

	// exportPollInterval 轮询 CVAT 异步导出请求状态的间隔（测试可注入更小值确定性驱动轮询）
	exportPollInterval time.Duration

	// 标签映射器（缓存粒度: project+task+etag）
	labelMapper *LabelMapper

	// Job 级写入锁（引用计数 + TTL 清理）
	jobLockMgr *JobLockManager

	// Webhook 幂等缓存
	idempotencyCache *IdempotencyCache

	// Webhook ID（注册后由 CVAT 返回）
	webhookID *int

	// Webhook 签名验证器（懒加载）
	webhookVerifier integration.SignatureVerifier

	// 运行中的 Handle（仅内存，完成后持久化到 annotateStore）
	runningHandles map[string]*AnnotateHandle
	runningMu      sync.RWMutex

	// 导出相关（纯内存，不持久化）
	exportRuns    map[string]*exportHandle
	exportMu      sync.RWMutex
	exportRootDir string

	// 持久化存储
	annotateStore   AnnotateStore
	checkpointStore CheckpointStore

	started bool
	mu      sync.RWMutex
	log     *zap.SugaredLogger
}

// NewCvatDriver 创建 CVAT Driver（工厂函数）
func NewCvatDriver(config map[string]any, service *integration.InferenceService) (integration.Driver, error) {
	d := &CvatDriver{
		config:  config,
		service: service,
		log:     logger.With(zap.String("component", "cvat_driver")),
	}

	// 解析配置
	d.cvatURL = getString(config, "cvat_url", "http://localhost:8080")
	d.authMode = getString(config, "auth_mode", "token")
	d.modelKey = getString(config, "model_key", "")
	d.modelVersion = getString(config, "model_version", "")
	d.defaultThreshold = getFloat(config, "threshold", 0.5)
	d.defaultCleanup = CleanupPolicy(getString(config, "cleanup", "replace_auto"))
	d.convMaskToPoly = getBool(config, "conv_mask_to_poly", false)
	d.maxConcurrentJobs = getInt(config, "max_concurrent_jobs", 4)
	d.frameBatchSize = getInt(config, "frame_batch_size", 10)
	d.dataDir = getString(config, "data_dir", "./data/cvat")
	d.exportPollInterval = exportPollIntervalDefault

	// 创建 HTTP 客户端
	d.client = NewClient(d.cvatURL, d.log)
	switch d.authMode {
	case "basic":
		basicUser := getString(config, "basic_user", "")
		basicPass := getString(config, "basic_pass", "")
		if basicUser == "" || basicPass == "" {
			return nil, fmt.Errorf("cvat driver: basic auth requires basic_user and basic_pass")
		}
		d.client.SetBasicAuth(basicUser, basicPass)
	case "pat":
		token := getString(config, "token", "")
		if token == "" {
			return nil, fmt.Errorf("cvat driver: pat auth requires token")
		}
		d.client.SetPATAuth(token)
	case "login":
		username := getString(config, "username", "")
		password := getString(config, "password", "")
		if username == "" || password == "" {
			return nil, fmt.Errorf("cvat driver: login auth requires username and password")
		}
		d.client.SetLoginAuth(username, password)
	default: // token
		token := getString(config, "token", "")
		if token == "" {
			return nil, fmt.Errorf("cvat driver: token auth requires token")
		}
		d.client.SetTokenAuth(token)
	}

	// 初始化组件
	d.labelMapper = NewLabelMapper()
	d.jobLockMgr = NewJobLockManager(30 * time.Minute)
	d.idempotencyCache = NewIdempotencyCache(24 * time.Hour)
	d.runningHandles = make(map[string]*AnnotateHandle)
	d.exportRuns = make(map[string]*exportHandle)
	d.exportRootDir = getString(config, "export_root_dir", "./data/cvat/exports")

	return d, nil
}

// GetClient 返回 CVAT API 客户端（用于同步操作）
func (d *CvatDriver) GetClient() *Client {
	return d.client
}

// Type 返回驱动类型
func (d *CvatDriver) Type() string {
	return "cvat"
}

// Start 启动驱动
func (d *CvatDriver) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.started {
		return nil
	}

	// login 模式：启动时自动登录获取 token
	if d.authMode == "login" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := d.client.Login(ctx); err != nil {
			return fmt.Errorf("cvat login: %w", err)
		}
		d.log.Infow("cvat login successful")
	}

	// 初始化存储
	var err error
	d.annotateStore, err = NewBoltAnnotateStore(d.dataDir)
	if err != nil {
		return fmt.Errorf("init annotate store: %w", err)
	}

	d.checkpointStore, err = NewFileCheckpointStore(d.dataDir)
	if err != nil {
		return fmt.Errorf("init checkpoint store: %w", err)
	}

	// 先标记 started，再恢复任务：recoverRunningTasks → resumeAnnotateJob → AnnotateJob
	// 内部检查 !d.started，若设置在 recover 之后则所有恢复请求都会失败
	d.started = true

	// 恢复未完成的任务
	d.recoverRunningTasks()

	// 启动 TTL 清理
	go d.ttlCleanupLoop()

	d.log.Infow("cvat driver started",
		"url", d.cvatURL,
		"authMode", d.authMode,
		"modelKey", d.modelKey,
		"cleanup", d.defaultCleanup,
	)
	return nil
}

// Stop 停止驱动
func (d *CvatDriver) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.started {
		return nil
	}

	// 取消所有运行中的任务
	d.runningMu.Lock()
	for _, handle := range d.runningHandles {
		if handle.cancel != nil {
			handle.cancel()
		}
	}
	d.runningMu.Unlock()

	// 取消所有运行中的导出
	d.cancelAllExport()

	// 注销 Webhook
	if d.webhookID != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := d.client.DeleteWebhook(ctx, *d.webhookID); err != nil {
			d.log.Warnw("failed to delete webhook", "id", *d.webhookID, "error", err)
		}
		cancel()
	}

	d.jobLockMgr.Stop()
	d.idempotencyCache.Stop()
	d.started = false
	d.log.Infow("cvat driver stopped")
	return nil
}

// Health 健康检查
func (d *CvatDriver) Health() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return d.client.HealthCheck(ctx)
}

func (d *CvatDriver) isStarted() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.started
}
