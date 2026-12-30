package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/DavidSche/raven-go/pkg/logger"
)

type Config struct {
	Server   ServerConfig    `yaml:"server"`
	AI       AIConfig        `yaml:"ai"`
	Runtime  RuntimeConfig   `yaml:"runtime"`
	Channel  ChannelConfig   `yaml:"channel"`
	Pipeline *PipelineConfig `yaml:"pipeline,omitempty"`
	Rules    RulesConfig     `yaml:"rules"`
	Outputs  OutputsConfig   `yaml:"outputs"`
	Logging  LoggingConfig   `yaml:"logging"`
	Store    StoreConfig     `yaml:"store"`
	Scenario ScenarioConfig  `yaml:"scenario"`

	LoadedPath string `yaml:"-" json:"-"`
}

type ServerConfig struct {
	Host           string   `yaml:"host"`
	Port           int      `yaml:"port"`
	Mode           string   `yaml:"mode"`
	AuthKeys       []string `yaml:"auth_keys"`
	AllowAnonymous bool     `yaml:"allow_anonymous"`
	JWTSecret      string   `yaml:"jwt_secret"`
	SecureCookie   bool     `yaml:"secure_cookie"`
	// AllowedOrigins 是跨域白名单。为空时按 fail-closed 处理：只允许同源请求，
	// 仅 server.mode=debug 的开发模式下才回显请求 Origin。
	AllowedOrigins []string `yaml:"allowed_origins"`
	// MetricsPublic=true 时 /metrics 无鉴权开放（仅供受信网络/本地采集使用）。
	// 默认 false：/metrics 要求 admin 认证（X-API-Key / JWT）。
	MetricsPublic bool `yaml:"metrics_public"`
}

// AnomalyContextConfig binds RMP calibration and deployment context. Resolutions
// are supplied per frame by SubmitAnomalyTask; ROI identity is deployment config.
type AnomalyContextConfig struct {
	DeploymentBindingID string `yaml:"deployment_binding_id" json:"deployment_binding_id"`
	CameraID            string `yaml:"camera_id" json:"camera_id"`
	StreamID            string `yaml:"stream_id" json:"stream_id"`
	ROIPolicyHash       string `yaml:"roi_policy_hash" json:"roi_policy_hash"`
	ROIPolicyVersion    string `yaml:"roi_policy_version" json:"roi_policy_version"`
	LightingProfile     string `yaml:"lighting_profile" json:"lighting_profile"`
	Environment         string `yaml:"environment" json:"environment"`
}

