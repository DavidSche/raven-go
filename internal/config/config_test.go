package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig_NotNil(t *testing.T) {
	cfg := DefaultConfig()
	if cfg == nil {
		t.Fatal("DefaultConfig() returned nil")
	}
}

func TestDefaultConfig_Server(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Server.Host != "0.0.0.0" {
		t.Errorf("Server.Host = %q, want %q", cfg.Server.Host, "0.0.0.0")
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port = %d, want 8080", cfg.Server.Port)
	}
	if cfg.Server.Mode != "debug" {
		t.Errorf("Server.Mode = %q, want %q", cfg.Server.Mode, "debug")
	}
	if cfg.Server.SecureCookie != false {
		t.Errorf("Server.SecureCookie = %v, want false", cfg.Server.SecureCookie)
	}
}

func TestDefaultConfig_Store(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Store.Driver != "sqlite" {
		t.Errorf("Store.Driver = %q, want %q", cfg.Store.Driver, "sqlite")
	}
	if cfg.Store.DSN != "./data/raven.db" {
		t.Errorf("Store.DSN = %q, want %q", cfg.Store.DSN, "./data/raven.db")
	}
	if !cfg.Store.AutoMigrate {
		t.Error("Store.AutoMigrate should be true")
	}
	if !cfg.Store.WALMode {
		t.Error("Store.WALMode should be true")
	}
}

func TestDefaultConfig_AI(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.AI.DefaultModel != "default" {
		t.Errorf("AI.DefaultModel = %q, want %q", cfg.AI.DefaultModel, "default")
	}
	if cfg.AI.ModelsDir != "./models" {
		t.Errorf("AI.ModelsDir = %q, want %q", cfg.AI.ModelsDir, "./models")
	}
	if !cfg.AI.AutoSync {
		t.Error("AI.AutoSync should be true")
	}
	if cfg.AI.Tracker.Type != "bytetrack" {
		t.Errorf("AI.Tracker.Type = %q, want %q", cfg.AI.Tracker.Type, "bytetrack")
	}
	if cfg.AI.Tracker.MaxAge != 30 {
		t.Errorf("AI.Tracker.MaxAge = %d, want 30", cfg.AI.Tracker.MaxAge)
	}
	if cfg.AI.Tracker.TrackThresh != 0.5 {
		t.Errorf("AI.Tracker.TrackThresh = %f, want 0.5", cfg.AI.Tracker.TrackThresh)
	}
}

func TestDefaultConfig_Channel(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Channel.TargetFPS != 20 {
		t.Errorf("Channel.TargetFPS = %d, want 20", cfg.Channel.TargetFPS)
	}
	if cfg.Channel.MaxChannels != 16 {
		t.Errorf("Channel.MaxChannels = %d, want 16", cfg.Channel.MaxChannels)
	}
	if cfg.Channel.RTSPTransport != "tcp" {
		t.Errorf("Channel.RTSPTransport = %q, want %q", cfg.Channel.RTSPTransport, "tcp")
	}
}

func TestDefaultConfig_Logging(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want %q", cfg.Logging.Level, "info")
	}
	if cfg.Logging.Format != "json" {
		t.Errorf("Logging.Format = %q, want %q", cfg.Logging.Format, "json")
	}
	if cfg.Logging.Output != "stdout" {
		t.Errorf("Logging.Output = %q, want %q", cfg.Logging.Output, "stdout")
	}
}

func TestDefaultConfig_Rules(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Rules.Enabled {
		t.Error("Rules.Enabled should be true")
	}
	if len(cfg.Rules.Types) != 10 {
		t.Errorf("expected 10 rule types, got %d", len(cfg.Rules.Types))
	}

	// Check specific rules
	if rt, ok := cfg.Rules.Types["intrusion"]; !ok {
		t.Error("intrusion rule type not found")
	} else if rt.Event != "intrusion" {
		t.Errorf("intrusion event = %q, want 'intrusion'", rt.Event)
	}

	if rt, ok := cfg.Rules.Types["dwell"]; !ok {
		t.Error("dwell rule type not found")
	} else if rt.DefaultParams["duration"] != 5 {
		t.Errorf("dwell duration = %v, want 5", rt.DefaultParams["duration"])
	}
}

