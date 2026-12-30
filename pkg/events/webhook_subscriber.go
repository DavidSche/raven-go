package events

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// webhookQueueSize 是每个 webhook 订阅器的投递队列长度。
// 投递失败（含重试退避）只在投递 goroutine 中发生，事件总线消费线程只做入队，
// 不会再被下游 HTTP 超时/退避拖住（GO-08）。
const webhookQueueSize = 64

// webhookDialTimeout 限制单次建连时间；整体超时由 http.Client.Timeout 控制。
const webhookDialTimeout = 5 * time.Second

type WebhookConfig struct {
	URL         string
	Method      string
	Secret      string
	Timeout     time.Duration
	RetryCount  int
	MinPriority EventPriority
	// AllowPrivateNetworks 允许投递到回环/私网地址（仅测试或受信内网使用）。
	// 默认 false：URL 与解析后的 IP 都不允许指向回环/私网/链路本地/组播地址，
	// 避免攻击者通过订阅器配置把服务端当作 SSRF 跳板。
	AllowPrivateNetworks bool
}

type WebhookSubscriber struct {
	cfg            WebhookConfig
	client         *http.Client
	log            *zap.SugaredLogger
	subMu          sync.Mutex // GO-17: subscriptionID 在 Register/Unregister 间可能并发访问
	subscriptionID uint64
	backoffDelay   func(int) time.Duration

	ctx       context.Context
	cancel    context.CancelFunc
	queue     chan *Event
	stopCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	wg        sync.WaitGroup
	dropped   atomic.Uint64
}

func webhookBackoff(attempt int) time.Duration {
	return time.Duration(attempt+1) * time.Second
}

func isWebhookRetryStatus(statusCode int) bool {
	return statusCode >= 500 ||
		statusCode == http.StatusRequestTimeout ||
		statusCode == http.StatusTooEarly ||
		statusCode == http.StatusTooManyRequests
}

// isWebhookPrivateAddressAllowed 与市场下载的开关保持一致的内网放行语义：
// 默认 fail-closed，显式配置（配置项或环境变量）才允许访问内网地址。
func (c WebhookConfig) isWebhookPrivateAddressAllowed() bool {
	return c.AllowPrivateNetworks || os.Getenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS") == "true"
}

func NewWebhookSubscriber(cfg WebhookConfig) *WebhookSubscriber {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.RetryCount <= 0 {
		cfg.RetryCount = 3
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &WebhookSubscriber{
		cfg:          cfg,
		backoffDelay: webhookBackoff,
		ctx:          ctx,
		cancel:       cancel,
		queue:        make(chan *Event, webhookQueueSize),
		stopCh:       make(chan struct{}),
		log:          logger.With(zap.String("component", "webhook_subscriber")),
	}
	s.client = &http.Client{
		Timeout: cfg.Timeout,
		Transport: &http.Transport{
			DialContext:           s.dialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
	return s
}

// dialContext 在真正建连时再次校验解析结果，防止 DNS rebinding 绕过 URL 校验
// （校验时的解析结果与连接时的解析结果可能不同）。
func (s *WebhookSubscriber) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split webhook address: %w", err)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve webhook host: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("webhook host has no addresses")
	}

	dialer := &net.Dialer{Timeout: webhookDialTimeout}
	var lastErr error
	for _, ip := range ips {
		if !s.cfg.isWebhookPrivateAddressAllowed() && !isPublicWebhookIP(ip.IP) {
			lastErr = fmt.Errorf("webhook address %s is not allowed", ip.IP)
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no allowed webhook address")
	}
	return nil, lastErr
}

func isPublicWebhookIP(ip net.IP) bool {
	return !ip.IsUnspecified() &&
		!ip.IsLoopback() &&
		!ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast()
}

// validateWebhookURL 校验目标 URL：仅允许 http/https，禁止内嵌凭据，
// 非显式放行时禁止指向回环/私网/链路本地/组播地址。
func (s *WebhookSubscriber) validateWebhookURL(ctx context.Context, rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid webhook url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("webhook url scheme %q is not allowed (http/https only)", parsed.Scheme)
	}
	if parsed.Hostname() == "" {
		return fmt.Errorf("webhook url has no host")
	}
	if parsed.User != nil {
		return fmt.Errorf("webhook url must not contain credentials")
	}
	if s.cfg.isWebhookPrivateAddressAllowed() {
		return nil
	}

	// 直接写 IP 的 URL 不会走 DialContext 的域名解析校验，这里单独拦一次。
	if ip := net.ParseIP(strings.Trim(parsed.Hostname(), "[]")); ip != nil {
		if !isPublicWebhookIP(ip) {
			return fmt.Errorf("webhook address %s is not allowed", ip)
		}
		return nil
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, parsed.Hostname())
	if err != nil {
		return fmt.Errorf("resolve webhook host: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("webhook host has no addresses")
	}
	for _, resolved := range ips {
		if !isPublicWebhookIP(resolved.IP) {
			return fmt.Errorf("webhook address %s is not allowed", resolved.IP)
		}
	}
	return nil
}

func (s *WebhookSubscriber) Register(bus EventBus) {
	// C7: 修复 TypeFilter("webhook") 失效 Bug
	// 原代码当 MinPriority==0（PriorityLow 默认值）时切到 TypeFilter("webhook")，
	// 但 EventType 枚举中不存在 "webhook" 类型，filter 会匹配零个事件，导致 webhook 订阅器静默失效。
	// 修复：统一使用 PriorityFilter；事件属性 action_type=="webhook" 的过滤已由 handler 内部完成。
	filter := PriorityFilter(s.cfg.MinPriority)
	id := bus.SubscribeWithFilter(func(event *Event) {
		if event.Attributes != nil {
			if actionType, ok := event.Attributes["action_type"]; ok && actionType == "webhook" {
				// GO-08: 只入队，投递（含重试退避）交给独立 goroutine，
				// 不阻塞事件总线消费线程。
				s.enqueue(event)
			}
		}
	}, filter)

	s.subMu.Lock()
	s.subscriptionID = id
	s.subMu.Unlock()
}

func (s *WebhookSubscriber) Unregister(bus EventBus) {
	s.subMu.Lock()
	id := s.subscriptionID
	s.subscriptionID = 0
	s.subMu.Unlock()

	if id > 0 {
		bus.Unsubscribe(id)
	}
	s.Close()
}

// Close 停止投递 goroutine 并丢弃尚未投递的事件（可重复调用）。
func (s *WebhookSubscriber) Close() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		// 取消在飞 HTTP 请求（ctx 传给 NewRequestWithContext），
		// 关闭不必等待下游超时。
		s.cancel()
	})
	s.wg.Wait()
}

