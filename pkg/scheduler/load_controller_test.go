package scheduler

import (
	"testing"
	"time"
)

type mutableMetricsProvider struct {
	metrics LoadMetrics
}

func (m *mutableMetricsProvider) GetLoadMetrics() LoadMetrics {
	return m.metrics
}

func TestLoadControllerBacklogRateDoesNotDecayAcrossCalls(t *testing.T) {
	provider := &mutableMetricsProvider{
		metrics: LoadMetrics{
			TotalBacklog:      16,
			ProcessingLatency: 0,
			ActiveChannels:    1,
			MaxChannels:       16,
		},
	}
	lc := NewLoadController(&LoadControllerConfig{
		GlobalMaxFPS:         120,
		MaxQueueDepth:        32,
		BacklogThresholdHigh: 24,
		BacklogThresholdLow:  8,
		LatencyThresholdHigh: 200 * time.Millisecond,
		LatencyThresholdLow:  50 * time.Millisecond,
		MetricsProvider:      provider,
	})

	lc.SetMetricsProvider(provider)

	if !lc.ShouldAccept("ch-1", 30) {
		t.Fatal("expected first frame to be accepted")
	}

	firstRate := loadControllerChannelBucketRate(t, lc, "ch-1")
	if firstRate <= 0 {
		t.Fatalf("expected positive rate after first accept, got %v", firstRate)
	}

	for i := 0; i < 3; i++ {
		lc.ShouldAccept("ch-1", 30)
	}

	latestRate := loadControllerChannelBucketRate(t, lc, "ch-1")
	if latestRate <= 0 {
		t.Fatalf("expected positive rate after repeated accepts, got %v", latestRate)
	}

	if diff := firstRate - latestRate; diff > 0.01 || diff < -0.01 {
		t.Fatalf("expected stable channel rate, first=%v latest=%v", firstRate, latestRate)
	}

	provider.metrics = LoadMetrics{
		TotalBacklog:      0,
		ProcessingLatency: 20 * time.Millisecond,
		ActiveChannels:    1,
		MaxChannels:       16,
	}

	lc.ShouldAccept("ch-1", 30)

	recoveredRate := loadControllerChannelBucketRate(t, lc, "ch-1")
	if recoveredRate < 29 {
		t.Fatalf("expected rate recovery near base, got %v", recoveredRate)
	}
}

// loadControllerChannelBucketRate 测试辅助：从 sync.Map 中读取 tokenBucket 的 rate
// C3: 替代旧的 map 索引访问 lc.channelBuckets["ch-1"].rate
func loadControllerChannelBucketRate(t *testing.T, lc *LoadController, channelID string) float64 {
	t.Helper()
	v, ok := lc.channelBuckets.Load(channelID)
	if !ok {
		t.Fatalf("channel bucket not found for %q", channelID)
	}
	tb, ok := v.(*tokenBucket)
	if !ok {
		t.Fatalf("unexpected channel bucket type %T for %q", v, channelID)
	}
	return tb.rate
}

// TestLoadController_RemoveChannel 验证 RemoveChannel 清理 channelBuckets 与 maxFPSPerChannel，
// 防止 channelBuckets 随动态 channelID 无界增长。
func TestLoadController_RemoveChannel(t *testing.T) {
	lc := NewLoadController(DefaultLoadControllerConfig())

	// 先创建通道令牌桶（模拟帧流过）
	lc.SetChannelFPS("ch-rm", 30)
	lc.ShouldAccept("ch-rm", 30)
	if _, ok := lc.channelBuckets.Load("ch-rm"); !ok {
		t.Fatal("expected channel bucket to exist after ShouldAccept")
	}

	lc.RemoveChannel("ch-rm")

	if _, ok := lc.channelBuckets.Load("ch-rm"); ok {
		t.Error("channel bucket should be removed after RemoveChannel")
	}
	lc.mu.RLock()
	_, exists := lc.maxFPSPerChannel["ch-rm"]
	lc.mu.RUnlock()
	if exists {
		t.Error("maxFPSPerChannel entry should be removed after RemoveChannel")
	}

	// RemoveChannel 幂等，可重复调用
	lc.RemoveChannel("ch-rm")

	// 其他通道不受影响
	lc.SetChannelFPS("ch-keep", 25)
	lc.ShouldAccept("ch-keep", 30)
	if _, ok := lc.channelBuckets.Load("ch-keep"); !ok {
		t.Error("other channel bucket should still exist")
	}
}