func TestDefaultConfig_Pipeline(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Pipeline == nil {
		t.Fatal("Pipeline should not be nil")
	}
	if cfg.Pipeline.OverlayMaxAgeMs != 1000 {
		t.Errorf("Pipeline.OverlayMaxAgeMs = %d, want 1000", cfg.Pipeline.OverlayMaxAgeMs)
	}
	if cfg.Pipeline.PanicBreakerThreshold != 10 {
		t.Errorf("Pipeline.PanicBreakerThreshold = %d, want 10", cfg.Pipeline.PanicBreakerThreshold)
	}
	if len(cfg.Pipeline.Stages) != 5 {
		t.Fatalf("expected 5 pipeline stages, got %d", len(cfg.Pipeline.Stages))
	}
	if cfg.Pipeline.Stages[0].Name != "tracker" || !cfg.Pipeline.Stages[0].Enabled {
		t.Errorf("unexpected first stage: %+v", cfg.Pipeline.Stages[0])
	}
}

func TestDefaultConfig_Scenario(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Scenario.IdleTimeoutMs != 300000 {
		t.Errorf("Scenario.IdleTimeoutMs = %d, want 300000", cfg.Scenario.IdleTimeoutMs)
	}
	if cfg.Scenario.TrackTTL != 5 {
		t.Errorf("Scenario.TrackTTL = %d, want 5", cfg.Scenario.TrackTTL)
	}
}

func TestDefaultConfig_Outputs(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Outputs.WebRTC.Enabled {
		t.Error("WebRTC output should be enabled")
	}
	if cfg.Outputs.WebRTC.VideoCodec != "VP8" {
		t.Errorf("WebRTC.VideoCodec = %q, want %q", cfg.Outputs.WebRTC.VideoCodec, "VP8")
	}
	if len(cfg.Outputs.WebRTC.ICEServers) != 1 {
		t.Fatalf("expected 1 ICE server, got %d", len(cfg.Outputs.WebRTC.ICEServers))
	}
	if len(cfg.Outputs.WebRTC.ICEServers[0].URLs) != 1 ||
		cfg.Outputs.WebRTC.ICEServers[0].URLs[0] != "stun:stun.l.google.com:19302" {
		t.Errorf("unexpected ICE server URLs: %v", cfg.Outputs.WebRTC.ICEServers[0].URLs)
	}
}

// ─── Validate ────────────────────────────────────────────────────────────

func TestValidate_ValidDefault(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Errorf("DefaultConfig().Validate() unexpected error: %v", err)
	}
}

func TestValidate_InvalidTargetFPS(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Channel.TargetFPS = 0
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for TargetFPS=0")
	}

	cfg.Channel.TargetFPS = 200
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for TargetFPS=200")
	}
}

func TestValidate_InvalidMaxBatch(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Runtime.Inference.MaxBatch = 0
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for MaxBatch=0")
	}

	cfg.Runtime.Inference.MaxBatch = 100
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for MaxBatch=100")
	}
}

func TestValidate_InvalidNumWorkers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Runtime.Inference.NumWorkers = 0
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for NumWorkers=0")
	}

	cfg.Runtime.Inference.NumWorkers = 50
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for NumWorkers=50")
	}
}

func TestValidate_InvalidConfThreshold(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AI.Models["test"] = ModelConfig{ModelPath: "./models/test.onnx", ConfThreshold: 1.5}
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for ConfThreshold=1.5")
	}
}

func TestValidate_InvalidMaskThreshold(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AI.Models["test"] = ModelConfig{ModelPath: "./models/test.onnx", MaskThreshold: 1.1}
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for MaskThreshold=1.1")
	}
	okPath := filepath.Join(t.TempDir(), "model.onnx")
	if err := os.WriteFile(okPath, []byte("onnx"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.AI.Models["test"] = ModelConfig{ModelPath: okPath, MaskThreshold: 0.5}
	if err := cfg.Validate(); err != nil {
		t.Errorf("MaskThreshold=0.5 should be valid, got %v", err)
	}
}

func TestValidate_InvalidIOUThreshold(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AI.Models["test"] = ModelConfig{ModelPath: "./models/test.onnx", IOUThreshold: -0.1}
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for IOUThreshold=-0.1")
	}
}