type ModelConfig struct {
	Type          string  `yaml:"type" json:"type"`
	ModelPath     string  `yaml:"model_path" json:"model_path"`
	OnnxLibPath   string  `yaml:"-" json:"-"`
	UseCUDA       *bool   `yaml:"-" json:"-"`
	UseCoreML     *bool   `yaml:"-" json:"-"`
	NumThreads    int     `yaml:"num_threads" json:"num_threads"`
	ConfThreshold float32 `yaml:"conf_threshold" json:"conf_threshold"`
	IOUThreshold  float32 `yaml:"iou_threshold" json:"iou_threshold"`
	// MaskThreshold is the sigmoid mask binarization threshold for segmentation
	// models. 0 means "use the engine default" (0.5).
	MaskThreshold float32 `yaml:"mask_threshold" json:"mask_threshold"`
	InputSize     int     `yaml:"input_size" json:"input_size"`
	NumClasses    int     `yaml:"num_classes" json:"num_classes"`
	DynamicBatch  bool    `yaml:"dynamic_batch" json:"dynamic_batch"`
	NumBodyPoints int     `yaml:"num_body_points" json:"num_body_points"`
	NumSelect     int     `yaml:"num_select" json:"num_select"`
	MaxTextLen    int     `yaml:"max_text_len" json:"max_text_len"`
	Classes       []int   `yaml:"classes" json:"classes"`
	Half          bool    `yaml:"half" json:"half"`
	Int8          bool    `yaml:"int8" json:"int8"`
	Segmentation  bool    `yaml:"segmentation" json:"segmentation"`
	Task          string  `yaml:"task" json:"task"`
	Description   string  `yaml:"description" json:"description"`
	ApiVersion    uint32  `yaml:"api_version" json:"api_version"`

	Captions []string `yaml:"captions" json:"captions,omitempty"`

	AnomalyContext *AnomalyContextConfig `yaml:"anomaly_context,omitempty" json:"anomaly_context,omitempty"`

	// Anomaly runtime opt-ins. When nil, the RMP manifest values remain authoritative.
	OutputAnomalyMap *bool `yaml:"output_anomaly_map,omitempty" json:"output_anomaly_map,omitempty"`
	MapDownsample    *int  `yaml:"map_downsample,omitempty" json:"map_downsample,omitempty"`

	Interpolation   string     `yaml:"interpolation" json:"interpolation,omitempty"`
	LetterboxColor  [3]uint8   `yaml:"letterbox_color" json:"letterbox_color,omitempty"`
	LetterboxAlign  string     `yaml:"letterbox_align" json:"letterbox_align,omitempty"`
	NormalizeMethod string     `yaml:"normalize_method" json:"normalize_method,omitempty"`
	NormalizeMean   [3]float32 `yaml:"normalize_mean" json:"normalize_mean,omitempty"`
	NormalizeStd    [3]float32 `yaml:"normalize_std" json:"normalize_std,omitempty"`
}

type AIConfig struct {
	UseCUDA      bool                   `yaml:"use_cuda" json:"use_cuda"`
	UseCoreML    bool                   `yaml:"use_coreml" json:"use_coreml"`
	OnnxLibPath  string                 `yaml:"onnx_lib_path" json:"onnx_lib_path"`
	ModelsDir    string                 `yaml:"models_dir" json:"models_dir"`
	AutoSync     bool                   `yaml:"auto_sync" json:"auto_sync"`
	Models       map[string]ModelConfig `yaml:"models"`
	DefaultModel string                 `yaml:"default_model"`
	Tracker      TrackerConfig          `yaml:"tracker"`
	Verifier     VerifierConfig         `yaml:"verifier"`
}

type VerifierConfig struct {
	HistorySize  int     `yaml:"history_size"`
	Threshold    float64 `yaml:"threshold"`
	IOUThreshold float64 `yaml:"iou_threshold"`
}

type InferenceConfig struct {
	Mode           string `yaml:"mode"`
	MaxBatch       int    `yaml:"max_batch"`
	QueueSize      int    `yaml:"queue_size"`
	NumWorkers     int    `yaml:"num_workers"`
	BatchTimeout   int    `yaml:"batch_timeout"`
	PredictTimeout int    `yaml:"predict_timeout"`
	UseSHM         bool   `yaml:"use_shm"`
	SHMSlots       int    `yaml:"shm_slots"`
}

type RuntimeConfig struct {
	Inference   InferenceConfig   `yaml:"inference"`
	Scheduling  SchedulingConfig  `yaml:"scheduling"`
	Batching    BatchingConfig    `yaml:"batching"`
	LoadControl LoadControlConfig `yaml:"load_control"`
	Adaptive    AdaptiveConfig    `yaml:"adaptive"`
}

type SchedulingConfig struct {
	Strategy           string         `yaml:"strategy"`
	MaxQueuePerChannel int            `yaml:"max_queue_per_channel"`
	OutputQueueSize    int            `yaml:"output_queue_size"`
	Weights            map[string]int `yaml:"weights"`
}

type BatchingConfig struct {
	MaxBatch          int   `yaml:"max_batch"`
	MaxPerChannel     int   `yaml:"max_per_channel"`
	Timeout           int   `yaml:"timeout"`
	OutputSize        int   `yaml:"output_size"`
	MaxFrameGap       int64 `yaml:"max_frame_gap"`
	MaxWaitPerChannel int   `yaml:"max_wait_per_channel"`
}

