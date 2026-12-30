package core

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// GenerateSchema — 从 Go Struct Tag 自动生成 JSON Schema
// Go Struct 是唯一真相源，Schema 由 Struct Tag 自动生成，避免漂移
// 扩展关键字统一使用 raven_* namespace，避免与 JSON Schema Draft 扩展撞名
func GenerateSchema(cfgType any) (json.RawMessage, error) {
	t := reflect.TypeOf(cfgType)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	properties := map[string]any{}
	required := []string{}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		jsonKey := field.Tag.Get("json")
		if jsonKey == "" || jsonKey == "-" {
			continue
		}
		// Handle json:"name,omitempty"
		if idx := strings.Index(jsonKey, ","); idx >= 0 {
			jsonKey = jsonKey[:idx]
		}
		if jsonKey == "" {
			continue
		}

		prop := map[string]any{}

		// 类型映射
		switch field.Type.Kind() {
		case reflect.Int, reflect.Int32, reflect.Int64:
			prop["type"] = "integer"
		case reflect.Float32, reflect.Float64:
			prop["type"] = "number"
		case reflect.Bool:
			prop["type"] = "boolean"
		case reflect.String:
			prop["type"] = "string"
		case reflect.Slice:
			prop["type"] = "array"
			// Infer item type from slice element type
			elemKind := field.Type.Elem().Kind()
			switch elemKind {
			case reflect.String:
				prop["items"] = map[string]any{"type": "string"}
			case reflect.Float32, reflect.Float64:
				prop["items"] = map[string]any{"type": "number"}
			default:
				prop["items"] = map[string]any{"type": "integer"}
			}
		}

		// 标准 JSON Schema 属性
		if v := field.Tag.Get("title"); v != "" {
			prop["title"] = v
		}
		if v := field.Tag.Get("desc"); v != "" {
			prop["description"] = v
		}
		if v := field.Tag.Get("default"); v != "" {
			prop["default"] = parseTagValue(v, prop["type"])
		}
		if v := field.Tag.Get("minimum"); v != "" {
			prop["minimum"] = parseTagFloat(v)
		}
		if v := field.Tag.Get("maximum"); v != "" {
			prop["maximum"] = parseTagFloat(v)
		}
		if v := field.Tag.Get("enum"); v != "" {
			prop["enum"] = parseTagArray(v)
		}
		if v := field.Tag.Get("required"); v == "true" {
			required = append(required, jsonKey)
		}

		// raven-* 语义扩展（统一 namespace，避免与 JSON Schema Draft 扩展撞名）
		if v := field.Tag.Get("raven_ref"); v != "" {
			prop["raven-ref"] = v
		}
		if v := field.Tag.Get("raven_asset_kind"); v != "" {
			prop["raven_asset_kind"] = v
		}
		if v := field.Tag.Get("raven_class_selector"); v == "true" {
			prop["raven_class_selector"] = true
		}
		if v := field.Tag.Get("raven_step"); v != "" {
			prop["raven_step"] = parseTagFloat(v)
		}
		if v := field.Tag.Get("raven_widget"); v != "" {
			prop["raven_widget"] = v
		}
		if v := field.Tag.Get("raven_conditional"); v != "" {
			prop["raven_conditional"] = parseConditional(v)
		}

		properties[jsonKey] = prop
	}

	schema := map[string]any{
		"$schema":    "https://json-schema.org/draft/2020-12/schema",
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}

	b, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("marshal schema: %w", err)
	}
	return json.RawMessage(b), nil
}

// parseTagValue converts a tag string to the appropriate JSON Schema type
func parseTagValue(v string, jsonType any) any {
	switch jsonType {
	case "number":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	case "integer":
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	case "boolean":
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return v
}

// parseTagFloat converts a tag string to float64
func parseTagFloat(v string) float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0
	}
	return f
}

// parseTagArray parses a comma-separated tag value into a slice
func parseTagArray(v string) []any {
	parts := strings.Split(v, ",")
	result := make([]any, len(parts))
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if f, err := strconv.ParseFloat(p, 64); err == nil {
			result[i] = f
		} else if b, err := strconv.ParseBool(p); err == nil {
			result[i] = b
		} else {
			result[i] = p
		}
	}
	return result
}

// parseConditional parses a conditional tag like "draw_depth_pip=true"
func parseConditional(v string) map[string]any {
	parts := strings.SplitN(v, "=", 2)
	cond := map[string]any{
		"field": parts[0],
	}
	if len(parts) == 2 {
		cond["value"] = parts[1]
	}
	return cond
}
