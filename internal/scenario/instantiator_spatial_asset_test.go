// 本文件覆盖 instantiator 的 spatial_assets 实例化路径（与前端实例化弹窗 ROI 绘制
// spatial-asset-utils.ts 形成前后端闭环验证）：
//  1. v1/v2：必需空间资产契约缺失 → 明确报错
//  2. v1/v2：min_points 校验（点数不足 → 明确报错）
//  3. v1/v2：成功实例化时 SpatialAsset 生成 ID、关联主通道 channel_id、类型按契约默认
//  4. v1/v2：可选契约（required=false）未提供 → 静默跳过，不阻塞实例化
//  5. v1/v2：${KEY} 占位符经绑定解析为生成的资产 ID（pipeline 参数回填）
//
// 有意不覆盖（mock 嵌入 nil store.Store，触达即 panic）：
//   - v2 依赖包 NamespacedContracts.SpatialAssets 路径（需依赖 manifest，见 dependency_resolver_test）
//   - rollback（DeleteSpatialAsset）路径——本文件错误用例均在创建资产前失败
package scenario

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试辅助：instantiator 空间资产 mock store ───────────────────────────
//
// 嵌入 nil store.Store 接口，仅覆盖实例化链路用到的方法，其余方法调用会
// panic（测试不应触达）。CreateSpatialAsset / CreateScenario 记录调用，
// 用于断言资产 ID、通道关联与场景引用。

type spatialMockStore struct {
	store.Store
	manifest       map[string]any
	packages       map[string][]*model.ScenePackageRecord // pkgID → versions（依赖解析用）
	models         map[string]*model.ModelRecord          // 模型注册表（required_models / 依赖包模型校验）
	createdAssets  []*model.SpatialAsset
	assetScenarios []string
	scenarios      []*model.Scenario
}

func (m *spatialMockStore) GetScenePackage(_ context.Context, id string) (*model.ScenePackageRecord, error) {
	data, err := json.Marshal(m.manifest)
	if err != nil {
		return nil, err
	}
	pkgID, _ := m.manifest["pkg_id"].(string)
	return &model.ScenePackageRecord{ID: id, PkgID: pkgID, Manifest: data}, nil
}

// ListScenePackageVersions 依赖解析：按 pkg_id 列出所有已导入版本
func (m *spatialMockStore) ListScenePackageVersions(_ context.Context, pkgID string) ([]*model.ScenePackageRecord, error) {
	return m.packages[pkgID], nil
}

// GetScenePackageByPkgID 按 pkg_id + version 精确查找（版本化引用，mock 按包表匹配）
func (m *spatialMockStore) GetScenePackageByPkgID(_ context.Context, pkgID, version string) (*model.ScenePackageRecord, error) {
	for _, rec := range m.packages[pkgID] {
		if rec.Version == version {
			return rec, nil
		}
	}
	return nil, nil
}

// GetModel 模型注册表查询（v1/v2 required_models 与依赖包模型校验共用）
func (m *spatialMockStore) GetModel(_ context.Context, key string) (*model.ModelRecord, error) {
	if m.models == nil {
		return nil, nil
	}
	return m.models[key], nil
}

func (m *spatialMockStore) CreateSpatialAsset(_ context.Context, scenarioID string, a *model.SpatialAsset) error {
	m.assetScenarios = append(m.assetScenarios, scenarioID)
	m.createdAssets = append(m.createdAssets, a)
	return nil
}

func (m *spatialMockStore) CreateScenario(_ context.Context, sc *model.Scenario) error {
	m.scenarios = append(m.scenarios, sc)
	// 镜像真实 sqlite store 行为：CreateScenario 内部统一持久化 sc.SpatialAssets，
	// instantiator 不再预插资产（否则真实库因 scenario 未创建触发 FK 约束失败）。
	for _, a := range sc.SpatialAssets {
		if err := m.CreateSpatialAsset(context.Background(), sc.ID, a); err != nil {
			return err
		}
	}
	return nil
}

func (m *spatialMockStore) SaveRule(_ context.Context, _ *model.RuleDef) error { return nil }

func (m *spatialMockStore) AssociateRuleWithScenario(_ context.Context, _, _ string) error {
	return nil
}

// ─── manifest 构造 ────────────────────────────────────────────────────────