func TestValidate_AdaptiveHighWaterMark(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Runtime.Adaptive.Enabled = true
	cfg.Runtime.Adaptive.HighWaterMark = 5
	cfg.Runtime.Adaptive.LowWaterMark = 10
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for HighWaterMark <= LowWaterMark")
	}
}

func TestValidate_AdaptiveMinBatch(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Runtime.Adaptive.Enabled = true
	cfg.Runtime.Adaptive.MinBatch = 0
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for MinBatch < 1")
	}
}

func TestValidate_PortRange(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Server.Port = 0
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for Port=0")
	}

	cfg.Server.Port = 70000
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for Port=70000")
	}
}

func TestValidate_ModelPathNotExist(t *testing.T) {
	cfg := DefaultConfig()
	cfg.AI.Models["test"] = ModelConfig{ModelPath: "/nonexistent/path/model.onnx"}
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for non-existent model path")
	}
}

// ─── ResolveChannelProfile ───────────────────────────────────────────────

func TestResolveChannelProfile_Nil(t *testing.T) {
	global := &ChannelConfig{ModelKey: "default", TargetFPS: 20}
	outputs := &OutputsConfig{WebRTC: WebRTCOutputConfig{DisplayMaxDelay: 500, DisplayOverlayMaxAge: 1000}}
	globalPipeline := &PipelineConfig{}

	result := ResolveChannelProfile(global, outputs, globalPipeline, nil)
	if result.ModelKey != "default" {
		t.Errorf("ModelKey = %q, want %q", result.ModelKey, "default")
	}
	if result.TargetFPS != 20 {
		t.Errorf("TargetFPS = %d, want 20", result.TargetFPS)
	}
	if result.Pipeline != globalPipeline {
		t.Error("Pipeline should be the global pipeline when profile is nil")
	}
}

func TestResolveChannelProfile_WithProfile(t *testing.T) {
	global := &ChannelConfig{ModelKey: "default", TargetFPS: 20}
	outputs := &OutputsConfig{WebRTC: WebRTCOutputConfig{DisplayMaxDelay: 500, DisplayOverlayMaxAge: 1000}}
	globalPipeline := &PipelineConfig{}

	targetFPS := 30
	profilePipeline := &PipelineConfig{Stages: []StageConfig{{Name: "custom"}}}
	profile := &ChannelProfile{
		ModelKey:  "custom_model",
		TargetFPS: &targetFPS,
		Pipeline:  profilePipeline,
	}

	result := ResolveChannelProfile(global, outputs, globalPipeline, profile)
	if result.ModelKey != "custom_model" {
		t.Errorf("ModelKey = %q, want %q", result.ModelKey, "custom_model")
	}
	if result.TargetFPS != 30 {
		t.Errorf("TargetFPS = %d, want 30", result.TargetFPS)
	}
	if result.Pipeline != profilePipeline {
		t.Error("Pipeline should be from profile")
	}
}

func TestResolveChannelProfile_PartialOverride(t *testing.T) {
	global := &ChannelConfig{ModelKey: "default", TargetFPS: 20}
	outputs := &OutputsConfig{WebRTC: WebRTCOutputConfig{DisplayMaxDelay: 500, DisplayOverlayMaxAge: 1000}}
	globalPipeline := &PipelineConfig{
		Stages: []StageConfig{{Name: "tracker", Enabled: true}},
	}

	// Profile only overrides FPS, not model key or pipeline
	targetFPS := 25
	profile := &ChannelProfile{
		TargetFPS: &targetFPS,
		Pipeline:  &PipelineConfig{}, // Non-nil but empty
	}

	result := ResolveChannelProfile(global, outputs, globalPipeline, profile)
	if result.ModelKey != "default" {
		t.Errorf("ModelKey = %q, want %q", result.ModelKey, "default")
	}
	if result.TargetFPS != 25 {
		t.Errorf("TargetFPS = %d, want 25", result.TargetFPS)
	}
}

