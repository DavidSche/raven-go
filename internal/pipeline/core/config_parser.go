package core

import (
	"encoding/json"
	"fmt"
)

// ParseConfig — 泛型参数解析，从 map[string]any 转为强类型 Config
// 替代手动类型断言 params["fps"].(float64)，实现编译期类型安全
func ParseConfig[T any](params map[string]any) (*T, error) {
	b, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("marshal params: %w", err)
	}
	var cfg T
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	return &cfg, nil
}
