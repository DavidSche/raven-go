package scenario

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/internal/channel"
)

// TestFrameDistributor_SubscribeUnsubscribe 验证退订后订阅者数量正确归零，
// 清理路径无残留（防 map 无界增长的回归测试）。
func TestFrameDistributor_SubscribeUnsubscribe(t *testing.T) {
	d := NewFrameDistributor()

	d.Subscribe("detect", channel.NewLatestFrameChannel())
	d.Subscribe("ocr", channel.NewLatestFrameChannel())

	if got := d.SubscriberCount(); got != 2 {
		t.Fatalf("SubscriberCount = %d, want 2", got)
	}

	// 退订其中一个
	d.Unsubscribe("detect")
	if got := d.SubscriberCount(); got != 1 {
		t.Errorf("SubscriberCount after unsubscribing detect = %d, want 1", got)
	}

	// 退订全部后应归零（无残留条目）
	d.Unsubscribe("ocr")
	if got := d.SubscriberCount(); got != 0 {
		t.Errorf("SubscriberCount after unsubscribing all = %d, want 0 (no residue)", got)
	}
}

// TestFrameDistributor_Unsubscribe_Idempotent 验证退订不存在的 taskType 或
// 重复退订同一类型均幂等、不 panic。
func TestFrameDistributor_Unsubscribe_Idempotent(t *testing.T) {
	d := NewFrameDistributor()

	// 退订从未订阅的类型
	d.Unsubscribe("nonexistent")
	if got := d.SubscriberCount(); got != 0 {
		t.Errorf("SubscriberCount = %d, want 0", got)
	}

	// 重复退订同一类型
	d.Subscribe("detect", channel.NewLatestFrameChannel())
	d.Unsubscribe("detect")
	d.Unsubscribe("detect")
	if got := d.SubscriberCount(); got != 0 {
		t.Errorf("SubscriberCount after double unsubscribe = %d, want 0", got)
	}
}

// TestFrameDistributor_NoDeliveryAfterUnsubscribe 验证退订后 Distribute 不再向
// 已退订通道投递帧（清理后无残留引用），这是防泄漏的核心断言。
func TestFrameDistributor_NoDeliveryAfterUnsubscribe(t *testing.T) {
	d := NewFrameDistributor()

	ch1 := channel.NewLatestFrameChannel()
	d.Subscribe("detect", ch1)

	frame := &channel.Frame{ID: 1, Image: image.NewRGBA(image.Rect(0, 0, 10, 10))}
	d.Distribute(frame)

	// 订阅期间应收到帧
	fr := ch1.Get()
	if fr == nil || fr.GetFrame() == nil || fr.GetFrame().ID != 1 {
		t.Fatal("expected frame delivered while subscribed")
	}
	fr.Release()

	// 退订后不应再收到帧
	d.Unsubscribe("detect")
	d.Distribute(frame)

	if fr := ch1.Get(); fr != nil {
		fr.Release()
		t.Error("frame delivered after unsubscribe — cleanup residue")
	}
	if got := d.SubscriberCount(); got != 0 {
		t.Errorf("SubscriberCount = %d, want 0 after unsubscribe", got)
	}
}

// TestFrameDistributor_UnsubscribeIsolation 验证退订一个 taskType 不影响其他
// 订阅者继续接收帧。
func TestFrameDistributor_UnsubscribeIsolation(t *testing.T) {
	d := NewFrameDistributor()

	chDetect := channel.NewLatestFrameChannel()
	chOCR := channel.NewLatestFrameChannel()
	d.Subscribe("detect", chDetect)
	d.Subscribe("ocr", chOCR)

	d.Unsubscribe("detect")

	frame := &channel.Frame{ID: 2, Image: image.NewRGBA(image.Rect(0, 0, 10, 10))}
	d.Distribute(frame)

	// 已退订的 detect 不应收到
	if fr := chDetect.Get(); fr != nil {
		fr.Release()
		t.Error("unsubscribed channel should not receive frames")
	}
	// 未退订的 ocr 应正常收到
	fr := chOCR.Get()
	if fr == nil || fr.GetFrame() == nil || fr.GetFrame().ID != 2 {
		t.Error("subscribed channel should receive frames after other channel unsubscribed")
	}
	if fr != nil {
		fr.Release()
	}
}

// TestFrameDistributor_ConcurrentSubscribeUnsubscribe 验证 Subscribe/Unsubscribe
// （写锁）与 Distribute/SubscriberCount（读锁）并发时无数据竞争。
// 需在 go test -race 下运行：修复前会报 concurrent map read and map write。
func TestFrameDistributor_ConcurrentSubscribeUnsubscribe(t *testing.T) {
	d := NewFrameDistributor()

	stop := make(chan struct{})
	done := make(chan struct{})

	// 写 goroutine：模拟动态 task pipeline 的订阅/退订
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			d.Subscribe("detect", channel.NewLatestFrameChannel())
			d.Unsubscribe("detect")
		}
	}()

	frame := &channel.Frame{ID: 1, Image: image.NewRGBA(image.Rect(0, 0, 10, 10))}
	// 主 goroutine：模拟帧循环的 Distribute / SubscriberCount 读路径
	for i := 0; i < 2000; i++ {
		d.Distribute(frame)
		_ = d.SubscriberCount()
	}

	close(stop)
	<-done
}
