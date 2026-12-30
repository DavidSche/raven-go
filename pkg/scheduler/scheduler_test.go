package scheduler

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

func newScheduledTask(channelID string, frameID int64) *ScheduledTask {
	return &ScheduledTask{
		InferenceTask: &types.InferenceTask{
			ChannelID: channelID,
			FrameID:   frameID,
		},
		ModelKey: "model",
	}
}

func receiveScheduledTask(t *testing.T, output <-chan *ScheduledTask) *ScheduledTask {
	t.Helper()
	select {
	case task := <-output:
		if task == nil {
			t.Fatal("scheduler emitted nil task")
		}
		return task
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for scheduled task")
		return nil
	}
}

func TestScheduler_RoundRobinFairness(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{
		MaxQueuePerChannel: 4,
		OutputQueueSize:    8,
		Strategy:           RoundRobin,
	})
	s.RegisterChannel("camera-a")
	s.RegisterChannel("camera-b")
	defer s.Stop()

	// 先装载后 Start（与 Priority 测试统一的预装载范式）：调度器运行中
	// 随到随发，Start 后 push 的落地时序受 goroutine 调度影响。当前 push
	// 顺序恰与 rrIdx=0 起的 a/b 轮转扫描序一致而碰巧确定；预装载消除
	// 时序依赖，未来调整 push 序或增减通道也不会引入偶发。
	inputs := []struct {
		channelID string
		frameID   int64
	}{
		{"camera-a", 1},
		{"camera-b", 1},
		{"camera-a", 2},
		{"camera-b", 2},
	}
	for _, input := range inputs {
		s.Push(newScheduledTask(input.channelID, input.frameID))
	}
	s.Start()

	want := []struct {
		channelID string
		frameID   int64
	}{
		{"camera-a", 1},
		{"camera-b", 1},
		{"camera-a", 2},
		{"camera-b", 2},
	}
	for _, expected := range want {
		task := receiveScheduledTask(t, s.Output())
		if task.ChannelID != expected.channelID || task.FrameID != expected.frameID {
			t.Fatalf("round-robin order = (%s,%d), want (%s,%d)", task.ChannelID, task.FrameID, expected.channelID, expected.frameID)
		}
	}
}

func TestScheduler_QueueCapDropsOldest(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{
		MaxQueuePerChannel: 2,
		OutputQueueSize:    4,
		Strategy:           RoundRobin,
	})
	defer s.Stop()

	for frameID := int64(1); frameID <= 3; frameID++ {
		s.Push(newScheduledTask("camera-a", frameID))
	}

	if got := s.TotalQueueDepth(); got != 2 {
		t.Fatalf("queue depth = %d, want 2", got)
	}
	stats := s.GetStats()
	if stats["camera-a"] != 1 {
		t.Fatalf("drop count = %d, want 1", stats["camera-a"])
	}

	s.Start()
	for _, wantFrameID := range []int64{2, 3} {
		task := receiveScheduledTask(t, s.Output())
		if task.ChannelID != "camera-a" || task.FrameID != wantFrameID {
			t.Fatalf("retained task = (%s,%d), want (camera-a,%d)", task.ChannelID, task.FrameID, wantFrameID)
		}
	}
}

func TestScheduler_AutoRegistersUnknownChannel(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{
		MaxQueuePerChannel: 1,
		OutputQueueSize:    1,
	})
	defer s.Stop()

	s.Push(newScheduledTask("camera-new", 7))

	if got := s.ChannelCount(); got != 1 {
		t.Fatalf("channel count = %d, want 1", got)
	}
	if got := s.TotalQueueDepth(); got != 1 {
		t.Fatalf("queue depth = %d, want 1", got)
	}
}

func TestScheduler_PriorityUsesChannelRegistrationOrder(t *testing.T) {
	s := NewScheduler(&SchedulerConfig{
		MaxQueuePerChannel: 1,
		OutputQueueSize:    4,
		Strategy:           Priority,
	})
	s.RegisterChannel("camera-a")
	s.RegisterChannel("camera-b")
	s.RegisterChannel("camera-c")
	defer s.Stop()

	// 先装载后 Start：调度器运行中「随到随发」（每次 Push 触发 wakeup，
	// dispatch 协程按 keys 注册序扫描）。若 Start 后逆序 push，全仓并发
	// 压力下 dispatch 可能在部分 push 落地前执行，先发出后到任务——
	// 这是随到随发的既定低延迟设计而非缺陷。预装载保证 drain 首扫即见
	// 全部任务，任意 goroutine 调度压力下输出确定：优先级 = 通道注册序，
	// 与 push 顺序无关（逆序 push 仍按注册序输出，断言更强）。
	s.Push(newScheduledTask("camera-c", 3))
	s.Push(newScheduledTask("camera-b", 2))
	s.Push(newScheduledTask("camera-a", 1))
	s.Start()

	want := []string{"camera-a", "camera-b", "camera-c"}
	for _, wantChannelID := range want {
		task := receiveScheduledTask(t, s.Output())
		if task.ChannelID != wantChannelID {
			t.Fatalf("priority order = %s, want %s", task.ChannelID, wantChannelID)
		}
	}
}
