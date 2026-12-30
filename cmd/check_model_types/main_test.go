package main

import (
	"testing"

	// 与 main.go 相同的 side-effect import，触发模型类型注册
	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models"
)

// TestModelTypeList_NotEmpty 验证 ModelTypeList 返回至少一个注册的模型类型。
func TestModelTypeList_NotEmpty(t *testing.T) {
	types := inference.ModelTypeList()
	if len(types) == 0 {
		t.Fatal("ModelTypeList() returned empty, expected at least one registered model type")
	}

	// 检查基本字段完整性
	for _, mt := range types {
		if mt.Value == "" {
			t.Error("found ModelTypeEntry with empty Value")
		}
		if mt.Label == "" {
			t.Errorf("ModelTypeEntry %q has empty Label", mt.Value)
		}
		if mt.Task == "" {
			t.Errorf("ModelTypeEntry %q has empty Task", mt.Value)
		}
	}

	// 验证包含已知模型类型
	knownTypes := []string{"yolo26", "dfine", "dfine-seg", "rf-detr", "yolo26-pose"}
	found := make(map[string]bool)
	for _, mt := range types {
		found[mt.Value] = true
	}
	for _, kt := range knownTypes {
		if !found[kt] {
			t.Errorf("expected known model type %q not found in ModelTypeList", kt)
		}
	}
}

// TestInferTaskFromType_CommonInputs 验证常见模型类型的任务推断。
func TestInferTaskFromType_CommonInputs(t *testing.T) {
	tests := []struct {
		modelType string
		wantTask  string
	}{
		{"dfine", "detect"},
		{"d-fine", "detect"},
		{"dfine-seg", "segmentation"},
		{"d-fine-seg", "segmentation"},
		{"yolo26", "detect"},
		{"rf-detr", "detect"},
		{"yolo26-pose", "pose"},
		{"unknown", "detect"}, // 默认 fallback
		{"yolo26-seg", "segmentation"},
	}
	for _, tc := range tests {
		t.Run(tc.modelType, func(t *testing.T) {
			got := inference.InferTaskFromType(tc.modelType)
			if got != tc.wantTask {
				t.Errorf("InferTaskFromType(%q) = %q, want %q", tc.modelType, got, tc.wantTask)
			}
		})
	}
}