// v1SpatialManifest：必需 INTRUSION_ZONE(polygon,≥3) + 可选 SPEED_LINE(line,≥2)，
// pipeline 的 rule_engine 参数以 ${INTRUSION_ZONE} 引用资产（断言占位符回填）。
func v1SpatialManifest() map[string]any {
	return map[string]any{
		"schema_version": "1.0",
		"pkg_id":         "com.raven.test.spatial",
		"version":        "1.0.0",
		"name":           "spatial-test",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "主摄像头", "required": true, "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "INTRUSION_ZONE", "type": "polygon", "name": "入侵检测区域", "required": true, "min_points": 3},
			{"key": "SPEED_LINE", "type": "line", "name": "测速线", "required": false, "min_points": 2},
		},
		"pipeline": map[string]any{
			"stages": []map[string]any{
				{"name": "inferencer", "enabled": true},
				{"name": "rule_engine", "enabled": true, "params": map[string]any{"zone_ref": "${INTRUSION_ZONE}"}},
			},
		},
	}
}

// v1SpatialManifestOptionalOnly：仅可选契约，pipeline 无资产引用（可选跳过不产生副作用）。
func v1SpatialManifestOptionalOnly() map[string]any {
	return map[string]any{
		"schema_version": "1.0",
		"pkg_id":         "com.raven.test.spatial",
		"version":        "1.0.0",
		"name":           "spatial-test",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "主摄像头", "required": true, "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "SPEED_LINE", "type": "line", "name": "测速线", "required": false, "min_points": 2},
		},
		"pipeline": map[string]any{
			"stages": []map[string]any{
				{"name": "inferencer", "enabled": true},
			},
		},
	}
}

// v1SpatialManifestNoPrimary：两个必需通道均无 is_primary，验证后端回退
// 「按 key 排序取第一个绑定」的通道关联语义（前端 resolveDrawingChannelId 同源）。
func v1SpatialManifestNoPrimary() map[string]any {
	m := v1SpatialManifest()
	m["required_channels"] = []map[string]any{
		{"key": "B_CAM", "name": "B 通道", "required": true},
		{"key": "A_CAM", "name": "A 通道", "required": true},
	}
	return m
}

// v2SpatialManifest：v2.0 DAG，必需 ZONE(polygon,≥3) + 可选 LINE(line,≥2)，
// pipeline_dag 的 speed_estimator 参数以 ${ZONE} 引用资产。
func v2SpatialManifest() map[string]any {
	return map[string]any{
		"schema_version": "2.0",
		"pkg_id":         "com.raven.test.spatialv2",
		"version":        "1.0.0",
		"name":           "spatial-v2-test",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "主摄像头", "required": true, "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "ZONE", "type": "polygon", "name": "检测区域", "required": true, "min_points": 3},
			{"key": "LINE", "type": "line", "name": "测速线", "required": false, "min_points": 2},
		},
		"pipeline_dag": map[string]any{
			"nodes": []map[string]any{
				{"id": "speed", "stage": "speed_estimator", "enabled": true, "params": map[string]any{"calib_ref": "${ZONE}"}},
				{"id": "rule", "stage": "rule_engine", "enabled": true},
			},
			"edges": []map[string]any{
				{"from": "speed", "to": "rule"},
			},
		},
	}
}

// v2SpatialManifestOptionalOnly：仅可选契约（v2 Validate 要求至少一个空间资产契约）。
func v2SpatialManifestOptionalOnly() map[string]any {
	return map[string]any{
		"schema_version": "2.0",
		"pkg_id":         "com.raven.test.spatialv2",
		"version":        "1.0.0",
		"name":           "spatial-v2-test",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "主摄像头", "required": true, "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "LINE", "type": "line", "name": "测速线", "required": false, "min_points": 2},
		},
		"pipeline_dag": map[string]any{
			"nodes": []map[string]any{
				{"id": "rule", "stage": "rule_engine", "enabled": true},
			},
			"edges": []map[string]any{},
		},
	}
}

// spatialAsset 构造 n 个点的空间资产（Type 留空以便断言契约默认值）
func spatialAsset(name string, pts int) *model.SpatialAsset {
	points := make([]model.Point, 0, pts)
	for i := 0; i < pts; i++ {
		points = append(points, model.Point{X: float64(i), Y: float64(i * 2)})
	}
	return &model.SpatialAsset{Name: name, Points: points}
}

func baseParams(channelID string) *InstantiationParams {
	return &InstantiationParams{
		ChannelBindings: map[string]string{"PRIMARY_CAM": channelID},
	}
}

// ─── v1.0 测试 ────────────────────────────────────────────────────────────

func TestInstantiateV1_SpatialRequiredMissing(t *testing.T) {
	mock := &spatialMockStore{manifest: v1SpatialManifest()}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", baseParams("ch1501"))
	if err == nil {
		t.Fatal("expected error when required spatial asset is missing")
	}
	if !strings.Contains(err.Error(), "required spatial asset 'INTRUSION_ZONE' not provided") {
		t.Fatalf("error should mention missing contract, got: %v", err)
	}
	if len(mock.createdAssets) != 0 {
		t.Fatalf("no asset should be created on validation failure, got %d", len(mock.createdAssets))
	}
}