type LoadControlConfig struct {
	GlobalMaxFPS         float64            `yaml:"global_max_fps"`
	MaxFPSPerChannel     map[string]float64 `yaml:"max_fps_per_channel,omitempty"`
	GlobalDropRatio      float64            `yaml:"global_drop_ratio"`
	OverlayMaxAge        int                `yaml:"overlay_max_age"`
	BacklogThresholdHigh int                `yaml:"backlog_threshold_high"`
	BacklogThresholdLow  int                `yaml:"backlog_threshold_low"`
	LatencyThresholdHigh int                `yaml:"latency_threshold_high"`
	LatencyThresholdLow  int                `yaml:"latency_threshold_low"`
}

type AdaptiveConfig struct {
	Enabled         bool    `yaml:"enabled"`
	HighWaterMark   int     `yaml:"high_water_mark"`
	LowWaterMark    int     `yaml:"low_water_mark"`
	BaseBatch       int     `yaml:"base_batch"`
	MaxBatchLimit   int     `yaml:"max_batch_limit"`
	MinBatch        int     `yaml:"min_batch"`
	AdjustInterval  int     `yaml:"adjust_interval"`
	MinWeightFactor float64 `yaml:"min_weight_factor"`
}

// Validate 检查运行期配置的一致性，返回可读的告警列表（不阻断启动）。
// 告警由调用方（Load）统一走 pkg/logger 输出，避免库代码直接写 stdout：
// 那样会绕过日志分级/采集，且在测试中污染标准输出。
func (r *RuntimeConfig) Validate() []string {
	var warnings []string
	if r.Adaptive.Enabled {
		if r.Adaptive.BaseBatch > r.Batching.MaxBatch {
			warnings = append(warnings, fmt.Sprintf(
				"adaptive.base_batch(%d) > batching.max_batch(%d), adaptive will override at runtime",
				r.Adaptive.BaseBatch, r.Batching.MaxBatch))
		}
		if r.Adaptive.MaxBatchLimit > 0 && r.Adaptive.MaxBatchLimit < r.Batching.MaxBatch {
			warnings = append(warnings, fmt.Sprintf(
				"adaptive.max_batch_limit(%d) < batching.max_batch(%d), adaptive will cap batch size",
				r.Adaptive.MaxBatchLimit, r.Batching.MaxBatch))
		}
		if r.Adaptive.BaseBatch < r.Adaptive.MinBatch {
			warnings = append(warnings, fmt.Sprintf(
				"adaptive.base_batch(%d) < adaptive.min_batch(%d)",
				r.Adaptive.BaseBatch, r.Adaptive.MinBatch))
		}
	}
	if r.Batching.MaxBatch <= 0 {
		warnings = append(warnings, fmt.Sprintf("batching.max_batch must be > 0, got %d", r.Batching.MaxBatch))
	}
	if r.Scheduling.MaxQueuePerChannel <= 0 {
		warnings = append(warnings, fmt.Sprintf("scheduling.max_queue_per_channel must be > 0, got %d", r.Scheduling.MaxQueuePerChannel))
	}
	return warnings
}