// enqueue 非阻塞入队；队列满时丢弃最旧事件，保证队列有界且最新告警仍可送达。
func (s *WebhookSubscriber) enqueue(event *Event) {
	s.startOnce.Do(s.startDeliverer)

	select {
	case s.queue <- event:
		return
	case <-s.stopCh:
		return
	default:
	}

	select {
	case <-s.queue:
	default:
	}
	select {
	case s.queue <- event:
	default:
	}

	dropped := s.dropped.Add(1)
	if dropped == 1 || dropped%100 == 0 {
		s.log.Warnw("webhook delivery queue full, oldest event dropped",
			"droppedTotal", dropped,
			"queueSize", cap(s.queue),
		)
	}
}

func (s *WebhookSubscriber) startDeliverer() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			select {
			case <-s.stopCh:
				return
			case event := <-s.queue:
				s.deliver(event)
			}
		}
	}()
}

// Handle 同步投递单个事件（保留给直接调用方/测试）。
// 事件总线路径请走 enqueue，避免下游阻塞总线。
func (s *WebhookSubscriber) Handle(event *Event) {
	s.deliver(event)
}

func (s *WebhookSubscriber) deliver(event *Event) {
	if event == nil {
		return
	}
	payload, err := json.Marshal(event)
	if err != nil {
		s.log.Errorw("marshal event failed", "error", err)
		return
	}

	url := s.cfg.URL
	if event.Attributes != nil {
		if u, ok := event.Attributes["url"]; ok {
			if uStr, ok := u.(string); ok && uStr != "" {
				url = uStr
			}
		}
	}

	if url == "" {
		s.log.Warnw("webhook url is empty, skipping")
		return
	}

	ctx := s.ctx

	// GO-08: 目标 URL 来自事件属性，属于不可信输入，投递前做 SSRF 基础校验。
	if err := s.validateWebhookURL(ctx, url); err != nil {
		s.log.Errorw("webhook url rejected", "error", err, "url", utils.SanitizeURL(url))
		return
	}

	method := s.cfg.Method
	if method == "" {
		method = http.MethodPost
	}
	if event.Attributes != nil {
		if m, ok := event.Attributes["method"]; ok {
			if mStr, ok := m.(string); ok && mStr != "" {
				method = mStr
			}
		}
	}
	method = strings.ToUpper(method)
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		s.log.Errorw("webhook method rejected", "method", method, "url", utils.SanitizeURL(url))
		return
	}

	var lastErr error
	for i := 0; i < s.cfg.RetryCount; i++ {
		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(payload))
		if err != nil {
			s.log.Errorw("create request failed", "error", err, "url", utils.SanitizeURL(url))
			return
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Event-Type", string(event.Type))
		req.Header.Set("X-Channel-ID", event.ChannelID)
		req.Header.Set("X-Event-ID", fmt.Sprintf("%s-%d", event.ChannelID, event.Timestamp.UnixMilli()))

		if s.cfg.Secret != "" {
			sig := s.sign(payload)
			req.Header.Set("X-Signature-256", sig)
		}

		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				// 订阅器已关闭：不再重试
				s.log.Warnw("webhook delivery aborted", "error", err, "url", utils.SanitizeURL(url))
				return
			}
			s.log.Warnw("webhook request failed", "attempt", i+1, "error", err, "url", utils.SanitizeURL(url))
			if !s.waitBackoff(ctx, i) {
				return
			}
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		if resp.StatusCode < 300 {
			s.log.Infow("webhook delivered", "url", utils.SanitizeURL(url), "status", resp.StatusCode, "eventType", event.Type)
			return
		}

		lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		s.log.Warnw("webhook non-2xx response", "attempt", i+1, "status", resp.StatusCode, "url", utils.SanitizeURL(url))
		if !isWebhookRetryStatus(resp.StatusCode) {
			break
		}
		if !s.waitBackoff(ctx, i) {
			return
		}
	}

	s.log.Errorw("webhook failed after retries", "url", utils.SanitizeURL(url), "error", lastErr, "eventType", event.Type)
}

// waitBackoff 退避等待；订阅器关闭时立即返回 false（避免退避期间阻塞关闭）。
func (s *WebhookSubscriber) waitBackoff(ctx context.Context, attempt int) bool {
	timer := time.NewTimer(s.backoffDelay(attempt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-s.stopCh:
		return false
	case <-timer.C:
		return true
	}
}

func (s *WebhookSubscriber) sign(payload []byte) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
