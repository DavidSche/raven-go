package scenario

import (
	"encoding/json"
	"fmt"
	"strings"
)

// PlaceholderBindings 占位符绑定表
type PlaceholderBindings struct {
	Channels      map[string]string // key → channelID
	SpatialAssets map[string]string // key → spatialAssetID
	Models        map[string]string // key → modelRecordID
}

// NewPlaceholderBindings 创建绑定表
func NewPlaceholderBindings() *PlaceholderBindings {
	return &PlaceholderBindings{
		Channels:      make(map[string]string),
		SpatialAssets: make(map[string]string),
		Models:        make(map[string]string),
	}
}

// ResolveManifestPlaceholders 替换 manifest 中的占位符，返回替换后的 JSON
func ResolveManifestPlaceholders(manifestJSON json.RawMessage, bindings *PlaceholderBindings) (json.RawMessage, error) {
	var data any
	if err := json.Unmarshal(manifestJSON, &data); err != nil {
		return nil, fmt.Errorf("unmarshal manifest: %w", err)
	}

	resolved, err := resolvePlaceholders(data, bindings)
	if err != nil {
		return nil, err
	}

	result, err := json.Marshal(resolved)
	if err != nil {
		return nil, fmt.Errorf("marshal resolved manifest: %w", err)
	}
	return json.RawMessage(result), nil
}

// resolvePlaceholders 递归替换 JSON 结构中的占位符
func resolvePlaceholders(data any, bindings *PlaceholderBindings) (any, error) {
	switch v := data.(type) {
	case string:
		return resolveString(v, bindings), nil
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, val := range v {
			resolved, err := resolvePlaceholders(val, bindings)
			if err != nil {
				return nil, fmt.Errorf("key %s: %w", key, err)
			}
			result[key] = resolved
		}
		return result, nil
	case []any:
		result := make([]any, len(v))
		for i, val := range v {
			resolved, err := resolvePlaceholders(val, bindings)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			result[i] = resolved
		}
		return result, nil
	default:
		return data, nil
	}
}

// resolveString 替换字符串中的 ${KEY} 占位符
func resolveString(s string, bindings *PlaceholderBindings) string {
	for key, value := range bindings.Channels {
		s = strings.ReplaceAll(s, "${"+key+"}", value)
	}
	for key, value := range bindings.SpatialAssets {
		s = strings.ReplaceAll(s, "${"+key+"}", value)
	}
	for key, value := range bindings.Models {
		s = strings.ReplaceAll(s, "${"+key+"}", value)
	}
	return s
}
