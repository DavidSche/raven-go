package scenario

import (
	"testing"
)

// TestPipelineDAGValidate 验证 Manifest v2.0 PipelineDAG 的校验逻辑，
// 重点验证 Kahn 算法环检测（与前端 dag-utils.ts detectCycle 保持一致）。
func TestPipelineDAGValidate(t *testing.T) {
	tests := []struct {
		name    string
		dag     PipelineDAG
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid linear DAG (A→B→C)",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
					{ID: "b", Stage: "inferencer", Enabled: true},
					{ID: "c", Stage: "tracker", Enabled: true},
				},
				Edges: []PipelineEdge{
					{From: "a", To: "b"},
					{From: "b", To: "c"},
				},
			},
			wantErr: false,
		},
		{
			name: "valid parallel DAG (A→{B,C}→D)",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
					{ID: "b", Stage: "pose", Enabled: true},
					{ID: "c", Stage: "segmentation", Enabled: true},
					{ID: "d", Stage: "overlay", Enabled: true},
				},
				Edges: []PipelineEdge{
					{From: "a", To: "b"},
					{From: "a", To: "c"},
					{From: "b", To: "d"},
					{From: "c", To: "d"},
				},
			},
			wantErr: false,
		},
		{
			name: "cycle detected (A→B→C→A)",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
					{ID: "b", Stage: "inferencer", Enabled: true},
					{ID: "c", Stage: "tracker", Enabled: true},
				},
				Edges: []PipelineEdge{
					{From: "a", To: "b"},
					{From: "b", To: "c"},
					{From: "c", To: "a"}, // 形成环
				},
			},
			wantErr: true,
			errMsg:  "cycle detected",
		},
		{
			name: "self-loop rejected",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
				},
				Edges: []PipelineEdge{
					{From: "a", To: "a"}, // 自环
				},
			},
			wantErr: true,
			errMsg:  "self-loop",
		},
		{
			name: "duplicate node id rejected",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
					{ID: "a", Stage: "inferencer", Enabled: true},
				},
			},
			wantErr: true,
			errMsg:  "duplicate node id",
		},
		{
			name: "edge to unknown node rejected",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
				},
				Edges: []PipelineEdge{
					{From: "a", To: "nonexistent"},
				},
			},
			wantErr: true,
			errMsg:  "unknown node",
		},
		{
			name: "empty nodes rejected",
			dag: PipelineDAG{
				Nodes: []PipelineNode{},
			},
			wantErr: true,
			errMsg:  "at least one node",
		},
		{
			name: "node missing stage rejected",
			dag: PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "", Enabled: true},
				},
			},
			wantErr: true,
			errMsg:  "stage is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.dag.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.errMsg)
				}
				if !contains(err.Error(), tt.errMsg) {
					t.Errorf("error = %q, want substring %q", err.Error(), tt.errMsg)
				}
				t.Logf("✓ correctly rejected: %v", err)
			} else {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				t.Logf("✓ valid DAG accepted (%d nodes, %d edges)", len(tt.dag.Nodes), len(tt.dag.Edges))
			}
		})
	}
}

// contains 简单子串检查（避免引入 strings 包仅为测试用）
func contains(s, substr string) bool {
	if len(substr) == 0 {
		return true
	}
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// TestManifestV2Validate 验证 ManifestV2 顶层校验
func TestManifestV2Validate(t *testing.T) {
	t.Run("valid manifest with DAG", func(t *testing.T) {
		m := &ManifestV2{
			SchemaVersion:    "2.0",
			PkgID:            "test_pkg",
			Version:          "1.0.0",
			Name:             "Test Package",
			RequiredChannels: []ChannelContract{{Key: "cam1"}},
			RequiredSpatialAssets: []SpatialAssetContract{
				{Key: "roi1", Type: "polygon", Name: "Main ROI"},
			},
			PipelineDAG: &PipelineDAG{
				Nodes: []PipelineNode{
					{ID: "a", Stage: "decoder", Enabled: true},
				},
			},
		}
		if err := m.Validate(); err != nil {
			t.Fatalf("expected valid manifest, got error: %v", err)
		}
		t.Log("✓ valid ManifestV2 with DAG accepted")
	})

	t.Run("wrong schema version rejected", func(t *testing.T) {
		m := &ManifestV2{SchemaVersion: "1.0"}
		err := m.Validate()
		if err == nil || !contains(err.Error(), "schema_version") {
			t.Fatalf("expected schema_version error, got: %v", err)
		}
		t.Logf("✓ correctly rejected: %v", err)
	})

	t.Run("neither pipeline nor dag rejected", func(t *testing.T) {
		m := &ManifestV2{
			SchemaVersion:         "2.0",
			PkgID:                 "test",
			Version:               "1.0.0",
			Name:                  "Test",
			RequiredChannels:      []ChannelContract{{Key: "cam1"}},
			RequiredSpatialAssets: []SpatialAssetContract{{Key: "roi1", Type: "polygon", Name: "ROI"}},
		}
		err := m.Validate()
		if err == nil || !contains(err.Error(), "either pipeline or pipeline_dag") {
			t.Fatalf("expected pipeline/dag requirement error, got: %v", err)
		}
		t.Logf("✓ correctly rejected: %v", err)
	})

	t.Run("HasDAG and HasUI helpers", func(t *testing.T) {
		m := &ManifestV2{
			PipelineDAG: &PipelineDAG{Nodes: []PipelineNode{{ID: "a", Stage: "x"}}},
			UI:          &UIDeclaration{Panel: "fire-detection"},
		}
		if !m.HasDAG() {
			t.Error("HasDAG() = false, want true")
		}
		if !m.HasUI() {
			t.Error("HasUI() = false, want true")
		}
		if !m.HasIntegrations() {
			// 无 integrations，应返回 false
		} else {
			t.Error("HasIntegrations() = true, want false")
		}
		t.Log("✓ HasDAG/HasUI/HasIntegrations helpers work correctly")
	})
}
