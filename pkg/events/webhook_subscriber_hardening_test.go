package events

// webhook_subscriber_hardening_test.go — GO-08 回归测试：
// SSRF 基础校验、异步投递不阻塞总线、关闭时取消在飞请求。

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func webhookEvent(url string) *Event {
	return &Event{
		Type:      EventIntrusion,
		ChannelID: "ch1",
		Timestamp: time.Now(),
		Attributes: map[string]any{
			"action_type": "webhook",
			"url":         url,
		},
	}
}

func TestWebhookSubscriber_RejectsUnsafeURLs(t *testing.T) {
	// 生产默认：不放行私网/回环地址
	t.Setenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS", "false")

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cases := []struct {
		name string
		url  string
	}{
		{"loopback", server.URL},
		{"ipv4 link-local metadata", "http://169.254.169.254/latest/meta-data/"},
		{"private range", "http://10.1.2.3/hook"},
		{"file scheme", "file:///etc/passwd"},
		{"gopher scheme", "gopher://example.com/hook"},
		{"url credentials", "http://user:pass@example.com/hook"},
	}

	s := NewWebhookSubscriber(WebhookConfig{URL: server.URL, RetryCount: 1, Timeout: time.Second})
	defer s.Close()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s.Handle(webhookEvent(tc.url))
		})
	}

	if got := hits.Load(); got != 0 {
		t.Fatalf("rejected webhook URLs must not be requested, got %d request(s)", got)
	}
}

func TestWebhookSubscriber_EnqueueIsNonBlocking(t *testing.T) {
	t.Setenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS", "true")

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	defer close(release)

	s := NewWebhookSubscriber(WebhookConfig{URL: server.URL, RetryCount: 1, Timeout: 5 * time.Second})
	defer s.Close()

	// 第一个事件占住投递 goroutine（下游慢）
	s.enqueue(webhookEvent(server.URL))

	// 队列有界：投递线程被阻塞时，超量入队必须立即返回并丢弃，而不是阻塞调用方
	start := time.Now()
	for i := 0; i < webhookQueueSize*3; i++ {
		s.enqueue(webhookEvent(server.URL))
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("enqueue must not block on downstream delivery, took %s", elapsed)
	}
	if s.dropped.Load() == 0 {
		t.Fatal("bounded queue must drop events when full instead of growing without limit")
	}
}

func TestWebhookSubscriber_CloseCancelsInFlightDelivery(t *testing.T) {
	t.Setenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS", "true")

	attempted := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case attempted <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{
		URL:        server.URL,
		RetryCount: 5,
		Timeout:    5 * time.Second,
	})
	// 退避时间放大，确保关闭不会被退避 sleep 拖住
	s.backoffDelay = func(int) time.Duration { return 10 * time.Second }

	s.enqueue(webhookEvent(server.URL))
	select {
	case <-attempted:
	case <-time.After(2 * time.Second):
		t.Fatal("first delivery attempt did not happen")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Close()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close must abort in-flight retries instead of waiting out the backoff")
	}
}

func TestWebhookSubscriber_RejectsUnsupportedMethod(t *testing.T) {
	t.Setenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS", "true")

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()

	s := NewWebhookSubscriber(WebhookConfig{URL: server.URL, RetryCount: 1, Timeout: time.Second})
	defer s.Close()

	event := webhookEvent(server.URL)
	event.Attributes["method"] = "DELETE"
	s.Handle(event)

	if hits.Load() != 0 {
		t.Fatal("webhook method outside POST/PUT/PATCH must be rejected before sending")
	}
}
