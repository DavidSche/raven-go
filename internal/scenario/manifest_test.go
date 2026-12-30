package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestManifestJSONValidation 校验 scene_packages/ 下所有 manifest.json 的结构正确性
func TestManifestJSONValidation(t *testing.T) {
	packagesDir := filepath.Join("..", "..", "scene_packages")
	entries, err := os.ReadDir(packagesDir)
	if err != nil {
		t.Skipf("scene_packages directory not found: %v", err)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifestPath := filepath.Join(packagesDir, entry.Name(), "manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Errorf("failed to read %s: %v", manifestPath, err)
			continue
		}

		t.Run(entry.Name(), func(t *testing.T) {
			validateManifestData(t, data)
		})
	}
}

func validateManifestData(t *testing.T, data []byte) {
	// 1. 解析为 raw map 检查必需字段
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	// 必需字段
	requiredFields := []string{"schema_version", "pkg_id", "version", "name"}
	for _, field := range requiredFields {
		if _, ok := raw[field]; !ok {
			t.Errorf("missing required field: %s", field)
		}
	}

	// 2. schema_version 必须是 1.0 或 2.0
	sv, _ := raw["schema_version"].(string)
	if sv != "1.0" && sv != "2.0" {
		t.Errorf("unsupported schema_version: %s (expected 1.0 or 2.0)", sv)
	}

	// 3. 解析为 Manifest 结构体（v1 基础字段在两版本间共享）
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("manifest structure invalid: %v", err)
	}

	// 4. required_channels 至少 1 个，且有 is_primary=true
	if len(manifest.RequiredChannels) == 0 {
		t.Error("required_channels must have at least 1 entry")
	}
	hasPrimary := false
	channelKeys := make(map[string]bool)
	for _, ch := range manifest.RequiredChannels {
		if ch.Key == "" {
			t.Error("required_channels entry missing key")
		}
		if channelKeys[ch.Key] {
			t.Errorf("duplicate channel key: %s", ch.Key)
		}
		channelKeys[ch.Key] = true
		if ch.IsPrimary {
			hasPrimary = true
		}
	}
	if len(manifest.RequiredChannels) > 0 && !hasPrimary {
		t.Error("required_channels must have at least one channel with is_primary=true")
	}

	// 5. required_models 至少 1 个
	if len(manifest.RequiredModels) == 0 {
		t.Error("required_models must have at least 1 entry")
	}
	modelKeys := make(map[string]bool)
	for _, m := range manifest.RequiredModels {
		if m.Key == "" {
			t.Error("required_models entry missing key")
		}
		if m.ModelID == "" {
			t.Errorf("required_models entry '%s' missing model_id", m.Key)
		}
		if modelKeys[m.Key] {
			t.Errorf("duplicate model key: %s", m.Key)
		}
		modelKeys[m.Key] = true
	}

	// 6-7. pipeline 校验按版本区分
	if sv == "2.0" {
		// v2.0: 使用 PipelineDAG，校验 DAG 结构
		var mv2 ManifestV2
		if err := json.Unmarshal(data, &mv2); err != nil {
			t.Fatalf("manifest_v2 structure invalid: %v", err)
		}
		if mv2.PipelineDAG == nil && mv2.Pipeline == nil {
			t.Error("v2.0 manifest must have either pipeline or pipeline_dag")
		}
		if mv2.PipelineDAG != nil {
			if err := mv2.PipelineDAG.Validate(); err != nil {
				t.Errorf("pipeline_dag invalid: %v", err)
			}
			// inferencer 节点必须声明 model_key 引用已定义的模型
			for _, node := range mv2.PipelineDAG.Nodes {
				if node.Stage != "inferencer" {
					continue
				}
				if node.ModelKey == "" {
					t.Errorf("dag node %s: inferencer missing model_key", node.ID)
				}
			}
		}
	} else {
		// v1.0: pipeline 必须有 stages，且每个 stage 必须有 name
		if manifest.Pipeline == nil || len(manifest.Pipeline.Stages) == 0 {
			t.Error("pipeline.stages must have at least 1 entry")
		}
		stageNames := make(map[string]bool)
		for _, stage := range manifest.Pipeline.Stages {
			if stage.Name == "" {
				t.Error("pipeline stage missing name")
			}
			if stageNames[stage.Name] {
				t.Errorf("duplicate stage name: %s", stage.Name)
			}
			stageNames[stage.Name] = true
		}
	}

	// 8. spatial asset type 校验
	validAssetTypes := map[string]bool{"polygon": true, "line": true, "shield": true}
	spatialKeys := make(map[string]bool)
	for _, sa := range manifest.RequiredSpatialAssets {
		if sa.Key == "" {
			t.Error("required_spatial_assets entry missing key")
		}
		if spatialKeys[sa.Key] {
			t.Errorf("duplicate spatial asset key: %s", sa.Key)
		}
		spatialKeys[sa.Key] = true
		if !validAssetTypes[sa.Type] {
			t.Errorf("invalid spatial asset type: %s (must be polygon/line/shield)", sa.Type)
		}
	}

	// 9. 占位符引用校验
	allContractKeys := make(map[string]bool)
	for k := range channelKeys {
		allContractKeys[k] = true
	}
	for k := range spatialKeys {
		allContractKeys[k] = true
	}
	for k := range modelKeys {
		allContractKeys[k] = true
	}
	refs := extractPlaceholderRefs(data)
	for ref := range refs {
		if !allContractKeys[ref] {
			t.Errorf("placeholder ${%s} referenced but not defined in contracts", ref)
		}
	}

	// 10. rules 校验
	for _, rule := range manifest.Rules {
		if rule.ID == "" {
			t.Error("rule missing id")
		}
		if rule.Name == "" {
			t.Errorf("rule '%s' missing name", rule.ID)
		}
		if rule.Trigger.Event == "" {
			t.Errorf("rule '%s' missing trigger.event", rule.ID)
		}
		if len(rule.Then) == 0 {
			t.Errorf("rule '%s' has no actions", rule.ID)
		}
	}
}

