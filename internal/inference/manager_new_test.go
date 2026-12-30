package inference

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

func minRuntimeCfg() config.RuntimeConfig {
	return config.RuntimeConfig{
		Inference: config.InferenceConfig{
			NumWorkers:     1,
			MaxBatch:       1,
			QueueSize:      8,
			BatchTimeout:   10,
			PredictTimeout: 1000,
		},
		Scheduling: config.SchedulingConfig{
			MaxQueuePerChannel: 10,
			OutputQueueSize:    32,
			Strategy:           "round_robin",
			Weights:            map[string]int{},
		},
		Batching: config.BatchingConfig{
			MaxBatch:          1,
			MaxPerChannel:     2,
			Timeout:           8,
			OutputSize:        32,
			MaxFrameGap:       30,
			MaxWaitPerChannel: 50,
		},
		LoadControl: config.LoadControlConfig{
			GlobalMaxFPS:         30,
			GlobalDropRatio:      0.1,
			MaxFPSPerChannel:     map[string]float64{},
			OverlayMaxAge:        100,
			BacklogThresholdHigh: 100,
			BacklogThresholdLow:  10,
			LatencyThresholdHigh: 500,
			LatencyThresholdLow:  100,
		},
		Adaptive: config.AdaptiveConfig{
			Enabled:         false,
			HighWaterMark:   50,
			LowWaterMark:    10,
			BaseBatch:       1,
			MaxBatchLimit:   4,
			MinBatch:        1,
			AdjustInterval:  200,
			MinWeightFactor: 0.5,
		},
	}
}

// TestNewManager_EmptyModels 验证无模型配置下 NewManager 正确创建调度基础设施。
func TestNewManager_EmptyModels(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: "",
		},
		Runtime: minRuntimeCfg(),
		Channel: config.ChannelConfig{MaxChannels: 4},
	}

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager with empty models should succeed, got: %v", err)
	}
	if mgr == nil {
		t.Fatal("NewManager returned nil")
	}

	// 验证调度基础设施创建
	if mgr.scheduler == nil {
		t.Error("scheduler should not be nil")
	}
	if mgr.batchBuilder == nil {
		t.Error("batchBuilder should not be nil")
	}
	if mgr.loadCtrl == nil {
		t.Error("loadCtrl should not be nil")
	}
	if mgr.adaptiveCtrl != nil {
		t.Error("adaptiveCtrl should be nil when Adaptive.Enabled=false")
	}

	// 验证空池
	if len(mgr.workerPools) != 0 {
		t.Errorf("workerPools should be empty, got %d entries", len(mgr.workerPools))
	}
	if len(mgr.depthEngines) != 0 {
		t.Errorf("depthEngines should be empty, got %d entries", len(mgr.depthEngines))
	}

	// 验证配置传递
	if mgr.defaultModel != "" {
		t.Errorf("defaultModel should be empty, got %q", mgr.defaultModel)
	}
	if mgr.config != cfg {
		t.Error("config should be stored reference")
	}

	// 验证生命周期
	_ = mgr.Start()
	t.Cleanup(func() { mgr.Stop() })
	if !mgr.running {
		t.Error("manager should be running after Start")
	}
	mgr.Stop()
	if mgr.running {
		t.Error("manager should not be running after Stop")
	}
}

// TestNewManager_EmptyModels_AdaptiveEnabled 验证 AdaptiveController 在启用时被创建。
func TestNewManager_EmptyModels_AdaptiveEnabled(t *testing.T) {
	rt := minRuntimeCfg()
	rt.Adaptive.Enabled = true

	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: "",
		},
		Runtime: rt,
		Channel: config.ChannelConfig{MaxChannels: 4},
	}

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager with adaptive should succeed, got: %v", err)
	}

	if mgr.adaptiveCtrl == nil {
		t.Error("adaptiveCtrl should not be nil when Adaptive.Enabled=true")
	}
}

// TestNewManager_EmptyModels_WeightedStrategy 验证 weighted 策略下 adaptive controller 不 panic。
func TestNewManager_EmptyModels_WeightedStrategy(t *testing.T) {
	rt := minRuntimeCfg()
	rt.Adaptive.Enabled = true
	rt.Scheduling.Strategy = "weighted"
	rt.Scheduling.Weights = map[string]int{"ch1": 2, "ch2": 1}

	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: "",
		},
		Runtime: rt,
		Channel: config.ChannelConfig{MaxChannels: 4},
	}

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager with weighted strategy should succeed, got: %v", err)
	}

	if mgr.adaptiveCtrl == nil {
		t.Error("adaptiveCtrl should not be nil when Adaptive.Enabled=true")
	}
}

// TestNewManager_EmptyModels_DefaultModel 验证 defaultModel 配置正确传递。
func TestNewManager_EmptyModels_DefaultModel(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			Models:       map[string]config.ModelConfig{},
			DefaultModel: "my-default",
		},
		Runtime: minRuntimeCfg(),
		Channel: config.ChannelConfig{MaxChannels: 4},
	}

	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatalf("NewManager should succeed, got: %v", err)
	}

	if mgr.defaultModel != "my-default" {
		t.Errorf("defaultModel = %q, want %q", mgr.defaultModel, "my-default")
	}
}