type ChannelConfig struct {
	ModelKey        string  `yaml:"model_key"`
	MaxChannels     int     `yaml:"max_channels"`
	FrameQueueSize  int     `yaml:"frame_queue_size"`
	ResultQueueSize int     `yaml:"result_queue_size"`
	TargetFPS       int     `yaml:"target_fps"`
	SourceFPS       int     `yaml:"source_fps"`
	ReadWidth       int     `yaml:"read_width"`
	ReadHeight      int     `yaml:"read_height"`
	RTSPTransport   string  `yaml:"rtsp_transport"`
	ProbeSize       int     `yaml:"probe_size"`
	AnalyzeDuration int     `yaml:"analyze_duration"`
	MaxDelay        int     `yaml:"max_delay"`
	DropFrames      bool    `yaml:"drop_frames"`
	MaxRetries      int     `yaml:"max_retries"`
	DecodeQueueSize int     `yaml:"decode_queue_size"`
	AdaptiveDrop    bool    `yaml:"adaptive_drop"`
	QueueThreshold  float64 `yaml:"queue_threshold"`

	ReconnectBaseDelay    int `yaml:"reconnect_base_delay"`
	ReconnectMaxDelay     int `yaml:"reconnect_max_delay"`
	ReconnectSlowProbe    int `yaml:"reconnect_slow_probe"`
	ReconnectSlowInterval int `yaml:"reconnect_slow_interval"`
	ReadFrameTimeout      int `yaml:"read_frame_timeout"`
	DecoderStartRetries   int `yaml:"decoder_start_retries"`
	DecoderStartDelay     int `yaml:"decoder_start_delay"`
	ValidateTimeout       int `yaml:"validate_timeout"`
	HealthCheckInterval   int `yaml:"health_check_interval"`
	HealthDegradedSec     int `yaml:"health_degraded_sec"`
	HealthDisconnectedSec int `yaml:"health_disconnected_sec"`
}

type StageConfig struct {
	Name       string         `yaml:"name" json:"name"`
	Enabled    bool           `yaml:"enabled" json:"enabled"`
	Params     map[string]any `yaml:"params,omitempty" json:"params,omitempty"`
	ChannelRef string         `yaml:"channel_ref,omitempty" json:"channel_ref,omitempty"`
	ModelKey   string         `yaml:"model_key,omitempty" json:"model_key,omitempty"`
	Mode       string         `yaml:"mode,omitempty" json:"mode,omitempty"`
}

type PipelineConfig struct {
	Stages                []StageConfig      `yaml:"stages" json:"stages"`
	ROI                   *PipelineROIConfig `yaml:"roi,omitempty" json:"roi,omitempty"`
	OverlayMaxAgeMs       int                `yaml:"overlay_max_age_ms" json:"overlay_max_age_ms"`
	PanicBreakerThreshold int                `yaml:"panic_breaker_threshold" json:"panic_breaker_threshold"`
}

type ChannelProfile struct {
	Description string          `yaml:"description" json:"description"`
	ModelKey    string          `yaml:"model_key" json:"model_key"`
	TargetFPS   *int            `yaml:"target_fps,omitempty" json:"target_fps,omitempty"`
	Pipeline    *PipelineConfig `yaml:"pipeline" json:"pipeline"`
	DSLRules    []any           `yaml:"dsl_rules,omitempty" json:"dsl_rules,omitempty"`
	Graph       string          `yaml:"graph,omitempty" json:"graph,omitempty"`
}

type ResolvedChannelConfig struct {
	ModelKey             string
	TargetFPS            int
	DisplayMaxDelay      int
	DisplayOverlayMaxAge int
	Pipeline             *PipelineConfig
	DSLRules             []any
}

func ResolveChannelProfile(global *ChannelConfig, outputs *OutputsConfig, globalPipeline *PipelineConfig, profile *ChannelProfile) ResolvedChannelConfig {
	r := ResolvedChannelConfig{
		ModelKey:             global.ModelKey,
		TargetFPS:            global.TargetFPS,
		DisplayMaxDelay:      outputs.WebRTC.DisplayMaxDelay,
		DisplayOverlayMaxAge: outputs.WebRTC.DisplayOverlayMaxAge,
		Pipeline:             globalPipeline,
	}
	if profile == nil {
		return r
	}
	if profile.ModelKey != "" {
		r.ModelKey = profile.ModelKey
	}
	if profile.TargetFPS != nil {
		r.TargetFPS = *profile.TargetFPS
	}
	if profile.Pipeline != nil {
		r.Pipeline = profile.Pipeline
	}
	if len(profile.DSLRules) > 0 {
		r.DSLRules = profile.DSLRules
	}
	return r
}

type RulesConfig struct {
	Enabled bool                      `yaml:"enabled" json:"enabled"`
	Types   map[string]RuleTypeConfig `yaml:"types" json:"types"`
}

