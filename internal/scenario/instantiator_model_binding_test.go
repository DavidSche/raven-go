// 本文件覆盖 instantiator 的 model_bindings 覆盖语义：
//  1. manifest 默认 model_id 未注册 + 用户通过 model_bindings 绑定已注册模型 → 实例化成功
//  2. 绑定值经占位符替换进入 pipeline stage 的 model_key
//  3. 无绑定且默认 model_id 未注册 → 明确报错（引导注册或绑定）
//  4. 默认 model_id 已注册且无绑定 → 回退默认值
package scenario

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试辅助：instantiator 最小 mock store ───────────────────────────────
//
// 嵌入 nil store.Store 接口，仅覆盖 v1 实例化链路用到的 5 个方法，
// 其余方法调用会 panic（测试不应触达）。与 videoForwardMockStore 风格一致。

type instantiateMockStore struct {
	store.Store // 嵌入接口：未覆盖方法走 nil 嵌入（panic）
	models      map[string]*model.ModelRecord
}

// GetScenePackage 返回固定 v1 manifest：默认 model_id = yolo26m-athlete，
// pipeline stage 以 ${primary_model} 占位符引用模型（用于断言绑定值替换）。
func (m *instantiateMockStore) GetScenePackage(_ context.Context, id string) (*model.ScenePackageRecord, error) {
	manifest := map[string]any{
		"schema_version": "1.0",
		"pkg_id":         "com.raven.test.speed",
		"version":        "1.0.0",
		"name":           "speed-test",
		"required_models": []map[string]any{
			{"key": "primary_model", "model_id": "yolo26m-athlete", "task": "detect"},
		},
		"pipeline": map[string]any{
			"stages": []map[string]any{
				{"name": "inferencer", "enabled": true, "model_key": "${primary_model}"},
			},
		},
	}
	data, _ := json.Marshal(manifest)
	return &model.ScenePackageRecord{ID: id, PkgID: "com.raven.test.speed", Manifest: data}, nil
}

func (m *instantiateMockStore) GetModel(_ context.Context, key string) (*model.ModelRecord, error) {
	if m.models == nil {
		return nil, nil
	}
	return m.models[key], nil
}

func (m *instantiateMockStore) CreateScenario(_ context.Context, _ *model.Scenario) error { return nil }

func (m *instantiateMockStore) SaveRule(_ context.Context, _ *model.RuleDef) error { return nil }

func (m *instantiateMockStore) AssociateRuleWithScenario(_ context.Context, _, _ string) error {
	return nil
}

func TestInstantiate_ModelBindingOverride(t *testing.T) {
	// manifest 默认 model_id = yolo26m-athlete（未注册），用户绑定 yolo26m（已注册）
	mock := &instantiateMockStore{
		models: map[string]*model.ModelRecord{
			"yolo26m": {ID: "yolo26m"},
		},
	}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ModelBindings: map[string]string{"primary_model": "yolo26m"},
	})
	if err != nil {
		t.Fatalf("instantiate with model_bindings override should succeed, got: %v", err)
	}
	if sc.DefaultPipeline == nil || len(sc.DefaultPipeline.Stages) == 0 {
		t.Fatal("expected derived pipeline with stages")
	}
	// 占位符 ${primary_model} 必须替换为用户绑定的模型 ID
	if got := sc.DefaultPipeline.Stages[0].ModelKey; got != "yolo26m" {
		t.Fatalf("placeholder replacement: model_key = %q, want %q", got, "yolo26m")
	}
}

func TestInstantiate_ModelBindingMissingFails(t *testing.T) {
	// 无绑定 + manifest 默认 model_id 未注册 → 明确报错
	mock := &instantiateMockStore{models: map[string]*model.ModelRecord{}}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{})
	if err == nil {
		t.Fatal("expected error when manifest model is not registered and no binding provided")
	}
	if !strings.Contains(err.Error(), "yolo26m-athlete") {
		t.Fatalf("error should mention missing model %q, got: %v", "yolo26m-athlete", err)
	}
}

func TestInstantiate_ModelBindingFallbackToManifest(t *testing.T) {
	// 无绑定但 manifest 默认 model_id 已注册 → 回退默认值
	mock := &instantiateMockStore{
		models: map[string]*model.ModelRecord{
			"yolo26m-athlete": {ID: "yolo26m-athlete"},
		},
	}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{})
	if err != nil {
		t.Fatalf("instantiate with registered default model should succeed, got: %v", err)
	}
	if got := sc.DefaultPipeline.Stages[0].ModelKey; got != "yolo26m-athlete" {
		t.Fatalf("model_key = %q, want fallback %q", got, "yolo26m-athlete")
	}
}

func TestResolveModelID(t *testing.T) {
	cases := []struct {
		name     string
		contract ModelContract
		bindings map[string]string
		want     string
	}{
		{"binding override wins", ModelContract{Key: "m1", ModelID: "default"}, map[string]string{"m1": "bound"}, "bound"},
		{"empty binding falls back", ModelContract{Key: "m1", ModelID: "default"}, map[string]string{"m1": ""}, "default"},
		{"no binding falls back", ModelContract{Key: "m1", ModelID: "default"}, nil, "default"},
		{"binding for other key ignored", ModelContract{Key: "m1", ModelID: "default"}, map[string]string{"m2": "other"}, "default"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveModelID(c.contract, c.bindings); got != c.want {
				t.Fatalf("resolveModelID = %q, want %q", got, c.want)
			}
		})
	}
}
