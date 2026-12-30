package dsl

// ─── Action Config Structs (ConfigZero for ComponentDescriptor) ──────────
// These structs serve as ConfigZero values for core.RegisterComponentAction.
// They also carry json tags for JSON Schema generation via core.GenerateSchema.
// The actual Action execution structs (AlertAction, etc.) remain unchanged.

// AlertConfig is the ConfigZero for the alert action.
type AlertConfig struct {
	EventType string  `json:"event_type" jsonschema:"title=事件类型,enum=intrusion,enum=loitering,enum=count,enum=crossing,enum=proximity_threshold,enum=custom"`
	Cooldown  float64 `json:"cooldown" jsonschema:"title=冷却时间(秒),minimum=0"`
}

// CountConfig is the ConfigZero for the count action.
type CountConfig struct {
	Key       string `json:"key" jsonschema:"title=计数键"`
	WindowSec int    `json:"window_sec" jsonschema:"title=窗口(秒),minimum=0"`
	RegionID  string `json:"region_id,omitempty" jsonschema:"title=区域ID"`
}

// TagConfig is the ConfigZero for the tag action.
type TagConfig struct {
	Key   string `json:"key" jsonschema:"title=标记键"`
	Value any    `json:"value" jsonschema:"title=标记值"`
}

// WebhookConfig is the ConfigZero for the webhook action.
type WebhookConfig struct {
	URL        string `json:"url" jsonschema:"title=URL,format=uri"`
	Method     string `json:"method" jsonschema:"title=HTTP 方法,enum=POST,enum=PUT,default=POST"`
	Secret     string `json:"secret,omitempty" jsonschema:"title=签名密钥"`
	Headers    string `json:"headers,omitempty" jsonschema:"title=自定义 Headers (JSON)"`
	RetryCount int    `json:"retry_count" jsonschema:"title=重试次数,minimum=0,maximum=10,default=3"`
	TimeoutSec int    `json:"timeout_sec" jsonschema:"title=超时(秒),minimum=1,maximum=30,default=5"`
}

// SnapshotConfig is the ConfigZero for the snapshot action.
type SnapshotConfig struct {
	Format            string `json:"format" jsonschema:"title=图片格式,enum=jpeg,enum=png,default=jpeg"`
	Quality           int    `json:"quality" jsonschema:"title=图片质量,minimum=1,maximum=100,default=85"`
	DrawROI           string `json:"draw_roi" jsonschema:"title=绘制ROI区域,enum=true,enum=false,default=true"`
	DrawBbox          string `json:"draw_bbox" jsonschema:"title=绘制检测框,enum=true,enum=false,default=true"`
	DrawKeypoints     string `json:"draw_keypoints" jsonschema:"title=绘制关键点,enum=true,enum=false,default=true"`
	DrawLabel         string `json:"draw_label" jsonschema:"title=绘制标签,enum=true,enum=false,default=true"`
	DrawAllDetections string `json:"draw_all_detections" jsonschema:"title=绘制所有目标,enum=true,enum=false,default=false"`
	SaveRaw           string `json:"save_raw" jsonschema:"title=同时保存原图,enum=true,enum=false,default=true"`
}
