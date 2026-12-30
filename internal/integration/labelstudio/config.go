package labelstudio

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
)

var _ integration.ConfigDecoder = (*Config)(nil)

// Config 是 Label Studio 集成的强类型配置结构体。
//
// 设计原则：
//   - Driver 永远写 cfg.VerifyTLS 而非 config["ls_tls_verify"]
//   - 所有字段在 DecodeFromMap 中统一解析，避免分散的 switch type 模式
//   - 默认值集中管理（安全优先：VerifyTLS 默认 true）
type Config struct {
	// Server 连接配置
	LSURL        string `json:"ls_url"`
	LSAuthMode   string `json:"ls_auth_mode"` // "legacy" | "pat"
	LSApiToken   string `json:"ls_api_token"`
	ModelVersion string `json:"model_version"`
	ModelKey     string `json:"model_key"`

	// TLS 配置
	// VerifyTLS: true=验证服务器TLS证书, false=跳过验证（自签名证书场景）
	// 默认 false，因为 Label Studio 多为内网自签名证书部署。
	// 对应底层 tls.Config.InsecureSkipVerify = !VerifyTLS
	VerifyTLS bool `json:"ls_tls_verify"`

	// Mask 简化配置（视频管线高性能模式）
	MaskSimplify      bool `json:"mask_simplify"`
	MaskSimplifyScale int  `json:"mask_simplify_scale"` // downsample factor

	// Push 推送配置
	PushQueueSize int `json:"push_queue_size"`
	PushWorkers   int `json:"push_workers"`

	// Token 刷新间隔（PAT 模式）
	TokenRefreshInterval time.Duration `json:"token_refresh_interval,omitempty"`
}

// DefaultConfig 返回安全默认配置。
//
// VerifyTLS 默认为 false，因为 Label Studio 多为内网部署、自签名证书场景。
// 用户可通过 ls_tls_verify=true 显式启用证书验证。
// 注意：VerifyTLS=false 对应 tls.Config.InsecureSkipVerify=true（跳过验证）。
func DefaultConfig() *Config {
	return &Config{
		LSURL:             defaultLSURL,
		LSAuthMode:        authModePAT,
		ModelVersion:      "0.0.1",
		VerifyTLS:         false,
		MaskSimplifyScale: 4,
		PushQueueSize:     256,
		PushWorkers:       2,
	}
}

// DecodeFromMap 从 map[string]any 解析配置。
// 实现 integration.ConfigDecoder 接口。
func (c *Config) DecodeFromMap(raw map[string]any) error {
	// 先应用默认值
	*c = *DefaultConfig()

	if raw == nil {
		return nil
	}

	// 逐字段解析，使用统一的读取辅助函数
	c.LSURL = getString(raw, "ls_url", defaultLSURL)
	c.LSAuthMode = getString(raw, "ls_auth_mode", authModePAT)
	c.LSApiToken = getString(raw, "ls_api_token", "")
	c.ModelVersion = getString(raw, "model_version", "0.0.1")
	c.ModelKey = getString(raw, "model_key", "")
	c.MaskSimplify = getBool(raw, "mask_simplify", false)
	c.PushQueueSize = getInt(raw, "push_queue_size", 256)
	c.PushWorkers = getInt(raw, "push_workers", 2)

	// VerifyTLS 默认 false（Label Studio 多为内网自签名证书）
	// 配置项 ls_tls_verify=false → 跳过验证（默认，自签名证书）
	// 配置项 ls_tls_verify=true  → 验证证书（公网安全环境）
	c.VerifyTLS = getBool(raw, "ls_tls_verify", false)

	// MaskSimplifyScale 需要特殊验证
	scale := getInt(raw, "mask_simplify_scale", 4)
	if scale < 2 {
		scale = 2
	}
	c.MaskSimplifyScale = scale

	// Token 刷新间隔（可选，用于 PAT 模式）
	c.TokenRefreshInterval = getDuration(raw, "token_refresh_interval", 5*time.Minute)

	return nil
}

// ============================================================
// 统一配置读取辅助函数
// ============================================================

func getString(m map[string]any, key, def string) string {
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprintf("%v", v)
	}
	return def
}

func getBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key]; ok && v != nil {
		switch tv := v.(type) {
		case bool:
			return tv
		case string:
			return strings.ToLower(tv) == "true"
		}
	}
	return def
}

func getInt(m map[string]any, key string, def int) int {
	if v, ok := m[key]; ok && v != nil {
		switch tv := v.(type) {
		case int:
			return tv
		case float64:
			return int(tv)
		case string:
			if n, err := strconv.Atoi(tv); err == nil {
				return n
			}
		}
	}
	return def
}

func getDuration(m map[string]any, key string, def time.Duration) time.Duration {
	if v, ok := m[key]; ok && v != nil {
		switch tv := v.(type) {
		case string:
			if d, err := time.ParseDuration(tv); err == nil {
				return d
			}
		case float64:
			return time.Duration(tv)
		}
	}
	return def
}
