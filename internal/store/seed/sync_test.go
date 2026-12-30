package seed

// ============================================================================
// Q6-T03 启动一致性契约测试（§5.6：store/seed ≥40%，基线 2.0%）
//
// 核心契约：SyncConfigWithStore ——「数据库业务配置覆盖 config.yaml」
//（e2e Q5-T06 调试时定位到的真实装配路径：临时 YAML 被库中种子值覆盖）。
// 本文件以真实 SQLite store 固定该优先级与各加载器的边界行为。
//
// Oracle：
//   - SyncConfigWithStore 总编排：种子 → 警告 → AI 全局 → 模型 → 业务配置
//   - LoadAIGlobalConfigFromStore：DB 非空键覆盖 YAML；空/缺失键保留 YAML 值
//   - LoadModelsFromStore：整体替换（YAML 残留清空）+ 跳过禁用模型
//   - LoadBusinessConfigsFromStore：channel/webrtc/tracker/logging 分类键映射；
//     类型解析失败静默跳过（YAML 值保留）
//   - SeedIfEmpty 幂等：二次执行不覆盖已改配置
//   - seedDefaultUser：首库播种 admin（PasswordChangeRequired=true）且幂等
//   - WarnStartupParamsInStore：对 server/logging 启动参数只警告不修改
// ============================================================================

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// newTestStore 建立每个用例独立的临时 SQLite（t.TempDir 由测试框架清理，
// Close 先于清理执行，Windows 句柄安全）。
func newTestStore(t *testing.T) store.Store {
	t.Helper()
	st, err := store.NewStore(config.StoreConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "test.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// baseCfg 返回与 DefaultConfig 同构的最小基线：AutoSync=true（跳过默认模型
// 种子，与生产模型目录为空时的行为一致）、YAML 侧可区分的哨兵值。
func baseCfg() *config.Config {
	return &config.Config{AI: config.AIConfig{
		AutoSync:    true,
		ModelsDir:   "/yaml/models",
		UseCUDA:     false,
		OnnxLibPath: "/yaml/onnx.dll",
		Tracker:     config.TrackerConfig{Type: "bytetrack", MaxAge: 30},
		Models: map[string]config.ModelConfig{
			"phantom_yaml_model": {Type: "yolo", ModelPath: "/yaml/phantom.onnx"},
		},
	},
		Channel: config.ChannelConfig{MaxChannels: 8, RTSPTransport: "udp"},
		Logging: config.LoggingConfig{Level: "info", Format: "yaml-format"},
		Outputs: config.OutputsConfig{WebRTC: config.WebRTCOutputConfig{VideoCodec: "VP8", Bitrate: 1000, EveryN: 2}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{NumWorkers: 2}},
	}
}

func TestSyncConfigWithStore_EmptyDBSeedsFromYAMLAndApplies(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()

	if err := SyncConfigWithStore(context.Background(), cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore on empty db: %v", err)
	}

	// 空库 → YAML 值原样生效
	if cfg.AI.ModelsDir != "/yaml/models" {
		t.Errorf("ModelsDir = %q, want yaml value", cfg.AI.ModelsDir)
	}
	if cfg.AI.UseCUDA {
		t.Error("UseCUDA should stay false from yaml")
	}
	// AutoSync=true → 默认模型未种子化，但 LoadModelsFromStore 整体替换后
	// YAML 残留也被清空
	if len(cfg.AI.Models) != 0 {
		t.Errorf("Models should be empty (auto_sync skip + full replace), got %v", cfg.AI.Models)
	}
	// 业务配置由种子写入并回灌 YAML 值（种子默认 channel.max_channels=16）
	if cfg.Channel.MaxChannels != 16 {
		t.Errorf("MaxChannels = %d, want seeded default 16", cfg.Channel.MaxChannels)
	}
	if cfg.Channel.RTSPTransport != "tcp" {
		t.Errorf("RTSPTransport = %q, want seeded default tcp", cfg.Channel.RTSPTransport)
	}
	if cfg.Logging.Level != "info" {
		t.Errorf("Logging.Level = %q, want seeded default info", cfg.Logging.Level)
	}
	if cfg.AI.Tracker.Type != "bytetrack" {
		t.Errorf("Tracker.Type = %q, want seeded default", cfg.AI.Tracker.Type)
	}
	// AI 全局种子：YAML UseCUDA=false 落库，回读仍为 false
	if cfg.AI.UseCUDA != false {
		t.Error("UseCUDA should remain false")
	}
}

func TestSyncConfigWithStore_DBValuesOverrideYAML(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	ctx := context.Background()

	// 预置 DB 业务配置 + AI 全局配置（模拟：用户曾通过设置页改过这些值）
	preloads := []*model.SystemConfig{
		{ID: "p_mc", Category: "channel", Key: "max_channels", Value: "3", ValueType: "int"},
		{ID: "p_tp", Category: "channel", Key: "rtsp_transport", Value: "tcp", ValueType: "string"},
		{ID: "p_lv", Category: "logging", Key: "level", Value: "debug", ValueType: "string"},
		{ID: "p_vc", Category: "webrtc", Key: "video_codec", Value: "H264", ValueType: "string"},
		{ID: "p_br", Category: "webrtc", Key: "bitrate", Value: "2500000", ValueType: "int"},
		{ID: "p_ta", Category: "tracker", Key: "max_age", Value: "99", ValueType: "int"},
		{ID: "p_ti", Category: "tracker", Key: "iou_threshold", Value: "0.77", ValueType: "float"},
		{ID: "p_nw", Category: "runtime", Key: "num_workers", Value: "7", ValueType: "int"},
	}
	for _, c := range preloads {
		if err := st.SaveSystemConfig(ctx, c); err != nil {
			t.Fatalf("preload %s/%s: %v", c.Category, c.Key, err)
		}
	}
	if err := st.SaveAIGlobalConfig(ctx, "models_dir", "/db/models"); err != nil {
		t.Fatalf("preload ai models_dir: %v", err)
	}
	if err := st.SaveAIGlobalConfig(ctx, "use_cuda", "true"); err != nil {
		t.Fatalf("preload ai use_cuda: %v", err)
	}

	if err := SyncConfigWithStore(ctx, cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore: %v", err)
	}

	if cfg.Channel.MaxChannels != 3 {
		t.Errorf("MaxChannels = %d, want db value 3 (db overrides yaml 8)", cfg.Channel.MaxChannels)
	}
	if cfg.Channel.RTSPTransport != "tcp" {
		t.Errorf("RTSPTransport = %q, want db value", cfg.Channel.RTSPTransport)
	}
	if cfg.Logging.Level != "debug" {
		t.Errorf("Logging.Level = %q, want db value debug", cfg.Logging.Level)
	}
	if cfg.Outputs.WebRTC.VideoCodec != "H264" {
		t.Errorf("VideoCodec = %q, want db value H264", cfg.Outputs.WebRTC.VideoCodec)
	}
	if cfg.Outputs.WebRTC.Bitrate != 2500000 {
		t.Errorf("Bitrate = %d, want db value", cfg.Outputs.WebRTC.Bitrate)
	}
	if cfg.AI.Tracker.MaxAge != 99 {
		t.Errorf("Tracker.MaxAge = %d, want db value", cfg.AI.Tracker.MaxAge)
	}
	if cfg.AI.Tracker.IOUThreshold != 0.77 {
		t.Errorf("Tracker.IOUThreshold = %v, want 0.77 (float32 parse)", cfg.AI.Tracker.IOUThreshold)
	}
	if cfg.Runtime.Inference.NumWorkers != 7 {
		t.Errorf("NumWorkers = %d, want db value", cfg.Runtime.Inference.NumWorkers)
	}
	if cfg.AI.ModelsDir != "/db/models" {
		t.Errorf("ModelsDir = %q, want db value /db/models", cfg.AI.ModelsDir)
	}
	if !cfg.AI.UseCUDA {
		t.Error("UseCUDA = false, want true (db value)")
	}
}

func TestSyncConfigWithStore_MissingAndEmptyDBKeysKeepYAML(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	ctx := context.Background()

	// 只预置部分键：未涉及的键必须保留 YAML 值
	if err := st.SaveSystemConfig(ctx, &model.SystemConfig{
		ID: "p_lv", Category: "logging", Key: "level", Value: "warn", ValueType: "string",
	}); err != nil {
		t.Fatalf("preload: %v", err)
	}

	if err := SyncConfigWithStore(ctx, cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore: %v", err)
	}

	if cfg.Logging.Level != "warn" {
		t.Errorf("Logging.Level = %q, want db value warn", cfg.Logging.Level)
	}
	// logging.format 无 DB 行 → YAML 保留
	if cfg.Logging.Format != "yaml-format" {
		t.Errorf("Logging.Format = %q, want yaml value preserved", cfg.Logging.Format)
	}
	// webrtc 无任何 DB 行 → YAML 保留
	if cfg.Outputs.WebRTC.VideoCodec != "VP8" || cfg.Outputs.WebRTC.Bitrate != 1000 {
		t.Errorf("WebRTC yaml values should be preserved, got codec=%q bitrate=%d",
			cfg.Outputs.WebRTC.VideoCodec, cfg.Outputs.WebRTC.Bitrate)
	}
	// AI 全局键无 DB 值（GetAIGlobalConfig 返回空串）→ YAML 保留
	if cfg.AI.ModelsDir != "/yaml/models" {
		t.Errorf("ModelsDir = %q, want yaml value when db empty", cfg.AI.ModelsDir)
	}
}

func TestSyncConfigWithStore_InvalidTypedValuesSkipped(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	ctx := context.Background()

	// 类型解析失败的行必须被静默跳过（YAML 值保留），且不影响其他行生效
	bad := []*model.SystemConfig{
		{ID: "b1", Category: "channel", Key: "max_channels", Value: "not-a-number", ValueType: "int"},
		{ID: "b2", Category: "channel", Key: "drop_frames", Value: "maybe", ValueType: "bool"},
		{ID: "b3", Category: "webrtc", Key: "bitrate", Value: "12.5abc", ValueType: "int"},
		{ID: "b4", Category: "tracker", Key: "max_age", Value: "", ValueType: "int"},
		{ID: "b5", Category: "unknown_category", Key: "whatever", Value: "x", ValueType: "string"},
		{ID: "b6", Category: "logging", Key: "unknown_key", Value: "x", ValueType: "string"},
	}
	for _, c := range bad {
		if err := st.SaveSystemConfig(ctx, c); err != nil {
			t.Fatalf("preload %s/%s: %v", c.Category, c.Key, err)
		}
	}

	if err := SyncConfigWithStore(ctx, cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore must not fail on invalid values: %v", err)
	}

	if cfg.Channel.MaxChannels != 8 {
		t.Errorf("MaxChannels = %d, want yaml value 8 (invalid db value skipped)", cfg.Channel.MaxChannels)
	}
	if cfg.Outputs.WebRTC.Bitrate != 1000 {
		t.Errorf("Bitrate = %d, want yaml value (invalid db value skipped)", cfg.Outputs.WebRTC.Bitrate)
	}
	if cfg.AI.Tracker.MaxAge != 30 {
		t.Errorf("Tracker.MaxAge = %d, want yaml value (empty db value skipped)", cfg.AI.Tracker.MaxAge)
	}
}

func TestLoadModelsFromStore_FullReplaceAndSkipDisabled(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	ctx := context.Background()

	models := []*model.ModelRecord{
		{ID: "m1", Type: "yolo26n", ModelPath: "/db/m1.onnx", ConfThreshold: 0.5, Enabled: true},
		{ID: "m2", Type: "yolo26n-pose", ModelPath: "/db/m2.onnx", Enabled: false}, // 禁用
		{ID: "m3", Type: "yolo26n-seg", ModelPath: "/db/m3.onnx", InputSize: 640, Classes: []int{1, 2}, Enabled: true},
	}
	for _, m := range models {
		if err := st.SaveModel(ctx, m); err != nil {
			t.Fatalf("SaveModel %s: %v", m.ID, err)
		}
	}

	if err := LoadModelsFromStore(ctx, cfg, st); err != nil {
		t.Fatalf("LoadModelsFromStore: %v", err)
	}

	// 整体替换：YAML 残留必须消失，只含 DB 启用模型
	if len(cfg.AI.Models) != 2 {
		t.Fatalf("len(Models) = %d (%v), want exactly {m1,m3} (yaml phantom gone, disabled skipped)",
			len(cfg.AI.Models), cfg.AI.Models)
	}
	if _, ok := cfg.AI.Models["phantom_yaml_model"]; ok {
		t.Error("yaml residual model should be removed by full replace")
	}
	if _, ok := cfg.AI.Models["m2"]; ok {
		t.Error("disabled model m2 must not be loaded")
	}
	m1 := cfg.AI.Models["m1"]
	if m1.ModelPath != "/db/m1.onnx" || m1.ConfThreshold != 0.5 {
		t.Errorf("m1 = %+v, want db fields", m1)
	}
	m3 := cfg.AI.Models["m3"]
	if m3.InputSize != 640 || len(m3.Classes) != 2 {
		t.Errorf("m3 = %+v, want db fields (InputSize 640, 2 classes)", m3)
	}
}

func TestSyncConfigWithStore_Idempotent_SecondRunKeepsEditedValues(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()
	ctx := context.Background()

	if err := SyncConfigWithStore(ctx, cfg, st); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// 模拟用户改配置 + 二次启动
	if err := st.SaveSystemConfig(ctx, &model.SystemConfig{
		ID: "edit_mc", Category: "channel", Key: "max_channels", Value: "5", ValueType: "int",
	}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := st.SaveAIGlobalConfig(ctx, "models_dir", "/edited/models"); err != nil {
		t.Fatalf("edit ai: %v", err)
	}

	cfg2 := baseCfg()
	if err := SyncConfigWithStore(ctx, cfg2, st); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if cfg2.Channel.MaxChannels != 5 {
		t.Errorf("MaxChannels = %d, want edited 5 (seed must not overwrite existing)", cfg2.Channel.MaxChannels)
	}
	if cfg2.AI.ModelsDir != "/edited/models" {
		t.Errorf("ModelsDir = %q, want edited value (seed must not overwrite existing)", cfg2.AI.ModelsDir)
	}
}

func TestSeedDefaultUser_FirstRunAndIdempotent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	u, err := st.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("GetUserByUsername: %v", err)
	}
	if u != nil {
		t.Fatal("admin should not exist before seeding")
	}
	if err := SeedIfEmpty(ctx, st, baseCfg()); err != nil {
		t.Fatalf("SeedIfEmpty: %v", err)
	}

	u, err = st.GetUserByUsername(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("admin after seed: u=%v err=%v", u, err)
	}
	if u.Role != "admin" || u.Status != "active" {
		t.Errorf("admin = role=%q status=%q, want admin/active", u.Role, u.Status)
	}
	if !u.PasswordChangeRequired {
		t.Error("seeded admin must have PasswordChangeRequired=true (Q5-T06 e2e 已验证的前端强制改密前提)")
	}
	if u.PasswordHash == "" || u.PasswordHash == "admin" {
		t.Error("password must be bcrypt-hashed, not stored plaintext")
	}

	// 幂等：再次 SeedIfEmpty 不覆盖已有用户（SaveUser 按 ID upsert，
	// 改 ID 会触发 username 唯一约束——故改非键字段验证覆盖与否）
	u.DisplayName = "mutated"
	if err := st.SaveUser(ctx, u); err != nil {
		t.Fatalf("mutate user: %v", err)
	}
	if err := SeedIfEmpty(ctx, st, baseCfg()); err != nil {
		t.Fatalf("second SeedIfEmpty: %v", err)
	}
	u2, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || u2 == nil {
		t.Fatalf("admin after reseed: u=%v err=%v", u2, err)
	}
	if u2.DisplayName != "mutated" {
		t.Errorf("admin.DisplayName = %q, want mutated (idempotent seed must not overwrite)", u2.DisplayName)
	}
}

func TestSyncConfigWithStore_SeededAdminOnFreshDB(t *testing.T) {
	st := newTestStore(t)
	cfg := baseCfg()

	if err := SyncConfigWithStore(context.Background(), cfg, st); err != nil {
		t.Fatalf("SyncConfigWithStore: %v", err)
	}
	u, err := st.GetUserByUsername(context.Background(), "admin")
	if err != nil || u == nil {
		t.Fatalf("seeded admin missing: u=%v err=%v", u, err)
	}
	if !u.PasswordChangeRequired {
		t.Error("PasswordChangeRequired must be true on fresh db")
	}
}

func TestWarnStartupParamsInStore_NoMutation(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	// 模拟误将启动参数写入 DB 的场景：应只警告，不修改、不删除、不报错
	if err := st.SaveSystemConfig(ctx, &model.SystemConfig{
		ID: "w1", Category: "server", Key: "port", Value: "9999", ValueType: "int",
	}); err != nil {
		t.Fatalf("preload server.port: %v", err)
	}
	if err := st.SaveSystemConfig(ctx, &model.SystemConfig{
		ID: "w2", Category: "logging", Key: "output", Value: "/tmp/x.log", ValueType: "string",
	}); err != nil {
		t.Fatalf("preload logging.output: %v", err)
	}

	WarnStartupParamsInStore(ctx, st) // 只观察是否 panic / error

	c, err := st.GetSystemConfig(ctx, "server", "port")
	if err != nil || c == nil || c.Value != "9999" {
		t.Errorf("server.port should be untouched, got c=%v err=%v", c, err)
	}
	c, err = st.GetSystemConfig(ctx, "logging", "output")
	if err != nil || c == nil || c.Value != "/tmp/x.log" {
		t.Errorf("logging.output should be untouched, got c=%v err=%v", c, err)
	}
}
