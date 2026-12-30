package events

import "time"

func init() {
	r := GlobalSubscriberRegistry()

	r.Register(&SubscriberTypeDescriptor{
		Type:        "websocket",
		Label:       "WebSocket 推送",
		Category:    "realtime",
		Icon:        "🔌",
		Description: "通过 WebSocket 实时推送事件到前端",
		Params: []SubscriberParamDescriptor{
			{Key: "min_priority", Label: "最低优先级", Type: "select", Strict: true, Default: "normal", Options: []string{"low", "normal", "high", "critical"}},
		},
		Factory: func(id string, name string, config map[string]any, eventTypes []string, channels []string) EventSubscriber {
			minPriority := PriorityNormal
			if v, ok := config["min_priority"]; ok {
				if s, ok := v.(string); ok {
					minPriority = parsePriority(s)
				}
			}
			return NewWebSocketSubscriber(WebSocketConfig{
				MinPriority: minPriority,
			})
		},
	})

	r.Register(&SubscriberTypeDescriptor{
		Type:        "webhook",
		Label:       "Webhook 推送",
		Category:    "integration",
		Icon:        "🌐",
		Description: "将事件通过 HTTP Webhook 推送到外部系统",
		Params: []SubscriberParamDescriptor{
			{Key: "url", Label: "URL", Type: "url", Required: true},
			{Key: "method", Label: "HTTP 方法", Type: "select", Strict: true, Default: "POST", Options: []string{"POST", "PUT"}},
			{Key: "secret", Label: "签名密钥", Type: "secret"},
			{Key: "retry_count", Label: "重试次数", Type: "number", Default: 3, Min: floatPtr(0), Max: floatPtr(10)},
			{Key: "timeout_sec", Label: "超时(秒)", Type: "number", Default: 5, Min: floatPtr(1), Max: floatPtr(30)},
		},
		Factory: func(id string, name string, config map[string]any, eventTypes []string, channels []string) EventSubscriber {
			url, _ := config["url"].(string)
			method := "POST"
			if v, ok := config["method"].(string); ok && v != "" {
				method = v
			}
			secret, _ := config["secret"].(string)
			retryCount := 3
			if v, ok := config["retry_count"]; ok {
				if f, ok := v.(float64); ok {
					retryCount = int(f)
				}
			}
			timeoutSec := 5
			if v, ok := config["timeout_sec"]; ok {
				if f, ok := v.(float64); ok {
					timeoutSec = int(f)
				}
			}
			return NewWebhookSubscriber(WebhookConfig{
				URL:        url,
				Secret:     secret,
				Method:     method,
				Timeout:    time.Duration(timeoutSec) * time.Second,
				RetryCount: retryCount,
			})
		},
	})

	r.Register(&SubscriberTypeDescriptor{
		Type:        "snapshot",
		Label:       "截图保存",
		Category:    "storage",
		Icon:        "📸",
		Description: "将检测事件保存为 JSON 记录文件",
		Params: []SubscriberParamDescriptor{
			{Key: "save_path", Label: "保存路径", Type: "string", Default: "./snapshots"},
			{Key: "format", Label: "图片格式", Type: "select", Strict: true, Default: "jpeg", Options: []string{"jpeg", "png"}},
			{Key: "quality", Label: "图片质量", Type: "number", Default: 85, Min: floatPtr(1), Max: floatPtr(100)},
		},
		Factory: func(id string, name string, config map[string]any, eventTypes []string, channels []string) EventSubscriber {
			savePath := "./snapshots"
			if v, ok := config["save_path"].(string); ok && v != "" {
				savePath = v
			}
			format := "jpeg"
			if v, ok := config["format"].(string); ok && v != "" {
				format = v
			}
			quality := 85
			if v, ok := config["quality"]; ok {
				if f, ok := v.(float64); ok {
					quality = int(f)
				}
			}
			return NewSnapshotSubscriber(SnapshotConfig{
				SavePath: savePath,
				Format:   format,
				Quality:  quality,
			})
		},
	})
}

// parsePriority converts a priority string to EventPriority.
func parsePriority(s string) EventPriority {
	return ParsePriority(s)
}

func floatPtr(value float64) *float64 {
	return &value
}