func TestResolveChannelProfile_DefaultOutputs(t *testing.T) {
	global := &ChannelConfig{ModelKey: "default", TargetFPS: 20}
	outputs := &OutputsConfig{WebRTC: WebRTCOutputConfig{DisplayMaxDelay: 500, DisplayOverlayMaxAge: 1000}}

	result := ResolveChannelProfile(global, outputs, nil, nil)
	if result.DisplayMaxDelay != 500 {
		t.Errorf("DisplayMaxDelay = %d, want 500", result.DisplayMaxDelay)
	}
	if result.DisplayOverlayMaxAge != 1000 {
		t.Errorf("DisplayOverlayMaxAge = %d, want 1000", result.DisplayOverlayMaxAge)
	}
}

// ─── AIConfig ────────────────────────────────────────────────────────────

func TestAIConfig_GetModelConfig_Found(t *testing.T) {
	ai := AIConfig{
		DefaultModel: "default",
		Models: map[string]ModelConfig{
			"default": {Type: "yolo26", ModelPath: "./models/yolo26n.onnx"},
			"pose":    {Type: "yolo26-pose", ModelPath: "./models/yolo26n-pose.onnx"},
		},
	}

	cfg, err := ai.GetModelConfig("pose")
	if err != nil {
		t.Fatalf("GetModelConfig failed: %v", err)
	}
	if cfg.Type != "yolo26-pose" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26-pose")
	}
}

func TestAIConfig_GetModelConfig_EmptyKey(t *testing.T) {
	ai := AIConfig{
		DefaultModel: "default",
		Models: map[string]ModelConfig{
			"default": {Type: "yolo26", ModelPath: "./models/yolo26n.onnx"},
		},
	}

	cfg, err := ai.GetModelConfig("")
	if err != nil {
		t.Fatalf("GetModelConfig('') failed: %v", err)
	}
	if cfg.Type != "yolo26" {
		t.Errorf("Type = %q, want %q", cfg.Type, "yolo26")
	}
}

func TestAIConfig_GetModelConfig_NotFound(t *testing.T) {
	ai := AIConfig{DefaultModel: "default", Models: map[string]ModelConfig{}}
	_, err := ai.GetModelConfig("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent model key")
	}
}

func TestAIConfig_GetModelConfig_EmptyModels(t *testing.T) {
	ai := AIConfig{DefaultModel: "default", Models: map[string]ModelConfig{}}
	_, err := ai.GetModelConfig("default")
	if err == nil {
		t.Error("expected error when default model doesn't exist in Models map")
	}
}

func TestAIConfig_GetEffectiveUseCUDA(t *testing.T) {
	ai := AIConfig{UseCUDA: true}
	if !ai.GetEffectiveUseCUDA() {
		t.Error("GetEffectiveUseCUDA should return true")
	}

	ai.UseCUDA = false
	if ai.GetEffectiveUseCUDA() {
		t.Error("GetEffectiveUseCUDA should return false")
	}
}

func TestAIConfig_GetEffectiveOnnxLibPath(t *testing.T) {
	ai := AIConfig{OnnxLibPath: "/custom/lib/onnxruntime.dll"}
	if got := ai.GetEffectiveOnnxLibPath(); got != "/custom/lib/onnxruntime.dll" {
		t.Errorf("got %q, want %q", got, "/custom/lib/onnxruntime.dll")
	}
}

func TestAIConfig_GetEffectiveModelsDir(t *testing.T) {
	ai := AIConfig{ModelsDir: "/custom/models"}
	if got := ai.GetEffectiveModelsDir(); got != "/custom/models" {
		t.Errorf("got %q, want %q", got, "/custom/models")
	}

	ai.ModelsDir = ""
	if got := ai.GetEffectiveModelsDir(); got != "./models" {
		t.Errorf("expected default './models', got %q", got)
	}
}

