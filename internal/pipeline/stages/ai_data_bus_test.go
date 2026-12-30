package stages

import (
	"sync"
	"testing"
	"time"
)

func validData(channelID, taskType string) *StageData {
	return &StageData{
		ChannelID: channelID,
		TaskType:  taskType,
		FrameID:   1,
		Timestamp: time.Now(),
	}
}

func TestAIDataBus_PublishNilData(t *testing.T) {
	bus := NewAIDataBus()
	defer bus.Stop()

	bus.Publish(nil) // 不应 panic
	m := bus.Metrics()
	if m.PublishCount != 0 {
		t.Errorf("PublishCount = %d, want 0", m.PublishCount)
	}
}

func TestAIDataBus_PublishInvalidData(t *testing.T) {
	bus := NewAIDataBus()
	defer bus.Stop()

	// 缺 ChannelID → Validate 失败 → ValidationReject
	bus.Publish(&StageData{TaskType: "detect"})
	m := bus.Metrics()
	if m.ValidationReject != 1 {
		t.Errorf("ValidationReject = %d, want 1", m.ValidationReject)
	}
	if m.PublishCount != 0 {
		t.Errorf("PublishCount = %d, want 0", m.PublishCount)
	}
}

func TestAIDataBus_PublishAfterStop(t *testing.T) {
	bus := NewAIDataBus()
	bus.Stop()

	bus.Publish(validData("ch1", "detect")) // stopped → 静默丢弃
	m := bus.Metrics()
	if m.PublishCount != 0 {
		t.Errorf("PublishCount = %d, want 0 (stopped)", m.PublishCount)
	}
}

func TestAIDataBus_StopTwice(t *testing.T) {
	bus := NewAIDataBus()
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1"})
	bus.Stop()
	bus.Stop() // 幂等，不应 panic

	if _, ok := <-ch; ok {
		t.Error("channel should be closed after Stop")
	}
}

func TestAIDataBus_SubscribeReceive(t *testing.T) {
	bus := NewAIDataBus()
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1", TaskType: "detect", BufferSize: 4})
	defer bus.Stop()

	data := validData("ch1", "detect")
	bus.Publish(data)

	select {
	case got := <-ch:
		if got != data {
			t.Error("received data should be the published pointer")
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for published data")
	}

	// Latest 快照也应可取
	if got := bus.Latest("ch1", "detect"); got != data {
		t.Error("Latest should return the most recent data")
	}

	m := bus.Metrics()
	if m.PublishCount != 1 || m.SubscribeCount != 1 {
		t.Errorf("metrics = %+v, want Publish=1 Subscribe=1", m)
	}
}

func TestAIDataBus_ChannelFilter(t *testing.T) {
	bus := NewAIDataBus()
	chA := bus.Subscribe(SubscribeOptions{ChannelID: "chA"})
	chB := bus.Subscribe(SubscribeOptions{ChannelID: "chB"})
	defer bus.Stop()

	bus.Publish(validData("chA", "detect"))

	select {
	case <-chA:
	case <-time.After(time.Second):
		t.Fatal("chA should receive its own channel data")
	}
	select {
	case d := <-chB:
		t.Fatalf("chB should not receive chA data, got %+v", d)
	default:
	}
}

func TestAIDataBus_TaskTypeFilter(t *testing.T) {
	bus := NewAIDataBus()
	chDetect := bus.Subscribe(SubscribeOptions{ChannelID: "ch1", TaskType: "detect"})
	chAll := bus.Subscribe(SubscribeOptions{ChannelID: "ch1"}) // TaskType 空 → 全部
	defer bus.Stop()

	bus.Publish(validData("ch1", "segment"))

	select {
	case d := <-chAll:
		if d.TaskType != "segment" {
			t.Errorf("TaskType = %s, want segment", d.TaskType)
		}
	case <-time.After(time.Second):
		t.Fatal("wildcard subscriber should receive all task types")
	}
	select {
	case <-chDetect:
		t.Fatal("detect subscriber should not receive segment data")
	default:
	}
}

func TestAIDataBus_BufferOverflowDrops(t *testing.T) {
	bus := NewAIDataBus()
	// BufferSize=1，不消费 → 第 2 条起溢出丢弃
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1", BufferSize: 1})
	defer bus.Stop()

	bus.Publish(validData("ch1", "detect"))
	bus.Publish(validData("ch1", "detect"))
	bus.Publish(validData("ch1", "detect"))

	m := bus.Metrics()
	if m.DropCount != 2 {
		t.Errorf("DropCount = %d, want 2", m.DropCount)
	}
	if got := len(ch); got != 1 {
		t.Errorf("buffered = %d, want 1", got)
	}
}

func TestAIDataBus_Latest(t *testing.T) {
	bus := NewAIDataBus()
	bus.Subscribe(SubscribeOptions{ChannelID: "ch1", TaskType: "detect"})
	defer bus.Stop()

	if got := bus.Latest("ch1", "detect"); got != nil {
		t.Errorf("Latest before publish = %v, want nil", got)
	}

	d1 := validData("ch1", "detect")
	bus.Publish(d1)
	if got := bus.Latest("ch1", "detect"); got != d1 {
		t.Error("Latest should return d1")
	}
	d2 := validData("ch1", "detect")
	bus.Publish(d2)
	if got := bus.Latest("ch1", "detect"); got != d2 {
		t.Error("Latest should return the newer d2")
	}

	// 无匹配订阅 → nil
	if got := bus.Latest("chX", "detect"); got != nil {
		t.Errorf("Latest unknown channel = %v, want nil", got)
	}
}

func TestAIDataBus_Unsubscribe(t *testing.T) {
	bus := NewAIDataBus()
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1"})

	bus.Unsubscribe(ch)
	if _, ok := <-ch; ok {
		t.Error("channel should be closed after Unsubscribe")
	}

	m := bus.Metrics()
	if m.SubscribeCount != 0 {
		t.Errorf("SubscribeCount = %d, want 0 after Unsubscribe", m.SubscribeCount)
	}

	// 已取消后再 Unsubscribe → 不 panic、计数不变
	bus.Unsubscribe(ch)
	if got := bus.Metrics().SubscribeCount; got != 0 {
		t.Errorf("SubscribeCount = %d, want 0", got)
	}
}

func TestAIDataBus_ConcurrentPublish(t *testing.T) {
	bus := NewAIDataBus()
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1", BufferSize: 1024})
	defer bus.Stop()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				bus.Publish(validData("ch1", "detect"))
			}
		}(i)
	}
	wg.Wait()

	received := 0
	for {
		select {
		case <-ch:
			received++
			continue
		default:
		}
		break
	}
	m := bus.Metrics()
	if received+int(m.DropCount) != int(m.PublishCount) {
		t.Errorf("received %d + dropped %d != published %d", received, m.DropCount, m.PublishCount)
	}
}

func TestAIDataBus_SubscribeDefaultBuffer(t *testing.T) {
	bus := NewAIDataBus()
	// BufferSize<=0 → 默认 8
	ch := bus.Subscribe(SubscribeOptions{ChannelID: "ch1", BufferSize: -1})
	defer bus.Stop()

	for i := 0; i < 8; i++ {
		bus.Publish(validData("ch1", "detect"))
	}
	if got := len(ch); got != 8 {
		t.Errorf("buffered = %d, want 8 (default buffer size)", got)
	}
	m := bus.Metrics()
	if m.DropCount != 0 {
		t.Errorf("DropCount = %d, want 0 within default buffer", m.DropCount)
	}
}
