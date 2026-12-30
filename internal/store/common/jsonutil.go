package common

import "encoding/json"

// ============================================================
// P3-1: JSON 基础工具函数
//
// 提供安全的 JSON 序列化/反序列化基础函数。
// 所有存储层 JSON 反序列化必须使用 MustUnmarshal，
// 不再使用忽略 error 的 json.Unmarshal 调用。
// ============================================================

// MustMarshal 将 v 序列化为 JSON 字符串，失败时返回默认值。
func MustMarshal(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// MustUnmarshal 将 JSON 字符串反序列化到 v，返回解析错误。
// 调用方可选择检查返回的 error 以记录或处理解析失败。
func MustUnmarshal(s string, v any) error {
	if s == "" || s == "[]" || s == "{}" {
		return nil
	}
	return json.Unmarshal([]byte(s), v)
}

// MustMarshalPipeline 序列化 PipelineDef 为 JSON（可能为 nil）
func MustMarshalPipeline(p any) string {
	if p == nil {
		return ""
	}
	data, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(data)
}