type RuleTypeConfig struct {
	Label         string         `yaml:"label" json:"label"`
	Event         string         `yaml:"event" json:"event"`
	Priority      string         `yaml:"priority" json:"priority"`
	Description   string         `yaml:"description" json:"description"`
	DefaultParams map[string]any `yaml:"default_params" json:"default_params"`
}

type OutputsConfig struct {
	WebRTC   WebRTCOutputConfig `yaml:"webrtc"`
	EventBus EventBusConfig     `yaml:"event_bus"`
}

type WebRTCOutputConfig struct {
	Enabled                         bool              `yaml:"enabled"`
	Path                            string            `yaml:"path"`
	Source                          string            `yaml:"source"`
	ICEServers                      []ICEServerConfig `yaml:"ice_servers"`
	VideoCodec                      string            `yaml:"video_codec"`
	Bitrate                         int               `yaml:"bitrate"`
	EveryN                          int               `yaml:"every_n"`
	DisplayMaxDelay                 int               `yaml:"display_max_delay"`
	DisplayOverlayMaxAge            int               `yaml:"display_overlay_max_age"`
	EncoderRestartConsecutiveErrors int               `yaml:"encoder_restart_consecutive_errors"`
	EncoderSuspendTimeoutCount      int               `yaml:"encoder_suspend_timeout_count"`
	EncoderBackoffBaseMs            int               `yaml:"encoder_backoff_base_ms"`
	EncoderRetryMinIntervalMs       int               `yaml:"encoder_retry_min_interval_ms"`
}

type EventBusConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Path      string `yaml:"path"`
	Source    string `yaml:"source"`
	QueueSize int    `yaml:"queue_size"`
	Workers   int    `yaml:"workers"`
}

type ICEServerConfig struct {
	URLs       []string `yaml:"urls"`
	Username   string   `yaml:"username"`
	Credential string   `yaml:"credential"`
}

type ScenarioConfig struct {
	IdleTimeoutMs     int `yaml:"idle_timeout_ms"`
	CleanupIntervalMs int `yaml:"cleanup_interval_ms"`
	ReleaseTimeoutMs  int `yaml:"release_timeout_ms"`
	TrackTTL          int `yaml:"track_ttl"`
}

type TrackerConfig struct {
	Type         string  `yaml:"type"`
	MaxAge       int     `yaml:"max_age"`
	MinHits      int     `yaml:"min_hits"`
	IOUThreshold float32 `yaml:"iou_threshold"`
	TrackThresh  float32 `yaml:"track_thresh"`
	HighThresh   float32 `yaml:"high_thresh"`
	MatchThresh  float32 `yaml:"match_thresh"`
	FrameRate    int     `yaml:"frame_rate"`
	TrackBuffer  int     `yaml:"track_buffer"`
}

type PipelineROIConfig struct {
	Enabled         bool     `yaml:"enabled" json:"enabled"`
	ThrottleMs      int      `yaml:"throttle_ms" json:"throttle_ms"`
	MaxQueueSize    int      `yaml:"max_queue_size" json:"max_queue_size"`
	MaxTrackEntries int      `yaml:"max_track_entries" json:"max_track_entries"`
	Labels          []string `yaml:"labels" json:"labels"`
}

type LoggingConfig struct {
	Level            string `yaml:"level"`
	Format           string `yaml:"format"`
	Output           string `yaml:"output"`
	RotateDaily      bool   `yaml:"rotate_daily"`
	RetentionDays    int    `yaml:"retention_days"`
	SamplingEnabled  bool   `yaml:"sampling_enabled"`
	SampleInitial    int    `yaml:"sample_initial"`
	SampleThereafter int    `yaml:"sample_thereafter"`
}

