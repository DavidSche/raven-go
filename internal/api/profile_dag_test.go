package api

import (
	"encoding/json"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func rawDAG(t *testing.T, v any) *json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal dag: %v", err)
	}
	raw := json.RawMessage(b)
	return &raw
}

// fan-out DAG：decoder 分发给两个 inferencer（多模型并行分支）。
func fanOutDAG() map[string]any {
	return map[string]any{
		"nodes": []map[string]any{
			{"id": "n0", "stage": "decoder", "enabled": true},
			{"id": "n1", "stage": "inferencer", "enabled": true, "model_key": "model_a", "mode": "roi"},
			{"id": "n2", "stage": "inferencer", "enabled": true, "model_key": "model_b", "mode": "frame"},
		},
		"edges": []map[string]any{
			{"from": "n0", "to": "n1"},
			{"from": "n0", "to": "n2"},
		},
	}
}

func TestBuildProfilePipeline_DAGOnly_DerivesLinear(t *testing.T) {
	got, dup, err := buildProfilePipeline(rawDAG(t, fanOutDAG()), nil)
	if err != nil {
		t.Fatalf("buildProfilePipeline: %v", err)
	}
	if got == nil {
		t.Fatal("expected derived linear pipeline, got nil")
	}
	if len(got.Stages) != 3 {
		t.Fatalf("expected 3 derived stages, got %d: %+v", len(got.Stages), got.Stages)
	}
	// 重复 stage 名（多 inferencer）应被报告
	if len(dup) != 1 || dup[0] != "inferencer" {
		t.Fatalf("expected duplicate stage name [inferencer], got %v", dup)
	}
	// Mode 应经 DAG 派生保留（P3：ToLinearPipeline 保留 Mode）
	var sawMode bool
	for _, s := range got.Stages {
		if s.Name == "inferencer" && s.Mode != "" {
			sawMode = true
		}
	}
	if !sawMode {
		t.Errorf("expected Mode preserved in derived stages, got %+v", got.Stages)
	}
}

func TestBuildProfilePipeline_DAGPlusLinear_OverlaysChannelRef(t *testing.T) {
	linear := &model.PipelineDef{Stages: []model.PipelineStageDef{
		{Name: "decoder", Enabled: true, ChannelRef: "cam1"},
		{Name: "inferencer", Enabled: true, ModelKey: "model_a", Mode: "roi"},
		{Name: "inferencer", Enabled: true, ModelKey: "model_b", Mode: "frame"},
	}}
	got, _, err := buildProfilePipeline(rawDAG(t, fanOutDAG()), linear)
	if err != nil {
		t.Fatalf("buildProfilePipeline: %v", err)
	}
	// DAG 派生为基线，channel_ref 按名覆盖（PipelineNode 无 channel_ref）
	matched := false
	for _, s := range got.Stages {
		if s.Name == "decoder" && s.ChannelRef == "cam1" {
			matched = true
		}
	}
	if !matched {
		t.Errorf("expected decoder.ChannelRef overlaid to cam1, got %+v", got.Stages)
	}
}

func TestBuildProfilePipeline_LinearOnly_PreservesMode(t *testing.T) {
	linear := &model.PipelineDef{Stages: []model.PipelineStageDef{
		{Name: "decoder", Enabled: true, ChannelRef: "cam1"},
		{Name: "inferencer", Enabled: true, ModelKey: "m", Mode: "roi", Params: map[string]any{"conf": 0.5}},
	}}
	got, dup, err := buildProfilePipeline(nil, linear)
	if err != nil {
		t.Fatalf("buildProfilePipeline: %v", err)
	}
	if len(dup) != 0 {
		t.Fatalf("linear-only should have no duplicate warning, got %v", dup)
	}
	if len(got.Stages) != 2 || got.Stages[1].Mode != "roi" {
		t.Fatalf("linear Mode should be preserved, got %+v", got.Stages)
	}
	if got.Stages[0].ChannelRef != "cam1" {
		t.Errorf("channel_ref should be preserved in linear-only path, got %+v", got.Stages[0])
	}
}

func TestBuildProfilePipeline_InvalidJSON_ReturnsError(t *testing.T) {
	bad := json.RawMessage(`{"nodes": [`)
	_, _, err := buildProfilePipeline(&bad, nil)
	if err == nil {
		t.Fatal("expected error for malformed DAG JSON")
	}
}

func TestBuildProfilePipeline_CyclicDAG_ReturnsError(t *testing.T) {
	dag := map[string]any{
		"nodes": []map[string]any{
			{"id": "a", "stage": "decoder", "enabled": true},
			{"id": "b", "stage": "inferencer", "enabled": true},
		},
		"edges": []map[string]any{
			{"from": "a", "to": "b"},
			{"from": "b", "to": "a"},
		},
	}
	_, _, err := buildProfilePipeline(rawDAG(t, dag), nil)
	if err == nil {
		t.Fatal("expected cycle detection error")
	}
}

func TestBuildProfilePipeline_EmptyDAG_FallsBackToLinear(t *testing.T) {
	empty := map[string]any{"nodes": []any{}, "edges": []any{}}
	linear := &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "decoder", Enabled: true, ChannelRef: "cam1"}}}
	got, _, err := buildProfilePipeline(rawDAG(t, empty), linear)
	if err != nil {
		t.Fatalf("buildProfilePipeline: %v", err)
	}
	if got == nil || len(got.Stages) != 1 || got.Stages[0].ChannelRef != "cam1" {
		t.Fatalf("empty DAG should fall back to linear, got %+v", got)
	}
}

func TestBuildProfilePipeline_BothNil_ReturnsNil(t *testing.T) {
	got, _, err := buildProfilePipeline(nil, nil)
	if err != nil {
		t.Fatalf("buildProfilePipeline: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil pipeline, got %+v", got)
	}
}