// TestManifestStructureParsing 校验 Manifest 结构体解析正确性
func TestManifestStructureParsing(t *testing.T) {
	packagesDir := filepath.Join("..", "..", "scene_packages")
	entries, err := os.ReadDir(packagesDir)
	if err != nil {
		t.Skipf("scene_packages directory not found: %v", err)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifestPath := filepath.Join(packagesDir, entry.Name(), "manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			continue
		}

		t.Run(entry.Name(), func(t *testing.T) {
			var raw map[string]any
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatalf("failed to parse manifest: %v", err)
			}
			sv, _ := raw["schema_version"].(string)

			var manifest Manifest
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatalf("failed to parse manifest: %v", err)
			}

			// 校验关键字段非空
			if manifest.PkgID == "" {
				t.Error("pkg_id is empty")
			}
			if manifest.Name == "" {
				t.Error("name is empty")
			}
			if manifest.Version == "" {
				t.Error("version is empty")
			}

			// 已注册的 Stage 名称（v1.0 线性 pipeline 与 v2.0 DAG 共享）
			registeredStages := map[string]bool{
				"tracker": true, "class_counter": true, "density_estimator": true,
				"heatmap": true, "mask_analyzer": true, "speed_estimator": true,
				"pose": true, "proximity": true, "ocr": true, "rule_engine": true,
				"filter": true, "overlay": true, "depth": true,
				"motion_compensation": true, "broadcast": true,
				"segmentation": true, "lane_detect": true, "distance_estimate": true,
				"homography": true, "collision_warning": true,
				"roi_fetch": true, "roi_result_publish": true,
				"inferencer":      true, // v2.0 DAG 推理节点
				"anomaly_overlay": true,
			}

			if sv == "2.0" {
				// v2.0: 校验 PipelineDAG 节点的 stage 名称
				var mv2 ManifestV2
				if err := json.Unmarshal(data, &mv2); err != nil {
					t.Fatalf("failed to parse manifest_v2: %v", err)
				}
				if mv2.PipelineDAG != nil {
					for _, node := range mv2.PipelineDAG.Nodes {
						if !registeredStages[node.Stage] {
							t.Errorf("dag node %s references unregistered stage: %s", node.ID, node.Stage)
						}
					}
				}
			} else {
				// v1.0: 校验 pipeline.stages 引用的 stage 名称
				if manifest.Pipeline == nil {
					t.Fatal("v1.0 manifest pipeline is nil")
				}
				for _, stage := range manifest.Pipeline.Stages {
					if !registeredStages[stage.Name] {
						t.Errorf("pipeline references unregistered stage: %s", stage.Name)
					}
				}
			}
		})
	}
}