func TestInstantiateV1_SpatialMinPoints(t *testing.T) {
	mock := &spatialMockStore{manifest: v1SpatialManifest()}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ChannelBindings: map[string]string{"PRIMARY_CAM": "ch1501"},
		SpatialAssets: map[string]*model.SpatialAsset{
			"INTRUSION_ZONE": spatialAsset("zone", 2), // 需 ≥3
		},
	})
	if err == nil {
		t.Fatal("expected error when points below min_points")
	}
	if !strings.Contains(err.Error(), "spatial asset 'INTRUSION_ZONE' needs at least 3 points, got 2") {
		t.Fatalf("error should mention min_points mismatch, got: %v", err)
	}
}

func TestInstantiateV1_SpatialChannelAssociation(t *testing.T) {
	mock := &spatialMockStore{manifest: v1SpatialManifest()}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ChannelBindings: map[string]string{"PRIMARY_CAM": "ch1501"},
		SpatialAssets: map[string]*model.SpatialAsset{
			"INTRUSION_ZONE": spatialAsset("入侵检测区域", 3),
			"SPEED_LINE":     spatialAsset("测速线", 2), // 可选也提供 → 应创建
		},
	})
	if err != nil {
		t.Fatalf("instantiate with spatial assets should succeed, got: %v", err)
	}

	if len(mock.createdAssets) != 2 {
		t.Fatalf("expected 2 created assets, got %d", len(mock.createdAssets))
	}
	// 生成 ID + 关联主通道 + 类型按契约默认
	zone := mock.createdAssets[0]
	if !strings.HasPrefix(zone.ID, "sa_") {
		t.Fatalf("asset ID should be generated with sa_ prefix, got %q", zone.ID)
	}
	if zone.ChannelID != "ch1501" {
		t.Fatalf("asset.ChannelID = %q, want %q (主通道)", zone.ChannelID, "ch1501")
	}
	if zone.Type != "polygon" {
		t.Fatalf("asset.Type = %q, want contract default %q", zone.Type, "polygon")
	}
	if line := mock.createdAssets[1]; line.ChannelID != "ch1501" || line.Type != "line" {
		t.Fatalf("optional line asset mis-bound: ChannelID=%q Type=%q", line.ChannelID, line.Type)
	}
	// 资产由 CreateScenario 内部持久化，scenarioID 与场景一致
	if mock.assetScenarios[0] != sc.ID {
		t.Fatalf("asset scenario = %q, want %q", mock.assetScenarios[0], sc.ID)
	}
	// 场景引用空间资产（必需 + 可选的已创建资产均须被引用）
	if len(sc.SpatialAssets) != 2 || sc.SpatialAssets[0] != zone || sc.SpatialAssets[1] != mock.createdAssets[1] {
		t.Fatalf("scenario should reference both created assets, got %d", len(sc.SpatialAssets))
	}
	// 通道绑定
	if len(sc.ChannelBindings) != 1 || sc.ChannelBindings[0].ChannelID != "ch1501" || !sc.ChannelBindings[0].IsPrimary {
		t.Fatalf("channel binding mismatch: %+v", sc.ChannelBindings)
	}
	// 占位符回填：pipeline rule_engine 的 zone_ref == 生成的资产 ID
	if sc.DefaultPipeline == nil || len(sc.DefaultPipeline.Stages) != 2 {
		t.Fatalf("unexpected pipeline: %+v", sc.DefaultPipeline)
	}
	zoneRef, _ := sc.DefaultPipeline.Stages[1].Params["zone_ref"].(string)
	if zoneRef != zone.ID {
		t.Fatalf("zone_ref = %q, want asset ID %q", zoneRef, zone.ID)
	}
}

func TestInstantiateV1_SpatialOptionalSkipped(t *testing.T) {
	mock := &spatialMockStore{manifest: v1SpatialManifestOptionalOnly()}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", baseParams("ch1501"))
	if err != nil {
		t.Fatalf("optional spatial assets should not block instantiation, got: %v", err)
	}
	if len(mock.createdAssets) != 0 {
		t.Fatalf("no asset should be created when optional not provided, got %d", len(mock.createdAssets))
	}
	if len(sc.SpatialAssets) != 0 {
		t.Fatalf("scenario should not reference skipped assets, got %d", len(sc.SpatialAssets))
	}
}

