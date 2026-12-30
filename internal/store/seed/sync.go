// sync.go — 配置与数据库同步逻辑
//
// 集中管理启动时从数据库加载配置、AI 模型、业务参数的同步函数，
// 避免业务逻辑散落在 cmd/server/main.go 中。
package seed

import (
	"context"
	"fmt"
	"strconv"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/pkg/logger"
)

// SyncConfigWithStore 同步配置与数据库：种子数据 → 修复状态 → AI 配置 → 模型 → 业务参数
func SyncConfigWithStore(ctx context.Context, cfg *config.Config, dataStore store.Store) error {
	if err := SeedIfEmpty(ctx, dataStore, cfg); err != nil {
		return fmt.Errorf("seed default data: %w", err)
	}

	WarnStartupParamsInStore(ctx, dataStore)

	if err := LoadAIGlobalConfigFromStore(ctx, cfg, dataStore); err != nil {
		return fmt.Errorf("load AI global config from store: %w", err)
	}

	if err := LoadModelsFromStore(ctx, cfg, dataStore); err != nil {
		return fmt.Errorf("load models from store: %w", err)
	}

	if err := LoadBusinessConfigsFromStore(ctx, cfg, dataStore); err != nil {
		return fmt.Errorf("load business configs from store: %w", err)
	}

	return nil
}

// LoadAIGlobalConfigFromStore 从数据库加载 AI 全局配置覆盖 config.yaml
func LoadAIGlobalConfigFromStore(ctx context.Context, cfg *config.Config, dataStore store.Store) error {
	useCUDAVal, err := dataStore.GetAIGlobalConfig(ctx, "use_cuda")
	if err != nil {
		return err
	}
	if useCUDAVal != "" {
		cfg.AI.UseCUDA = useCUDAVal == "true"
	}

	useCoreMLVal, err := dataStore.GetAIGlobalConfig(ctx, "use_coreml")
	if err != nil {
		return err
	}
	if useCoreMLVal != "" {
		cfg.AI.UseCoreML = useCoreMLVal == "true"
	}

	onnxLibPathVal, err := dataStore.GetAIGlobalConfig(ctx, "onnx_lib_path")
	if err != nil {
		return err
	}
	if onnxLibPathVal != "" {
		cfg.AI.OnnxLibPath = onnxLibPathVal
	}

	modelsDirVal, err := dataStore.GetAIGlobalConfig(ctx, "models_dir")
	if err != nil {
		return err
	}
	if modelsDirVal != "" {
		cfg.AI.ModelsDir = modelsDirVal
	}

	autoSyncVal, err := dataStore.GetAIGlobalConfig(ctx, "auto_sync")
	if err != nil {
		return err
	}
	if autoSyncVal != "" {
		cfg.AI.AutoSync = autoSyncVal == "true"
	}

	return nil
}

// LoadModelsFromStore 从数据库加载模型配置覆盖 config.yaml
func LoadModelsFromStore(ctx context.Context, cfg *config.Config, dataStore store.Store) error {
	dbModels, err := dataStore.ListModels(ctx)
	if err != nil {
		return err
	}

	cfg.AI.Models = make(map[string]config.ModelConfig)
	for _, m := range dbModels {
		// Skip disabled models — they should not be loaded into the inference manager
		if !m.Enabled {
			continue
		}
		mc := config.ModelConfig{
			Type:          m.Type,
			ModelPath:     m.ModelPath,
			NumThreads:    m.NumThreads,
			ConfThreshold: m.ConfThreshold,
			IOUThreshold:  m.IOUThreshold,
			MaskThreshold: m.MaskThreshold,
			InputSize:     m.InputSize,
			NumClasses:    m.NumClasses,
			Classes:       m.Classes,
			Half:          m.Half,
			Int8:          m.Int8,
			Segmentation:  m.Segmentation,
			Task:          m.Task,
			Description:   m.Description,
		}
		cfg.AI.Models[m.ID] = mc
	}

	return nil
}

// WarnStartupParamsInStore 检查数据库中是否有本应在 config.yaml 中配置的启动参数
func WarnStartupParamsInStore(ctx context.Context, dataStore store.Store) {
	startupParams := []struct {
		category string
		key      string
	}{
		{"server", "host"},
		{"server", "port"},
		{"server", "mode"},
		{"logging", "output"},
	}
	found := false
	for _, p := range startupParams {
		configs, err := dataStore.ListSystemConfigs(ctx, p.category)
		if err != nil {
			continue
		}
		for _, c := range configs {
			if c.Key == p.key {
				if !found {
					logger.Warnw("found startup params in system_configs, these should be managed in config.yaml only, please delete them from database")
					found = true
				}
				logger.Warnw("  startup param in db", "category", p.category, "key", p.key, "id", c.ID)
			}
		}
	}
}

