// 本文件覆盖 v2 依赖包（Dependencies + Alias 命名空间）空间资产路径：
//  1. DependencyResolver 将依赖包 required_spatial_assets 以 "alias.KEY" 暴露
//     （NamespacedContracts.SpatialAssets），并按版本约束选中最高匹配版本
//  2. instantiator 6b 分支：依赖包空间资产按 NamespacedKey 创建，关联主通道，
//     类型按依赖契约默认
//  3. 依赖包必需空间资产缺失 / 点数不足 → 明确报错；可选 → 静默跳过
//  4. "${base.KEY}" 占位符经绑定解析为生成的资产 ID（pipeline 参数回填）
//  5. 场景 Tags 记录 dep:pkg@version 溯源
//
// 与 instantiator_spatial_asset_test.go（主包空间资产）形成主包+依赖包完整闭环。
package scenario

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── manifest 构造 ────────────────────────────────────────────────────────

// v2DepMainManifest：主包依赖 com.raven.test.base（alias="base"），
// pipeline_dag 的 speed_estimator 以 ${base.ZONE} 引用依赖包空间资产。
func v2DepMainManifest() map[string]any {
	return map[string]any{
		"schema_version": "2.0",
		"pkg_id":         "com.raven.test.main",
		"version":        "1.0.0",
		"name":           "main-test",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "主摄像头", "required": true, "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "MAIN_ZONE", "type": "polygon", "name": "主区域", "required": true, "min_points": 3},
		},
		"dependencies": []map[string]any{
			{"pkg_id": "com.raven.test.base", "version": ">=1.0.0", "alias": "base"},
		},
		"pipeline_dag": map[string]any{
			"nodes": []map[string]any{
				{"id": "speed", "stage": "speed_estimator", "enabled": true, "params": map[string]any{"calib_ref": "${base.ZONE}"}},
				{"id": "rule", "stage": "rule_engine", "enabled": true},
			},
			"edges": []map[string]any{
				{"from": "speed", "to": "rule"},
			},
		},
	}
}

// v2DepBaseManifest：依赖包。requireZone=true 时 ZONE 为必需（默认），
// LINE 恒为可选，用于「可选跳过」用例。ZONE 排在 LINE 前（与创建顺序断言一致）。
func v2DepBaseManifest(requireZone bool) map[string]any {
	spatial := []map[string]any{}
	if requireZone {
		spatial = append(spatial, map[string]any{"key": "ZONE", "type": "polygon", "name": "基础区域", "required": true, "min_points": 3})
	}
	spatial = append(spatial, map[string]any{"key": "LINE", "type": "line", "name": "基础测速线", "required": false, "min_points": 2})
	return map[string]any{
		"schema_version": "2.0",
		"pkg_id":         "com.raven.test.base",
		"version":        "1.0.0",
		"name":           "base-test",
		"required_channels": []map[string]any{
			{"key": "BASE_CAM", "name": "基础摄像头", "required": true},
		},
		"required_spatial_assets": spatial,
		"required_models": []map[string]any{
			{"key": "detector", "model_id": "yolo26m-base", "task": "detect"},
		},
		"pipeline_dag": map[string]any{
			"nodes": []map[string]any{
				{"id": "r", "stage": "rule_engine", "enabled": true},
			},
			"edges": []map[string]any{},
		},
	}
}

// depBasePackages 构造依赖包版本表（含更高版本 1.2.0，断言 >=1.0.0 选中最高版本）。
// 解析仅使用记录的 Version 字段与 Manifest 契约，manifest 内部 version 字段无关紧要。
func depBasePackages(baseManifest map[string]any) map[string][]*model.ScenePackageRecord {
	mk := func(version string) *model.ScenePackageRecord {
		data, _ := json.Marshal(baseManifest)
		return &model.ScenePackageRecord{
			ID:       "sp_base_" + strings.ReplaceAll(version, ".", "_"),
			PkgID:    "com.raven.test.base",
			Version:  version,
			Status:   "imported",
			Manifest: data,
		}
	}
	return map[string][]*model.ScenePackageRecord{
		"com.raven.test.base": {mk("1.0.0"), mk("1.2.0")},
	}
}

// ─── DependencyResolver：命名空间契约暴露 ─────────────────────────────────