func TestAIConfig_ListModels(t *testing.T) {
	ai := AIConfig{
		Models: map[string]ModelConfig{
			"a": {},
			"b": {},
			"c": {},
		},
	}
	keys := ai.ListModels()
	if len(keys) != 3 {
		t.Errorf("expected 3 model keys, got %d", len(keys))
	}
	// Should contain all keys
	keySet := make(map[string]bool)
	for _, k := range keys {
		keySet[k] = true
	}
	for _, k := range []string{"a", "b", "c"} {
		if !keySet[k] {
			t.Errorf("missing model key %q", k)
		}
	}
}

func TestAIConfig_ListModels_Empty(t *testing.T) {
	ai := AIConfig{Models: map[string]ModelConfig{}}
	keys := ai.ListModels()
	if len(keys) != 0 {
		t.Errorf("expected 0 keys, got %d", len(keys))
	}
}

// ─── Save & Load ─────────────────────────────────────────────────────────

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	cfg := DefaultConfig()
	cfg.Server.Host = "0.0.0.0"
	cfg.Server.Port = 9090
	cfg.Store.Driver = "postgresql"

	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if loaded.Server.Port != 9090 {
		t.Errorf("Server.Port = %d, want 9090", loaded.Server.Port)
	}
	if loaded.Store.Driver != "postgresql" {
		t.Errorf("Store.Driver = %q, want %q", loaded.Store.Driver, "postgresql")
	}
	if loaded.LoadedPath == "" {
		t.Error("LoadedPath should not be empty after Load")
	}
}

func TestSave_CreatesDir(t *testing.T) {
	dir := t.TempDir()
	// Nested directory that doesn't exist
	path := filepath.Join(dir, "subdir", "nested", "config.yaml")

	cfg := DefaultConfig()
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save with nested dirs failed: %v", err)
	}

	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Error("file was not created")
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(path, []byte("invalid: [yaml: content"), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestLoad_ValidationFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	// Invalid port
	yamlContent := `
server:
  port: 99999
`
	if err := os.WriteFile(path, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Error("expected error for validation failure")
	}
}

// ─── Output Defaults ──────────────────────────────────────────────────────

func TestLoad_OutputDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty_paths.yaml")
	yamlContent := `
outputs:
    webrtc:
        path: ""
        source: ""
    event_bus:
        path: ""
        source: ""
`
	if err := os.WriteFile(path, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Outputs.WebRTC.Path != "fast" {
		t.Errorf("WebRTC.Path = %q, want 'fast'", cfg.Outputs.WebRTC.Path)
	}
	if cfg.Outputs.WebRTC.Source != "overlay" {
		t.Errorf("WebRTC.Source = %q, want 'overlay'", cfg.Outputs.WebRTC.Source)
	}
	if cfg.Outputs.EventBus.Path != "async" {
		t.Errorf("EventBus.Path = %q, want 'async'", cfg.Outputs.EventBus.Path)
	}
	if cfg.Outputs.EventBus.Source != "rule_engine" {
		t.Errorf("EventBus.Source = %q, want 'rule_engine'", cfg.Outputs.EventBus.Source)
	}
}

func TestConfig_CustomDefaults(t *testing.T) {
	cfg := DefaultConfig()

	// Store defaults
	if cfg.Store.MaxOpenConns != 0 {
		t.Errorf("Store.MaxOpenConns = %d, want 0", cfg.Store.MaxOpenConns)
	}
	if cfg.Store.MaxIdleConns != 0 {
		t.Errorf("Store.MaxIdleConns = %d, want 0", cfg.Store.MaxIdleConns)
	}
	if cfg.Store.ConnMaxLifetimeMs != 1800000 {
		t.Errorf("Store.ConnMaxLifetimeMs = %d, want 1800000", cfg.Store.ConnMaxLifetimeMs)
	}
}

func TestConfig_ModelConfigDefaults(t *testing.T) {
	cfg := DefaultConfig()
	_ = cfg // ModelConfig defaults are zero-initialized

	// Verify DefaultConfig creates empty Models map
	if cfg.AI.Models == nil {
		t.Error("AI.Models should be initialized (not nil)")
	}
	if len(cfg.AI.Models) != 0 {
		t.Errorf("AI.Models should be empty, got %d entries", len(cfg.AI.Models))
	}
}

