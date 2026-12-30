package api

import (
	"context"
	"testing"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ============================================================
// minimalStore is a minimal store.Store implementation that
// supports the methods needed by scenario.NewManager.
// ============================================================

type minimalStore struct {
	store.Store
}

func (s *minimalStore) GetChannel(_ context.Context, id string) (*store.ChannelRecord, error) {
	return nil, nil
}

func (s *minimalStore) ListChannels(_ context.Context) ([]*store.ChannelRecord, error) {
	return nil, nil
}

func (s *minimalStore) ListScenarios(_ context.Context) ([]*store.Scenario, error) {
	return nil, nil
}

func (s *minimalStore) GetScenario(_ context.Context, id string) (*store.Scenario, error) {
	return nil, nil
}

func (s *minimalStore) CreateScenario(_ context.Context, _ *store.Scenario) error {
	return nil
}

func (s *minimalStore) UpdateScenario(_ context.Context, _ *store.Scenario) error {
	return nil
}

func (s *minimalStore) DeleteScenario(_ context.Context, _ string) error {
	return nil
}

func (s *minimalStore) GetProfile(_ context.Context, _ string) (*model.ProfileRecord, error) {
	return nil, nil
}

func TestNewScenarioHandlerWithManager(t *testing.T) {
	cfg := &config.Config{Channel: config.ChannelConfig{FrameQueueSize: 10}}
	chMgr := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 10})
	mockStr := &minimalStore{}

	t.Run("stores manager and cfg", func(t *testing.T) {
		mgr := scenario.NewManager(mockStr, chMgr, cfg)
		h := NewScenarioHandlerWithManager(mgr, cfg)

		if h.Manager() != mgr {
			t.Errorf("Manager() = %p, want %p (different instance)", h.Manager(), mgr)
		}
		// Verify the returned manager is usable, not nil
		if h.Manager() == nil {
			t.Fatal("Manager() returned nil")
		}
		// Config should be stored for downstream use (e.g. ListModels)
		if h.cfg == nil {
			t.Error("cfg field is nil after construction")
		}
	})

	t.Run("nil manager is accepted", func(t *testing.T) {
		h := NewScenarioHandlerWithManager(nil, cfg)
		if h.Manager() != nil {
			t.Error("Manager() should return nil when constructed with nil")
		}
	})

	t.Run("nil config is accepted", func(t *testing.T) {
		mgr := scenario.NewManager(mockStr, chMgr, cfg)
		h := NewScenarioHandlerWithManager(mgr, nil)
		if h.Manager() != mgr {
			t.Error("Manager() should still work when cfg is nil")
		}
	})
}

func TestScenarioManagerSingleInstance(t *testing.T) {
	// ============================================================
	// 验证 main.go → SetupRouter 之间的 scenario.Manager 单实例共享
	// ============================================================

	// 1. 创建最小依赖
	cfg := &config.Config{
		Channel: config.ChannelConfig{
			FrameQueueSize: 10,
			TargetFPS:      25,
		},
	}
	channelCfg := &channel.ChannelConfig{FrameQueueSize: 10}
	chMgr := channel.NewManager(channelCfg)
	mockStr := &minimalStore{}

	// 2. 创建 Scenario Manager（模拟 main.go 的行为）
	scenarioMgr := scenario.NewManager(mockStr, chMgr, cfg)

	// 3. 创建 ChannelService，传入 scenarioMgr 作为 RuntimeManager
	_ = channel.NewService(chMgr, scenarioMgr, mockStr, nil, cfg)

	// 4. 创建 ScenarioHandler，使用 NewScenarioHandlerWithManager 传入同一实例
	scenarioHandler := NewScenarioHandlerWithManager(scenarioMgr, cfg)

	// 5. 核心断言：验证 ScenarioHandler.Manager() 返回的是同一个指针
	// 由于 Go 引用语义，同一个 scenario.Manger 指针意味着双方共享底层的
	// runtimes map。因此 RestoreChannels() 通过 scenarioMgr 创建的
	// ChannelRuntime 必然对 Handler 可见，反之亦然。
	if scenarioHandler.Manager() != scenarioMgr {
		t.Errorf("ScenarioHandler.Manager() returned a different instance\n"+
			"  handler manager = %p\n  original        = %p\n"+
			"hint: ensure NewScenarioHandlerWithManager stores the passed manager,"+
			" and SetupRouter does not create a new one via NewScenarioHandler",
			scenarioHandler.Manager(), scenarioMgr)
	}

	// 6. 验证 scenario.Manager 实现了 channel.RuntimeManager 接口（编译时检查）
	var _ channel.RuntimeManager = scenarioMgr

	// 7. 验证运行时状态共享
	_, err := chMgr.CreateChannel("int-test-chan-1", "rtsp://test/integration")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	rt := scenarioMgr.EnsureChannelRuntime("int-test-chan-1")
	if rt == nil {
		t.Fatal("EnsureChannelRuntime returned nil")
	}

	// 通过 ScenarioHandler 的 Manager 获取相同的 runtime
	sameRT := scenarioHandler.Manager().GetChannelRuntime("int-test-chan-1")
	if sameRT == nil {
		t.Error("GetChannelRuntime via scenarioHandler.Manager() returned nil — " +
			"this indicates Handler uses a different scenario.Manager instance")
	}

	// 验证 channel 在 scenarioMgr 的 runtimes map 中
	runningIDs := scenarioHandler.Manager().GetRunningRuntimeChannelIDs()
	found := false
	for _, id := range runningIDs {
		if id == "int-test-chan-1" {
			found = true
			break
		}
	}
	if !found {
		t.Log("Note: channel not in RunningRuntimeChannelIDs (not started yet — expected)")
	}

	// 8. 验证通过 ScenarioHandler 删除 runtime 后，scenarioMgr 中也同步不可见
	scenarioHandler.Manager().RemoveChannelRuntime("int-test-chan-1")
	afterDel := scenarioMgr.GetChannelRuntime("int-test-chan-1")
	if afterDel != nil {
		t.Error("RemoveChannelRuntime via scenarioHandler.Manager() should also affect the original scenarioMgr")
	}
}

func TestRuntimeManagerInterfaceSatisfied(t *testing.T) {
	// 编译时验证：scenario.Manager 满足 channel.RuntimeManager 接口
	cfg := &config.Config{}
	mockStr := &minimalStore{}
	chMgr := channel.NewManager(&channel.ChannelConfig{FrameQueueSize: 10})
	scenarioMgr := scenario.NewManager(mockStr, chMgr, cfg)

	var rm channel.RuntimeManager = scenarioMgr
	_ = rm

	// 验证接口方法对不存在的通道不 panic
	ctx := context.Background()

	state := rm.GetRuntimeState("nonexistent")
	if state != "" && state != "init" && state != "stopped" {
		t.Errorf("unexpected runtime state for nonexistent channel: %q", state)
	}

	rm.StopRuntime(ctx, "nonexistent")
	rm.RemoveRuntime("nonexistent")

	// DeployScenario 在此不调用——它需要 store 返回有效的 Scenario 数据。
	// 编译时接口检查已确保方法签名正确，运行时行为由 scenario 专用测试覆盖。

	status := rm.GetPipelineRuntimeStatus("nonexistent")
	if status != nil {
		t.Logf("GetPipelineRuntimeStatus returned %v for nonexistent channel", status)
	}
}