func TestDependencyResolver_NamespacedSpatialAssets(t *testing.T) {
	mock := &spatialMockStore{packages: depBasePackages(v2DepBaseManifest(true))}
	dr := NewDependencyResolver(mock)

	main, err := ParseManifestV2(mustJSON(v2DepMainManifest()))
	if err != nil {
		t.Fatalf("parse main manifest: %v", err)
	}
	graph, err := dr.Resolve(context.Background(), main)
	if err != nil {
		t.Fatalf("resolve dependencies: %v", err)
	}

	// 版本约束：>=1.0.0 选中最高版本 1.2.0
	if len(graph.Direct) != 1 {
		t.Fatalf("expected 1 direct dependency, got %d", len(graph.Direct))
	}
	if got := graph.Direct[0].Version; got != "1.2.0" {
		t.Fatalf("selected version = %q, want %q (highest satisfying >=1.0.0)", got, "1.2.0")
	}
	if graph.Direct[0].Alias != "base" {
		t.Fatalf("alias = %q, want %q", graph.Direct[0].Alias, "base")
	}

	// 命名空间空间资产契约：base.ZONE / base.LINE
	var zone, line *NamespacedContract
	for i := range graph.NamespacedContracts.SpatialAssets {
		nc := &graph.NamespacedContracts.SpatialAssets[i]
		switch nc.NamespacedKey {
		case "base.ZONE":
			zone = nc
		case "base.LINE":
			line = nc
		}
	}
	if zone == nil || zone.SpatialAsset == nil {
		t.Fatalf("expected namespaced spatial contract base.ZONE, got %+v", graph.NamespacedContracts.SpatialAssets)
	}
	if zone.Namespace != "base" || zone.Key != "ZONE" || !zone.SpatialAsset.Required || zone.SpatialAsset.MinPoints != 3 {
		t.Fatalf("base.ZONE contract mismatch: %+v", zone)
	}
	if line == nil || line.SpatialAsset.Required {
		t.Fatalf("base.LINE should be exposed and optional, got %+v", line)
	}

	// 通道 / 模型契约同步暴露
	var baseCam bool
	for i := range graph.NamespacedContracts.Channels {
		if graph.NamespacedContracts.Channels[i].NamespacedKey == "base.BASE_CAM" {
			baseCam = true
		}
	}
	if !baseCam {
		t.Fatal("expected namespaced channel contract base.BASE_CAM")
	}
	var baseModel bool
	for i := range graph.NamespacedContracts.Models {
		if graph.NamespacedContracts.Models[i].NamespacedKey == "base.detector" {
			baseModel = true
		}
	}
	if !baseModel {
		t.Fatal("expected namespaced model contract base.detector")
	}
}

// ─── instantiator 6b 分支：依赖包空间资产 ─────────────────────────────────

func TestInstantiateV2_DependencySpatialAssets(t *testing.T) {
	mock := &spatialMockStore{
		manifest: v2DepMainManifest(),
		packages: depBasePackages(v2DepBaseManifest(true)),
		models:   map[string]*model.ModelRecord{"yolo26m-base": {ID: "yolo26m-base"}},
	}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_main", &InstantiationParams{
		ChannelBindings: map[string]string{
			"PRIMARY_CAM":   "ch1501",
			"base.BASE_CAM": "ch1601",
		},
		SpatialAssets: map[string]*model.SpatialAsset{
			"MAIN_ZONE": spatialAsset("主区域", 3),
			"base.ZONE": spatialAsset("基础区域", 3),
			"base.LINE": spatialAsset("基础测速线", 2), // 可选也提供 → 应创建
		},
	})
	if err != nil {
		t.Fatalf("instantiate with dependency spatial assets should succeed, got: %v", err)
	}

	// 创建顺序：主包 6a 先、依赖包 6b 后
	if len(mock.createdAssets) != 3 {
		t.Fatalf("expected 3 created assets (1 main + 2 dep), got %d", len(mock.createdAssets))
	}
	mainZone := mock.createdAssets[0]
	depZone := mock.createdAssets[1]
	depLine := mock.createdAssets[2]

	// 依赖包资产：ID 生成 + 关联主通道（主包 PRIMARY_CAM）+ 类型按依赖契约默认
	if !strings.HasPrefix(depZone.ID, "sa_") {
		t.Fatalf("dep asset ID should be generated, got %q", depZone.ID)
	}
	if depZone.ChannelID != "ch1501" {
		t.Fatalf("dep asset.ChannelID = %q, want %q (主包主通道)", depZone.ChannelID, "ch1501")
	}
	if depZone.Type != "polygon" || depLine.Type != "line" {
		t.Fatalf("dep asset type should default from dep contract: zone=%q line=%q", depZone.Type, depLine.Type)
	}
	if mock.assetScenarios[1] != sc.ID {
		t.Fatalf("dep asset scenario = %q, want %q", mock.assetScenarios[1], sc.ID)
	}

	// 场景引用：主包 + 依赖包资产
	if len(sc.SpatialAssets) != 3 || sc.SpatialAssets[0] != mainZone || sc.SpatialAssets[1] != depZone {
		t.Fatalf("scenario should reference main + dep assets, got %d", len(sc.SpatialAssets))
	}

	// 通道绑定：主包 + 依赖包
	if len(sc.ChannelBindings) != 2 {
		t.Fatalf("expected 2 channel bindings, got %d", len(sc.ChannelBindings))
	}

	// 命名空间占位符回填：${base.ZONE} → dep 资产 ID
	if sc.DefaultPipeline == nil || len(sc.DefaultPipeline.Stages) == 0 {
		t.Fatal("expected linear pipeline derived from DAG")
	}
	calibRef, _ := sc.DefaultPipeline.Stages[0].Params["calib_ref"].(string)
	if calibRef != depZone.ID {
		t.Fatalf("calib_ref = %q, want dep asset ID %q", calibRef, depZone.ID)
	}

	// 溯源 tags
	if !containsTag(sc.Tags, "dep:com.raven.test.base@1.2.0") {
		t.Fatalf("scenario tags should record dependency, got %v", sc.Tags)
	}
	if !containsTag(sc.Tags, "schema:v2.0") {
		t.Fatalf("scenario tags should mark schema:v2.0, got %v", sc.Tags)
	}
}