type StoreConfig struct {
	Driver            string `yaml:"driver"`
	DSN               string `yaml:"dsn"`
	AutoMigrate       bool   `yaml:"auto_migrate"`
	WALMode           bool   `yaml:"wal_mode"`
	MaxOpenConns      int    `yaml:"max_open_conns"`
	MaxIdleConns      int    `yaml:"max_idle_conns"`
	ConnMaxLifetimeMs int    `yaml:"conn_max_lifetime_ms"`
	ConnMaxIdleTimeMs int    `yaml:"conn_max_idle_time_ms"`
}

func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Host:           "0.0.0.0",
			Port:           8080,
			Mode:           "debug",
			SecureCookie:   false,
			AllowedOrigins: nil,
		},
		AI: AIConfig{
			Models:       map[string]ModelConfig{},
			DefaultModel: "default",
			ModelsDir:    "./models",
			AutoSync:     true,
			Tracker: TrackerConfig{
				Type:         "bytetrack",
				MaxAge:       30,
				MinHits:      3,
				IOUThreshold: 0.3,
				TrackThresh:  0.5,
				HighThresh:   0.1,
				MatchThresh:  0.8,
				FrameRate:    30,
				TrackBuffer:  30,
			},
			Verifier: VerifierConfig{
				HistorySize:  15,
				Threshold:    0.00005,
				IOUThreshold: 0.6,
			},
		},
		Runtime: RuntimeConfig{
			Inference: InferenceConfig{
				Mode:           "thread",
				MaxBatch:       4,
				QueueSize:      32,
				NumWorkers:     4,
				BatchTimeout:   8,
				PredictTimeout: 30000,
				UseSHM:         false,
				SHMSlots:       8,
			},
			Scheduling: SchedulingConfig{
				Strategy:           "round_robin",
				MaxQueuePerChannel: 8,
				OutputQueueSize:    32,
				Weights:            map[string]int{},
			},
			Batching: BatchingConfig{
				MaxBatch:          4,
				MaxPerChannel:     2,
				Timeout:           8,
				OutputSize:        32,
				MaxFrameGap:       30,
				MaxWaitPerChannel: 50,
			},
			LoadControl: LoadControlConfig{
				GlobalMaxFPS:         120,
				GlobalDropRatio:      0.3,
				OverlayMaxAge:        300,
				BacklogThresholdHigh: 24,
				BacklogThresholdLow:  8,
				LatencyThresholdHigh: 200,
				LatencyThresholdLow:  50,
			},
			Adaptive: AdaptiveConfig{
				Enabled:         true,
				HighWaterMark:   50,
				LowWaterMark:    10,
				BaseBatch:       4,
				MaxBatchLimit:   8,
				MinBatch:        1,
				AdjustInterval:  50,
				MinWeightFactor: 0.2,
			},
		},
		Channel: ChannelConfig{
			ModelKey:              "default",
			MaxChannels:           16,
			FrameQueueSize:        4,
			ResultQueueSize:       4,
			TargetFPS:             20,
			SourceFPS:             30,
			ReadWidth:             640,
			ReadHeight:            480,
			RTSPTransport:         "tcp",
			ProbeSize:             32768,
			AnalyzeDuration:       0,
			MaxDelay:              0,
			DropFrames:            true,
			MaxRetries:            -1,
			DecodeQueueSize:       3,
			ReconnectBaseDelay:    2000,
			ReconnectMaxDelay:     60000,
			ReconnectSlowProbe:    10,
			ReconnectSlowInterval: 300000,
			ReadFrameTimeout:      5000,
			DecoderStartRetries:   3,
			DecoderStartDelay:     500,
			ValidateTimeout:       5000,
			HealthCheckInterval:   5000,
			HealthDegradedSec:     10,
			HealthDisconnectedSec: 60,
		},
		Pipeline: &PipelineConfig{
			OverlayMaxAgeMs:       1000,
			PanicBreakerThreshold: 10,
			Stages: []StageConfig{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true},
			},
		},
		Rules: RulesConfig{
			Enabled: true,
			Types: map[string]RuleTypeConfig{
				"intrusion":  {Label: "intrusion", Event: "intrusion", Priority: "high", Description: "target enters forbidden region"},
				"dwell":      {Label: "dwell", Event: "dwell", Priority: "high", Description: "target stays in region", DefaultParams: map[string]any{"duration": 5}},
				"exclusion":  {Label: "exclusion", Event: "exclusion", Priority: "high", Description: "target enters forbidden region"},
				"loitering":  {Label: "loitering", Event: "loitering", Priority: "high", Description: "target loiters in region"},
				"cross_line": {Label: "cross line", Event: "cross_line", Priority: "normal", Description: "target crosses line"},
				"roi_exit":   {Label: "roi exit", Event: "roi_exit", Priority: "normal", Description: "target leaves region"},
				"count":      {Label: "region count", Event: "count", Priority: "normal", Description: "count targets in region"},
				"blacklist":  {Label: "blacklist", Event: "", Priority: "low", Description: "hide detections in region"},
				"anomaly_score": {
					Label:         "anomaly score",
					Event:         "anomaly",
					Priority:      "high",
					Description:   "image-level anomaly score exceeds RMP threshold",
					DefaultParams: map[string]any{"consecutive_frames": 3, "alert_cooldown_seconds": 30},
				},
				"anomaly_recovery": {
					Label:         "anomaly recovery",
					Event:         "anomaly_recovery",
					Priority:      "low",
					Description:   "image-level anomaly score returns below RMP threshold",
					DefaultParams: map[string]any{"recovery_frames": 1},
				},
			},
		},
		Outputs: OutputsConfig{
			WebRTC: WebRTCOutputConfig{
				Enabled:                         true,
				Path:                            "fast",
				Source:                          "overlay",
				ICEServers:                      []ICEServerConfig{{URLs: []string{"stun:stun.l.google.com:19302"}}},
				VideoCodec:                      "VP8",
				Bitrate:                         2000000,
				EveryN:                          1,
				DisplayMaxDelay:                 500,
				DisplayOverlayMaxAge:            1000,
				EncoderRestartConsecutiveErrors: 3,
				EncoderSuspendTimeoutCount:      10,
				EncoderBackoffBaseMs:            10000,
				EncoderRetryMinIntervalMs:       2000,
			},
			EventBus: EventBusConfig{
				Enabled:   true,
				Path:      "async",
				Source:    "rule_engine",
				QueueSize: 512,
				Workers:   8,
			},
		},
		Logging: LoggingConfig{
			Level:            "info",
			Format:           "json",
			Output:           "stdout",
			RotateDaily:      true,
			RetentionDays:    14,
			SamplingEnabled:  true,
			SampleInitial:    10,
			SampleThereafter: 100,
		},
		Store: StoreConfig{
			Driver:            "sqlite",
			DSN:               "./data/raven.db",
			AutoMigrate:       true,
			WALMode:           true,
			ConnMaxLifetimeMs: 1800000,
			ConnMaxIdleTimeMs: 300000,
		},
		Scenario: ScenarioConfig{
			IdleTimeoutMs:     300000,
			CleanupIntervalMs: 60000,
			ReleaseTimeoutMs:  10000,
			TrackTTL:          5,
		},
	}
}