func TestInstantiateV1_SpatialPrimaryChannelFallback(t *testing.T) {
	// 无 is_primary 时后端按绑定 key 排序取第一个：A_CAM → chA
	mock := &spatialMockStore{manifest: v1SpatialManifestNoPrimary()}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ChannelBindings: map[string]string{"B_CAM": "chB", "A_CAM": "chA"},
		SpatialAssets: map[string]*model.SpatialAsset{
			"INTRUSION_ZONE": spatialAsset("zone", 3),
		},
	})
	if err != nil {
		t.Fatalf("instantiate should succeed, got: %v", err)
	}
	if len(mock.createdAssets) != 1 || mock.createdAssets[0].ChannelID != "chA" {
		t.Fatalf("fallback channel association: ChannelID = %q, want %q (sorted-first binding)",
			mock.createdAssets[0].ChannelID, "chA")
	}
}

// ─── v2.0 测试 ────────────────────────────────────────────────────────────

func TestInstantiateV2_SpatialRequiredMissing(t *testing.T) {
	mock := &spatialMockStore{manifest: v2SpatialManifest()}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", baseParams("ch1501"))
	if err == nil {
		t.Fatal("expected error when required spatial asset is missing (v2)")
	}
	if !strings.Contains(err.Error(), "required spatial asset 'ZONE' not provided") {
		t.Fatalf("error should mention missing contract, got: %v", err)
	}
}

func TestInstantiateV2_SpatialMinPoints(t *testing.T) {
	mock := &spatialMockStore{manifest: v2SpatialManifest()}
	inst := NewInstantiator(mock)

	_, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ChannelBindings: map[string]string{"PRIMARY_CAM": "ch1501"},
		SpatialAssets: map[string]*model.SpatialAsset{
			"ZONE": spatialAsset("zone", 2), // 需 ≥3
		},
	})
	if err == nil {
		t.Fatal("expected error when points below min_points (v2)")
	}
	if !strings.Contains(err.Error(), "spatial asset 'ZONE' needs at least 3 points, got 2") {
		t.Fatalf("error should mention min_points mismatch, got: %v", err)
	}
}

func TestInstantiateV2_SpatialChannelAssociationAndPlaceholder(t *testing.T) {
	mock := &spatialMockStore{manifest: v2SpatialManifest()}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", &InstantiationParams{
		ChannelBindings: map[string]string{"PRIMARY_CAM": "ch1501"},
		SpatialAssets: map[string]*model.SpatialAsset{
			"ZONE": spatialAsset("检测区域", 3),
		},
	})
	if err != nil {
		t.Fatalf("instantiate v2 with spatial assets should succeed, got: %v", err)
	}

	if len(mock.createdAssets) != 1 {
		t.Fatalf("expected 1 created asset, got %d", len(mock.createdAssets))
	}
	zone := mock.createdAssets[0]
	if zone.ChannelID != "ch1501" {
		t.Fatalf("asset.ChannelID = %q, want %q", zone.ChannelID, "ch1501")
	}
	if mock.assetScenarios[0] != sc.ID {
		t.Fatalf("asset scenario = %q, want %q", mock.assetScenarios[0], sc.ID)
	}
	if len(sc.SpatialAssets) != 1 || sc.SpatialAssets[0] != zone {
		t.Fatalf("scenario should reference created asset")
	}
	// v2 标记
	if !containsTag(sc.Tags, "schema:v2.0") {
		t.Fatalf("scenario tags should mark schema:v2.0, got %v", sc.Tags)
	}
	// DAG → 线性 pipeline：speed_estimator 的 calib_ref 回填为资产 ID
	if sc.DefaultPipeline == nil || len(sc.DefaultPipeline.Stages) == 0 {
		t.Fatalf("expected linear pipeline derived from DAG")
	}
	calibRef, _ := sc.DefaultPipeline.Stages[0].Params["calib_ref"].(string)
	if calibRef != zone.ID {
		t.Fatalf("calib_ref = %q, want asset ID %q", calibRef, zone.ID)
	}
}

func TestInstantiateV2_SpatialOptionalSkipped(t *testing.T) {
	mock := &spatialMockStore{manifest: v2SpatialManifestOptionalOnly()}
	inst := NewInstantiator(mock)

	sc, err := inst.InstantiateFromPackage(context.Background(), "sp_test", baseParams("ch1501"))
	if err != nil {
		t.Fatalf("optional spatial assets should not block instantiation (v2), got: %v", err)
	}
	if len(mock.createdAssets) != 0 {
		t.Fatalf("no asset should be created when optional not provided, got %d", len(mock.createdAssets))
	}
	if len(sc.SpatialAssets) != 0 {
		t.Fatalf("scenario should not reference skipped assets, got %d", len(sc.SpatialAssets))
	}
}

func containsTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}
