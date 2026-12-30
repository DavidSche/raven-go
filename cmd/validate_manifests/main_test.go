package main

import (
	"sort"
	"testing"
)

// TestExtractRefs_NoPlaceholders 验证无占位符时返回空集合。
func TestExtractRefs_NoPlaceholders(t *testing.T) {
	data := []byte(`{"name": "test", "version": "1.0"}`)
	refs := extractRefs(data)
	if len(refs) != 0 {
		t.Errorf("expected no refs, got %v", refs)
	}
}

// TestExtractRefs_SimplePlaceholder 验证提取简单占位符。
func TestExtractRefs_SimplePlaceholder(t *testing.T) {
	data := []byte(`{"name": "${channel.main}"}`)
	refs := extractRefs(data)
	if len(refs) != 1 {
		t.Fatalf("expected 1 ref, got %d: %v", len(refs), refs)
	}
	if !refs["channel.main"] {
		t.Error("expected ref 'channel.main' to be found")
	}
}

// TestExtractRefs_MultiplePlaceholders 验证提取多个占位符。
func TestExtractRefs_MultiplePlaceholders(t *testing.T) {
	data := []byte(`{
		"source": "${channel.cam1}",
		"model": "${model.detector}",
		"label": "static_label",
		"refs": ["${asset.zoneA}", "${asset.zoneB}"]
	}`)
	refs := extractRefs(data)
	expected := []string{"channel.cam1", "model.detector", "asset.zoneA", "asset.zoneB"}
	if len(refs) != len(expected) {
		t.Fatalf("expected %d refs, got %d: %v", len(expected), len(refs), refs)
	}
	for _, exp := range expected {
		if !refs[exp] {
			t.Errorf("expected ref %q not found", exp)
		}
	}
}

// TestExtractRefs_DotNamespace 验证点号命名空间占位符（非合约引用）。
func TestExtractRefs_DotNamespace(t *testing.T) {
	data := []byte(`{"param": "${app.version}", "dep": "${pipeline.default}"}`)
	refs := extractRefs(data)
	// 两个都应该被提取出来，即使它们实际上是命名空间引用
	if len(refs) != 2 {
		t.Fatalf("expected 2 refs, got %d: %v", len(refs), refs)
	}
	if !refs["app.version"] {
		t.Error("expected ref 'app.version' to be found")
	}
	if !refs["pipeline.default"] {
		t.Error("expected ref 'pipeline.default' to be found")
	}
}

// TestExtractRefs_Deduplication 验证重复占位符去重。
func TestExtractRefs_Deduplication(t *testing.T) {
	data := []byte(`{
		"source": "${channel.main}",
		"alt": "${channel.main}"
	}`)
	refs := extractRefs(data)
	if len(refs) != 1 {
		t.Errorf("expected 1 unique ref (deduplicated), got %d", len(refs))
	}
}

// TestExtractRefs_JSONNested 验证嵌套 JSON 结构中的占位符提取。
func TestExtractRefs_JSONNested(t *testing.T) {
	data := []byte(`{
		"channels": [
			{"key": "primary", "source": "${channel.primary}"},
			{"key": "secondary", "source": "${channel.secondary}"}
		],
		"models": {
			"detector": "${model.yolo}",
			"segmenter": "${model.sam}"
		}
	}`)
	refs := extractRefs(data)
	expected := []string{"channel.primary", "channel.secondary", "model.yolo", "model.sam"}
	got := make([]string, 0, len(refs))
	for r := range refs {
		got = append(got, r)
	}
	sort.Strings(got)
	sort.Strings(expected)
	if len(got) != len(expected) {
		t.Fatalf("got refs %v, want %v", got, expected)
	}
	for i := range got {
		if got[i] != expected[i] {
			t.Errorf("ref[%d] = %q, want %q", i, got[i], expected[i])
		}
	}
}

// TestExtractRefs_EdgeCases 验证边界情况：空字符串、无匹配、嵌套花括号。
func TestExtractRefs_EdgeCases(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want int
	}{
		{"empty", []byte{}, 0},
		{"no dollars", []byte(`{"a": "b"}`), 0},
		{"incomplete", []byte(`"${channel"`), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			refs := extractRefs(tc.data)
			if len(refs) != tc.want {
				t.Errorf("extractRefs returned %d refs, want %d", len(refs), tc.want)
			}
		})
	}
}