func TestConfig_Immutability(t *testing.T) {
	// Multiple calls to DefaultConfig should return independent copies
	cfg1 := DefaultConfig()
	cfg2 := DefaultConfig()

	cfg1.Server.Port = 9999
	if cfg2.Server.Port == 9999 {
		t.Error("DefaultConfig should return independent copies")
	}
}

func TestConfig_SaveLoadRoundTripPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "raven.yaml")

	cfg := DefaultConfig()
	cfg.Server.Host = "custom-host"
	cfg.Channel.MaxChannels = 32
	cfg.Pipeline.OverlayMaxAgeMs = 2500
	cfg.Pipeline.PanicBreakerThreshold = 7
	cfg.Outputs.WebRTC.Bitrate = 4000000
	cfg.Rules.Types["custom"] = RuleTypeConfig{Label: "Custom Rule", Event: "custom_event"}

	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if loaded.Server.Host != "custom-host" {
		t.Errorf("Server.Host = %q, want 'custom-host'", loaded.Server.Host)
	}
	if loaded.Channel.MaxChannels != 32 {
		t.Errorf("Channel.MaxChannels = %d, want 32", loaded.Channel.MaxChannels)
	}
	if loaded.Pipeline.OverlayMaxAgeMs != 2500 {
		t.Errorf("Pipeline.OverlayMaxAgeMs = %d, want 2500", loaded.Pipeline.OverlayMaxAgeMs)
	}
	if loaded.Pipeline.PanicBreakerThreshold != 7 {
		t.Errorf("Pipeline.PanicBreakerThreshold = %d, want 7", loaded.Pipeline.PanicBreakerThreshold)
	}
	if loaded.Outputs.WebRTC.Bitrate != 4000000 {
		t.Errorf("WebRTC.Bitrate = %d, want 4000000", loaded.Outputs.WebRTC.Bitrate)
	}
	ct, ok := loaded.Rules.Types["custom"]
	if !ok {
		t.Error("custom rule type missing after save/load")
	} else if ct.Label != "Custom Rule" {
		t.Errorf("custom rule label = %q, want 'Custom Rule'", ct.Label)
	}
}

func TestValidate_AdaptiveDisabled_SkipValidation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Runtime.Adaptive.Enabled = false
	cfg.Runtime.Adaptive.HighWaterMark = 3
	cfg.Runtime.Adaptive.LowWaterMark = 5 // High <= Low but adaptive is disabled

	if err := cfg.Validate(); err != nil {
		t.Errorf("should pass when adaptive is disabled, got: %v", err)
	}
}

func Test_RuntimeConfigValidate(t *testing.T) {
	rc := RuntimeConfig{}
	// 零值配置应返回可读告警且不 panic；告警由 Load 统一走 logger 输出。
	warnings := rc.Validate()
	if len(warnings) == 0 {
		t.Fatal("zero-value RuntimeConfig should produce warnings")
	}
	for _, w := range warnings {
		if w == "" {
			t.Error("warning must not be empty")
		}
	}
}

func Test_RuntimeConfigValidate_ConsistentConfigHasNoWarnings(t *testing.T) {
	cfg := DefaultConfig()
	if warnings := cfg.Runtime.Validate(); len(warnings) != 0 {
		t.Fatalf("default runtime config should be warning-free, got %v", warnings)
	}
}

func TestLoad_WithDefaultsOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "partial.yaml")
	yamlContent := `
server:
  port: 443
`
	if err := os.WriteFile(path, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load partial config failed: %v", err)
	}
	// Overridden
	if cfg.Server.Port != 443 {
		t.Errorf("Server.Port = %d, want 443", cfg.Server.Port)
	}
	// Defaults retained
	if cfg.Server.Host != "0.0.0.0" {
		t.Errorf("Server.Host = %q, want '0.0.0.0'", cfg.Server.Host)
	}
	if cfg.Store.Driver != "sqlite" {
		t.Errorf("Store.Driver = %q, want 'sqlite'", cfg.Store.Driver)
	}
}
