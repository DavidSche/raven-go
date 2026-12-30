package labelstudio

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/utils"

	"go.uber.org/zap"
)

const (
	maxImageSize     = 50 * 1024 * 1024
	maxImageWidth    = 10000
	maxImageHeight   = 10000
	defaultLSURL     = "http://localhost:8080"
	defaultPushDelay = 2 * time.Second
)

var (
	_ integration.Driver             = (*LabelStudioDriver)(nil)
	_ integration.PredictionProvider = (*LabelStudioDriver)(nil)
	_ integration.SetupProvider      = (*LabelStudioDriver)(nil)
	_ integration.WebhookConsumer    = (*LabelStudioDriver)(nil)
	_ integration.EventPublisher     = (*LabelStudioDriver)(nil)
)

type ProjectState struct {
	LabelConfig  string
	ModelVersion string
}

type pushEntry struct {
	Project string
	Payload map[string]any
}

type LabelStudioDriver struct {
	config  map[string]any
	cfg     Config
	service *integration.InferenceService

	modelVersion string
	modelKey     string
	lsURL        string

	maskSimplify      bool
	maskSimplifyScale int // downsample factor (e.g., 4 means 1/4 resolution)

	projects map[string]*ProjectState
	mu       sync.RWMutex
	started  bool
	log      *zap.SugaredLogger

	httpClient *http.Client

	pushQueue  chan *pushEntry
	pushWg     sync.WaitGroup
	pushCancel context.CancelFunc

	predictMu sync.Mutex

	// pushRetryDelay 推送重试基础退避（每次翻倍）。生产默认 1s；测试可注入更小值确定性验证重试契约（P2-S21 先例）。
	pushRetryDelay time.Duration

	authMu         sync.RWMutex
	accessToken    string
	accessTokenExp time.Time
	authMode       string

	annotateRuns map[string]*annotateHandle
	annotateMu   sync.RWMutex

	exportRuns    map[string]*exportHandle
	exportMu      sync.RWMutex
	exportRootDir string
}

const (
	authModePAT        = "pat"
	tokenRefreshMargin = 60 * time.Second
)

func NewLabelStudioDriver(cfg map[string]any, service *integration.InferenceService) (integration.Driver, error) {
	// 使用强类型 Config 结构解析
	c := DefaultConfig()
	if err := c.DecodeFromMap(cfg); err != nil {
		return nil, fmt.Errorf("parse labelstudio config: %w", err)
	}

	// M25: authMode 已收口为 pat（legacy/token 直连认证已删除）
	authMode := authModePAT

	// TLS 配置：VerifyTLS=true → 验证证书（安全默认）
	// VerifyTLS=false → 跳过验证（自签名证书场景）
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: !c.VerifyTLS,
		},
	}

	return &LabelStudioDriver{
		config:            cfg,
		cfg:               *c,
		service:           service,
		modelVersion:      c.ModelVersion,
		modelKey:          c.ModelKey,
		lsURL:             strings.TrimRight(c.LSURL, "/"),
		authMode:          authMode,
		maskSimplify:      c.MaskSimplify,
		maskSimplifyScale: c.MaskSimplifyScale,
		projects:          make(map[string]*ProjectState),
		httpClient:        &http.Client{Timeout: 30 * time.Second, Transport: transport},
		log:               logger.With(zap.String("component", "labelstudio_driver")),
		annotateRuns:      make(map[string]*annotateHandle),
		exportRuns:        make(map[string]*exportHandle),
		exportRootDir:     getString(cfg, "export_root_dir", "./exports"),
		pushRetryDelay:    1 * time.Second,
	}, nil
}

func (d *LabelStudioDriver) Type() string {
	return "label_studio"
}

func (d *LabelStudioDriver) Start() error {
	d.mu.Lock()
	d.started = true
	d.mu.Unlock()

	d.startPushWorker()
	d.log.Infow("label studio driver started", "modelVersion", d.modelVersion, "modelKey", d.modelKey, "lsURL", utils.SanitizeURL(d.lsURL), "authMode", d.authMode, "maskSimplify", d.maskSimplify, "maskSimplifyScale", d.maskSimplifyScale)
	return nil
}

func (d *LabelStudioDriver) Stop() error {
	if d.pushCancel != nil {
		d.pushCancel()
	}
	d.pushWg.Wait()

	d.cancelAllAnnotate()
	d.cancelAllExport()

	d.mu.Lock()
	d.started = false
	d.projects = make(map[string]*ProjectState)
	d.mu.Unlock()

	d.httpClient.CloseIdleConnections()

	d.authMu.Lock()
	d.accessToken = ""
	d.accessTokenExp = time.Time{}
	d.authMu.Unlock()

	d.log.Infow("label studio driver stopped")
	return nil
}

func (d *LabelStudioDriver) Health() error {
	if !d.isStarted() {
		return fmt.Errorf("driver not started")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", d.lsURL+"/api/health", nil)
	if err != nil {
		return fmt.Errorf("health check request: %w", err)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("health check connection: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check status: %d", resp.StatusCode)
	}

	return nil
}

func (d *LabelStudioDriver) isStarted() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.started
}
