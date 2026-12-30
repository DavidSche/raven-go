package cvat

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// ============================================================
// Webhook 处理
// ============================================================

// HandleWebhook 处理 CVAT Webhook 事件
func (d *CvatDriver) HandleWebhook(ctx context.Context, action string, project any) error {
	// 类型断言获取 payload
	payload, ok := project.(*WebhookPayload)
	if !ok {
		return fmt.Errorf("invalid webhook payload type")
	}

	// 幂等检查
	key := payload.Action + ":" + payload.Resource + ":" + fmt.Sprintf("%d", payload.Object.ID)
	if d.idempotencyCache.Check(key) {
		d.log.Infow("duplicate webhook skipped", "action", payload.Action, "resource", payload.Resource)
		return nil
	}
	d.idempotencyCache.Mark(key)

	d.log.Infow("webhook received",
		"action", payload.Action,
		"resource", payload.Resource,
		"id", payload.Object.ID,
	)

	// 精确分发：仅 label/project/task 变更触发 LabelMapper 失效
	switch payload.Resource {
	case "label":
		d.labelMapper.Invalidate(payload.Object.ProjectID, 0)
		d.log.Infow("label mapper invalidated (label change)", "projectID", payload.Object.ProjectID)
	case "project":
		d.labelMapper.Invalidate(payload.Object.ID, 0)
		d.log.Infow("label mapper invalidated (project change)", "projectID", payload.Object.ID)
	case "task":
		d.labelMapper.Invalidate(payload.Object.ProjectID, payload.Object.ID)
		d.log.Infow("label mapper invalidated (task change)", "projectID", payload.Object.ProjectID, "taskID", payload.Object.ID)
	case "annotation":
		// annotation 变更不触发 LabelMapper 失效
		d.log.Infow("annotation change webhook (no mapper invalidation)", "projectID", payload.Object.ProjectID)
	}

	return nil
}

// HandleRawWebhook 处理原始 HTTP Webhook 请求
func (d *CvatDriver) HandleRawWebhook(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}

	// HMAC 签名验证（强制要求：未配置 webhook_secret 时拒绝请求）
	secret := getString(d.config, "webhook_secret", "")
	if secret == "" {
		d.log.Warnw("webhook rejected: webhook_secret not configured")
		http.Error(w, "webhook_secret not configured", http.StatusUnauthorized)
		return
	}
	verifier := d.getWebhookVerifier(secret)
	if verifier == nil {
		d.log.Warnw("invalid webhook_secret, rejecting webhook")
		http.Error(w, "invalid webhook secret configuration", http.StatusUnauthorized)
		return
	}
	if err := verifier.Verify(body, r.Header.Get("X-Signature-256")); err != nil {
		d.log.Warnw("webhook signature verification failed", "error", err)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	// 幂等检查（SHA256(body)）
	idempotencyKey := sha256Sum(body)
	if d.idempotencyCache.Check(idempotencyKey) {
		d.log.Infow("duplicate webhook skipped (SHA256)", "key", idempotencyKey[:16])
		w.WriteHeader(http.StatusOK)
		return
	}
	d.idempotencyCache.Mark(idempotencyKey)

	// 解析 payload
	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}

	// 分发处理
	if err := d.HandleWebhook(r.Context(), payload.Action, &payload); err != nil {
		d.log.Errorw("webhook handling failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// ============================================================
// 幂等缓存
// ============================================================

// IdempotencyCache — Webhook 幂等缓存
type IdempotencyCache struct {
	cache  map[string]time.Time
	mu     sync.RWMutex
	ttl    time.Duration
	stopCh chan struct{}
}

// NewIdempotencyCache 创建幂等缓存
func NewIdempotencyCache(ttl time.Duration) *IdempotencyCache {
	c := &IdempotencyCache{
		cache:  make(map[string]time.Time),
		ttl:    ttl,
		stopCh: make(chan struct{}),
	}
	go c.cleanupLoop()
	return c
}

// Check 检查是否已处理（true = 已处理，应跳过）
func (c *IdempotencyCache) Check(key string) bool {
	c.mu.RLock()
	t, ok := c.cache[key]
	c.mu.RUnlock()
	return ok && time.Since(t) < c.ttl
}

// Mark 标记为已处理
func (c *IdempotencyCache) Mark(key string) {
	c.mu.Lock()
	c.cache[key] = time.Now()
	c.mu.Unlock()
}

// Stop 停止清理 goroutine，防止泄漏
func (c *IdempotencyCache) Stop() {
	select {
	case <-c.stopCh:
		// already closed
	default:
		close(c.stopCh)
	}
}

func (c *IdempotencyCache) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-c.stopCh:
			return
		case <-ticker.C:
			c.mu.Lock()
			now := time.Now()
			for k, t := range c.cache {
				if now.Sub(t) > c.ttl {
					delete(c.cache, k)
				}
			}
			c.mu.Unlock()
		}
	}
}
