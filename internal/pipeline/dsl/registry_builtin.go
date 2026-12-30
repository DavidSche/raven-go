package dsl

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// ─── m18: 统一 Action 定义 ────────────────────────────────────────────────
// 原 DRY 违反：6 个 Action 的工厂逻辑在 legacy r.Register(...) 与
// core.RegisterComponentAction(...) 中各写了一份。现统一为 actionDef 单一来源，
// 由 registerAllActions() 同时注册到 legacy dsl.GlobalRegistry 与
// core.ComponentRegistry，确保两处始终一致。
//
// 注意：legacy 注册当前必须保留（2026-08-03 专项审查确认）——前端 /api/v1/action-types
// 依赖 params 字段（ParamDescriptor[]），而 core.ComponentDescriptor 无 params 元数据，
// 此注册是 params 的唯一来源。删除需先在 core 侧补齐 params 元数据
//（2026-08 已清理：响应中的 params_schema 字段零消费者被移除，无其他替代数据源）。

// actionDef 是单个 Action 的完整定义——legacy 与 core 注册均从此派生。
type actionDef struct {
	typeName     string
	label        string
	description  string
	category     string
	icon         string
	params       []ParamDescriptor // legacy 参数描述（供前端 UI）
	configZero   any               // core ConfigZero（供 JSON Schema 生成）
	requiresData []core.DataKey    // core 数据依赖
	factory      ActionFactory     // 统一工厂（legacy 与 core 共用）
}

// builtinActions 是 6 个内置 Action 的唯一来源（Single Source of Truth）。
var builtinActions = []actionDef{
	{
		typeName:    "alert",
		label:       "发送告警",
		description: "Sends an alert event with configurable type and cooldown",
		category:    "internal",
		icon:        "🔔",
		params: []ParamDescriptor{
			{Key: "event_type", Label: "事件类型", Type: "select", Required: true, Options: []string{"intrusion", "loitering", "count", "crossing", "proximity_threshold", "custom"}},
			{Key: "cooldown", Label: "冷却时间(秒)", Type: "number", Default: 5.0, Min: floatPtr(0), Step: floatPtr(0.5)},
		},
		configZero: AlertConfig{},
		factory: func(params map[string]any) (ActionExecutor, error) {
			eventType := "alert"
			if v, ok := params["event_type"]; ok {
				eventType = toString(v)
			}
			cooldown := 0.0
			if v, ok := params["cooldown"]; ok {
				cooldown = toFloat64(v)
			}
			return &AlertAction{EventType: eventType, Cooldown: cooldown}, nil
		},
	},
	{
		typeName:    "count",
		label:       "计数",
		description: "Counts objects with configurable key, window, and region",
		category:    "internal",
		icon:        "🔢",
		params: []ParamDescriptor{
			{Key: "key", Label: "计数键", Type: "string", Required: true},
			{Key: "window_sec", Label: "窗口(秒)", Type: "number", Default: 0, Min: floatPtr(0)},
			{Key: "region_id", Label: "区域ID", Type: "string"},
		},
		configZero: CountConfig{},
		factory: func(params map[string]any) (ActionExecutor, error) {
			key := ""
			if v, ok := params["key"]; ok {
				key = toString(v)
			}
			windowSec := 0
			if v, ok := params["window_sec"]; ok {
				windowSec = toInt(v)
			}
			regionID := ""
			if v, ok := params["region_id"]; ok {
				regionID = toString(v)
			}
			return &CountAction{Key: key, WindowSec: windowSec, RegionID: regionID}, nil
		},
	},
	{
		typeName:    "filter",
		label:       "过滤",
		description: "Filters objects from downstream processing",
		category:    "internal",
		icon:        "🔍",
		params:      []ParamDescriptor{},
		factory: func(params map[string]any) (ActionExecutor, error) {
			return &FilterAction{}, nil
		},
	},
	{
		typeName:    "tag",
		label:       "标记",
		description: "Tags objects with a key-value pair",
		category:    "internal",
		icon:        "🏷️",
		params: []ParamDescriptor{
			{Key: "key", Label: "标记键", Type: "string", Required: true},
			{Key: "value", Label: "标记值", Type: "string", Required: true},
		},
		configZero: TagConfig{},
		factory: func(params map[string]any) (ActionExecutor, error) {
			key := ""
			if v, ok := params["key"]; ok {
				key = toString(v)
			}
			return &TagAction{Key: key, Value: params["value"]}, nil
		},
	},
	{
		typeName:    "webhook",
		label:       "Webhook 推送",
		description: "Sends a webhook notification to an external service",
		category:    "integration",
		icon:        "🌐",
		params: []ParamDescriptor{
			{Key: "url", Label: "URL", Type: "url", Required: true},
			{Key: "method", Label: "HTTP 方法", Type: "select", Strict: true, Default: "POST", Options: []string{"POST", "PUT"}},
			{Key: "secret", Label: "签名密钥", Type: "secret"},
			{Key: "headers", Label: "自定义 Headers (JSON)", Type: "string"},
			{Key: "retry_count", Label: "重试次数", Type: "number", Default: 3, Min: floatPtr(0), Max: floatPtr(10)},
			{Key: "timeout_sec", Label: "超时(秒)", Type: "number", Default: 5, Min: floatPtr(1), Max: floatPtr(30)},
		},
		configZero: WebhookConfig{},
		factory: func(params map[string]any) (ActionExecutor, error) {
			url := toString(params["url"])
			method := "POST"
			if v, ok := params["method"]; ok && v != nil {
				method = toString(v)
			}
			secret := toString(params["secret"])
			retryCount := 3
			if v, ok := params["retry_count"]; ok {
				retryCount = toInt(v)
			}
			timeoutSec := 5
			if v, ok := params["timeout_sec"]; ok {
				timeoutSec = toInt(v)
			}
			return &WebhookAction{URL: url, Method: method, Secret: secret, RetryCount: retryCount, TimeoutSec: timeoutSec}, nil
		},
	},
	{
		typeName:     "snapshot",
		label:        "截图保存",
		description:  "Captures a snapshot of the current frame with annotations",
		category:     "integration",
		icon:         "📸",
		requiresData: []core.DataKey{core.DataFrame},
		configZero:   SnapshotConfig{},
		params: []ParamDescriptor{
			{Key: "format", Label: "图片格式", Type: "select", Strict: true, Default: "jpeg", Options: []string{"jpeg", "png"}},
			{Key: "quality", Label: "图片质量", Type: "number", Default: 85, Min: floatPtr(1), Max: floatPtr(100)},
			{Key: "draw_roi", Label: "绘制ROI区域", Type: "select", Default: "true", Options: []string{"true", "false"}},
			{Key: "draw_bbox", Label: "绘制检测框", Type: "select", Default: "true", Options: []string{"true", "false"}},
			{Key: "draw_keypoints", Label: "绘制关键点", Type: "select", Default: "true", Options: []string{"true", "false"}},
			{Key: "draw_label", Label: "绘制标签", Type: "select", Default: "true", Options: []string{"true", "false"}},
			{Key: "draw_all_detections", Label: "绘制所有目标", Type: "select", Default: "false", Options: []string{"true", "false"}},
			{Key: "save_raw", Label: "同时保存原图", Type: "select", Default: "true", Options: []string{"true", "false"}},
		},
		factory: func(params map[string]any) (ActionExecutor, error) {
			format := "jpeg"
			if v, ok := params["format"]; ok && v != nil {
				format = toString(v)
			}
			quality := 85
			if v, ok := params["quality"]; ok {
				quality = toInt(v)
			}
			drawROI := parseBoolParam(params, "draw_roi", true)
			drawBbox := parseBoolParam(params, "draw_bbox", true)
			drawKeypoints := parseBoolParam(params, "draw_keypoints", true)
			drawLabel := parseBoolParam(params, "draw_label", true)
			drawAllDetections := parseBoolParam(params, "draw_all_detections", false)
			saveRaw := parseBoolParam(params, "save_raw", true)
			return &SnapshotAction{
				Format:            format,
				Quality:           quality,
				DrawROI:           drawROI,
				DrawBbox:          drawBbox,
				DrawKeypoints:     drawKeypoints,
				DrawLabel:         drawLabel,
				DrawAllDetections: drawAllDetections,
				SaveRaw:           saveRaw,
			}, nil
		},
	},
}