func (c *AIConfig) GetModelConfig(modelKey string) (*ModelConfig, error) {
	if modelKey == "" {
		modelKey = c.DefaultModel
	}
	model, exists := c.Models[modelKey]
	if !exists {
		return nil, fmt.Errorf("model config not found: %s", modelKey)
	}
	return &model, nil
}

func (c *AIConfig) GetEffectiveUseCUDA() bool       { return c.UseCUDA }
func (c *AIConfig) GetEffectiveUseCoreML() bool     { return c.UseCoreML }
func (c *AIConfig) GetEffectiveOnnxLibPath() string { return c.OnnxLibPath }
func (c *AIConfig) GetEffectiveModelsDir() string {
	if c.ModelsDir != "" {
		return c.ModelsDir
	}
	return "./models"
}

func (c *AIConfig) ListModels() []string {
	keys := make([]string, 0, len(c.Models))
	for k := range c.Models {
		keys = append(keys, k)
	}
	return keys
}

func Load(path string) (*Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	cfg.applyOutputDefaults()
	for _, warning := range cfg.Runtime.Validate() {
		logger.Warnw("runtime config warning", "warning", warning, "config", path)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg.LoadedPath = path
	return cfg, nil
}

func (c *Config) applyOutputDefaults() {
	if c.Outputs.WebRTC.Path == "" {
		c.Outputs.WebRTC.Path = "fast"
	}
	if c.Outputs.WebRTC.Source == "" {
		c.Outputs.WebRTC.Source = "overlay"
	}
	if c.Outputs.EventBus.Path == "" {
		c.Outputs.EventBus.Path = "async"
	}
	if c.Outputs.EventBus.Source == "" {
		c.Outputs.EventBus.Source = "rule_engine"
	}
}

func (c *Config) Validate() error {
	if c.Channel.TargetFPS < 1 || c.Channel.TargetFPS > 120 {
		return fmt.Errorf("channel target_fps must be between 1 and 120, got %d", c.Channel.TargetFPS)
	}
	if c.Runtime.Inference.MaxBatch < 1 || c.Runtime.Inference.MaxBatch > 32 {
		return fmt.Errorf("inference max_batch must be between 1 and 32, got %d", c.Runtime.Inference.MaxBatch)
	}
	if c.Runtime.Inference.NumWorkers < 1 || c.Runtime.Inference.NumWorkers > 16 {
		return fmt.Errorf("inference num_workers must be between 1 and 16, got %d", c.Runtime.Inference.NumWorkers)
	}

	for key, model := range c.AI.Models {
		if model.ModelPath != "" {
			if _, err := os.Stat(model.ModelPath); os.IsNotExist(err) {
				return fmt.Errorf("model %q path does not exist: %s", key, model.ModelPath)
			}
		}
		if model.ConfThreshold < 0 || model.ConfThreshold > 1 {
			return fmt.Errorf("model %q conf_threshold must be between 0 and 1, got %f", key, model.ConfThreshold)
		}
		if model.IOUThreshold < 0 || model.IOUThreshold > 1 {
			return fmt.Errorf("model %q iou_threshold must be between 0 and 1, got %f", key, model.IOUThreshold)
		}
		if model.MaskThreshold < 0 || model.MaskThreshold > 1 {
			return fmt.Errorf("model %q mask_threshold must be between 0 and 1, got %f", key, model.MaskThreshold)
		}
		if model.Task == "anomaly" && model.AnomalyContext == nil {
			return fmt.Errorf("anomaly model %q requires anomaly_context", key)
		}
		if model.MapDownsample != nil && (*model.MapDownsample < 1 || *model.MapDownsample > 16) {
			return fmt.Errorf("model %q map_downsample must be between 1 and 16, got %d", key, *model.MapDownsample)
		}
		if model.Task == "anomaly" && model.OutputAnomalyMap != nil && !*model.OutputAnomalyMap &&
			model.MapDownsample != nil && *model.MapDownsample > 1 {
			return fmt.Errorf("model %q map_downsample requires output_anomaly_map", key)
		}
	}

	if c.Runtime.Adaptive.Enabled {
		if c.Runtime.Adaptive.HighWaterMark <= c.Runtime.Adaptive.LowWaterMark {
			return fmt.Errorf("adaptive high_water_mark (%d) must be greater than low_water_mark (%d)",
				c.Runtime.Adaptive.HighWaterMark, c.Runtime.Adaptive.LowWaterMark)
		}
		if c.Runtime.Adaptive.MinBatch < 1 {
			return fmt.Errorf("adaptive min_batch must be >= 1, got %d", c.Runtime.Adaptive.MinBatch)
		}
	}

	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("server port must be between 1 and 65535, got %d", c.Server.Port)
	}

	return nil
}

func (c *Config) Save(path string) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