func TestInstantiateV2_DependencySpatialRequiredMissing(t *testing.T) {
	mock := &spatialMockStore{
		manifest: v2DepMainManifest(),
		packages: depBasePackages(v2DepBaseManifest(true)),
		models:   map[string]*model.ModelRecord{"yolo26m-base": {ID: "yolo26m-base"}},
	}
	inst := NewInstantiator(mock)

	// 缺依赖包必需空间资产 base.ZONE
	_, err := inst.InstantiateFromPackage(context.Background(), "sp_main", &InstantiationParams{
		ChannelBindings: map[string]string{
			"PRIMARY_CAM":   "ch1501",
			"base.BASE_CAM": "ch1601",
		},
		SpatialAssets: map[string]*model.SpatialAsset{
			"MAIN_ZONE": spatialAsset("主区域", 3),
		},
	})
	if err == nil {
		t.Fatal("expected error when required dependency spatial asset is missing")
	}
	if !strings.Contains(err.Error(), "required dependency spatial asset 'base.ZONE' not provided") {
		t.Fatalf("error should mention namespaced contract, got: %v", err)
	}
	if len(mock.createdAssets) != 0 {
		t.Fatalf("no asset should be created on validation failure, got %d", len(mock.createdAssets))
	}
}

func TestInstantiateV2_DependencySpatialMinPoints(t *testing.T) {
	mock := &spatialMockStore{
		manifest: v2DepMainManifest(),
		packages: depBasePackages(v2DepBaseManifest(true)),
		models:   map[string]*model.ModelRecord{"yolo26m-base": {ID: "yolo26m-base"}},
	}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_main", &InstantiationParams{
		ChannelBindings: map[string]string{
			"PRIMARY_CAM":   "ch1501",
			"base.BASE_CAM": "ch1601",
		},
		SpatialAssets: map[string]*model.SpatialAsset{
			"MAIN_ZONE": spatialAsset("主区域", 3),
			"base.ZONE": spatialAsset("基础区域", 2), // 需 ≥3
		},
	})
	if err == nil {
		t.Fatal("expected error when dependency asset points below min_points")
	}
	if !strings.Contains(err.Error(), "dependency spatial asset 'base.ZONE' needs at least 3 points, got 2") {
		t.Fatalf("error should mention namespaced min_points mismatch, got: %v", err)
	}
}

func TestInstantiateV2_DependencySpatialOptionalSkipped(t *testing.T) {
	// 依赖包仅可选空间资产（LINE），不提供 → 静默跳过，不阻塞实例化
	mock := &spatialMockStore{
		manifest: v2DepMainManifest(),
		packages: depBasePackages(v2DepBaseManifest(false)),
		models:   map[string]*model.ModelRecord{"yolo26m-base": {ID: "yolo26m-base"}},
	}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_main", &InstantiationParams{
		ChannelBindings: map[string]string{
			"PRIMARY_CAM":   "ch1501",
			"base.BASE_CAM": "ch1601",
		},
		SpatialAssets: map[string]*model.SpatialAsset{
			"MAIN_ZONE": spatialAsset("主区域", 3),
		},
	})
	if err != nil {
		t.Fatalf("optional dependency spatial assets should not block instantiation, got: %v", err)
	}
	if len(mock.createdAssets) != 1 {
		t.Fatalf("only main asset should be created, got %d", len(mock.createdAssets))
	}
	if len(sc.SpatialAssets) != 1 {
		t.Fatalf("scenario should only reference main asset, got %d", len(sc.SpatialAssets))
	}
}

// TestSpatialMockStore_GetScenePackageByPkgID 守护补全的 mock 方法语义：
// 精确命中返回对应版本记录，未知版本/未知包返回 nil,nil。
func TestSpatialMockStore_GetScenePackageByPkgID(t *testing.T) {
	mock := &spatialMockStore{packages: depBasePackages(v2DepBaseManifest(true))}
	ctx := context.Background()

	rec, err := mock.GetScenePackageByPkgID(ctx, "com.raven.test.base", "1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec == nil || rec.Version != "1.2.0" {
		t.Fatalf("expected exact version match, got %+v", rec)
	}

	rec, err = mock.GetScenePackageByPkgID(ctx, "com.raven.test.base", "9.9.9")
	if err != nil || rec != nil {
		t.Fatalf("unknown version: expected nil,nil, got rec=%+v err=%v", rec, err)
	}

	rec, err = mock.GetScenePackageByPkgID(ctx, "com.raven.unknown", "1.0.0")
	if err != nil || rec != nil {
		t.Fatalf("unknown pkg: expected nil,nil, got rec=%+v err=%v", rec, err)
	}
}

// mustJSON 便捷序列化（测试 manifest 构造不会失败）
func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}