func init() {
	registerAllActions()
}

// registerAllActions 从 builtinActions 单一来源同时注册到 legacy 与 core 注册表，
// 消除 m18 DRY 违反（工厂逻辑不再重复定义）。
func registerAllActions() {
	r := GlobalRegistry()

	for _, def := range builtinActions {
		// ── 注册到 legacy dsl.GlobalRegistry ──
		// M18 遗留：保留（勿删）。前端 /api/v1/action-types 依赖 params 字段，
		// 其唯一来源即此处 d.Params；core.ComponentDescriptor 无 params 元数据。
		r.Register(&ActionDescriptor{
			Type:     def.typeName,
			Label:    def.label,
			Category: def.category,
			Icon:     def.icon,
			Params:   def.params,
			Factory:  def.factory,
		})

		// ── 注册到 core.ComponentRegistry ──
		desc := core.ComponentDescriptor{
			Kind:          core.ComponentAction,
			Name:          def.typeName,
			Version:       "1.0.0",
			SchemaVersion: 1,
			Label:         def.label,
			Description:   def.description,
			Category:      def.category,
			Icon:          def.icon,
			ConfigZero:    def.configZero,
			RequiresData:  def.requiresData,
			Action:        &core.ActionExt{},
		}
		// 统一工厂：包装 legacy ActionFactory 为 core.ActionFactory（返回 any 而非 ActionExecutor）
		coreFactory := func(params map[string]any) (any, error) {
			if err := validateActionParams(def.params, params); err != nil {
				return nil, err
			}
			return def.factory(params)
		}
		core.RegisterComponentAction(desc, coreFactory)
	}
}

func parseBoolParam(params map[string]any, key string, defaultVal bool) bool {
	v, ok := params[key]
	if !ok || v == nil {
		return defaultVal
	}
	switch s := toString(v); s {
	case "true", "1", "yes":
		return true
	case "false", "0", "no":
		return false
	default:
		return defaultVal
	}
}