// LoadBusinessConfigsFromStore 从数据库加载业务配置（channel/runtime/webrtc/tracker/logging）
func LoadBusinessConfigsFromStore(ctx context.Context, cfg *config.Config, dataStore store.Store) error {
	configs, err := dataStore.ListSystemConfigs(ctx, "")
	if err != nil {
		return fmt.Errorf("list system configs: %w", err)
	}

	applied := 0
	for _, c := range configs {
		switch c.Category {
		case "channel":
			if applyChannelConfig(cfg, c.Key, c.Value) {
				applied++
			}
		case "runtime":
			if applyRuntimeConfig(cfg, c.Key, c.Value) {
				applied++
			}
		case "webrtc":
			if applyWebRTCConfig(cfg, c.Key, c.Value) {
				applied++
			}
		case "tracker":
			if applyTrackerConfig(cfg, c.Key, c.Value) {
				applied++
			}
		case "logging":
			if applyLoggingConfig(cfg, c.Key, c.Value) {
				applied++
			}
		}
	}

	if applied > 0 {
		logger.Infow("business configs loaded from database", "applied", applied)
	}
	return nil
}

func applyChannelConfig(cfg *config.Config, key, value string) bool {
	switch key {
	case "max_channels":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Channel.MaxChannels = v
			return true
		}
	case "target_fps":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Channel.TargetFPS = v
			return true
		}
	case "source_fps":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Channel.SourceFPS = v
			return true
		}
	case "read_width":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Channel.ReadWidth = v
			return true
		}
	case "read_height":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Channel.ReadHeight = v
			return true
		}
	case "rtsp_transport":
		cfg.Channel.RTSPTransport = value
		return true
	case "drop_frames":
		if v, err := strconv.ParseBool(value); err == nil {
			cfg.Channel.DropFrames = v
			return true
		}
	case "adaptive_drop":
		if v, err := strconv.ParseBool(value); err == nil {
			cfg.Channel.AdaptiveDrop = v
			return true
		}
	}
	return false
}

func applyRuntimeConfig(cfg *config.Config, key, value string) bool {
	switch key {
	case "max_batch":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Runtime.Inference.MaxBatch = v
			cfg.Runtime.Batching.MaxBatch = v
			return true
		}
	case "num_workers":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Runtime.Inference.NumWorkers = v
			return true
		}
	case "queue_size":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Runtime.Inference.QueueSize = v
			return true
		}
	case "global_max_fps":
		if v, err := strconv.ParseFloat(value, 64); err == nil {
			cfg.Runtime.LoadControl.GlobalMaxFPS = v
			return true
		}
	case "global_drop_ratio":
		if v, err := strconv.ParseFloat(value, 64); err == nil {
			cfg.Runtime.LoadControl.GlobalDropRatio = v
			return true
		}
	case "scheduling_strategy":
		cfg.Runtime.Scheduling.Strategy = value
		return true
	case "adaptive_enabled":
		if v, err := strconv.ParseBool(value); err == nil {
			cfg.Runtime.Adaptive.Enabled = v
			return true
		}
	}
	return false
}

func applyWebRTCConfig(cfg *config.Config, key, value string) bool {
	switch key {
	case "video_codec":
		cfg.Outputs.WebRTC.VideoCodec = value
		return true
	case "bitrate":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Outputs.WebRTC.Bitrate = v
			return true
		}
	case "every_n":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.Outputs.WebRTC.EveryN = v
			return true
		}
	}
	return false
}

func applyTrackerConfig(cfg *config.Config, key, value string) bool {
	switch key {
	case "type":
		cfg.AI.Tracker.Type = value
		return true
	case "max_age":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.AI.Tracker.MaxAge = v
			return true
		}
	case "min_hits":
		if v, err := strconv.Atoi(value); err == nil {
			cfg.AI.Tracker.MinHits = v
			return true
		}
	case "iou_threshold":
		if v, err := strconv.ParseFloat(value, 32); err == nil {
			cfg.AI.Tracker.IOUThreshold = float32(v)
			return true
		}
	case "track_thresh":
		if v, err := strconv.ParseFloat(value, 32); err == nil {
			cfg.AI.Tracker.TrackThresh = float32(v)
			return true
		}
	}
	return false
}

func applyLoggingConfig(cfg *config.Config, key, value string) bool {
	switch key {
	case "level":
		cfg.Logging.Level = value
		return true
	case "format":
		cfg.Logging.Format = value
		return true
	}
	return false
}
