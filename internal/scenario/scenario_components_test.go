package scenario

// ============================================================================
// Q6-T01 场景独立组件契约测试（§5.6：channel_state_store.go / exporter.go /
// package_watcher.go + manager_query.go 查询入口）
//
// Oracle：
//   - ChannelStateStore：按类聚合检测（同类 count++、Confidence 取最大）、
//     Get* TTL 门控（过期即 nil/missing）、RemoveChannel 精确删除、
//     HasDetection/GetDetectionCount 语义
//   - Exporter：v1/v2 manifest 元数据缺省与覆盖、通道绑定→契约 key（CH_n/
//     IsPrimary）、空间资产 minPoints 类型化（line=2 其余 3）、模型/ROI 占位符
//     替换（MODEL_n/SA_n）、sanitizeForPkgID 清洗规则、规则透传
//   - linearPipelineToDAG：链式 node_i、边 label=下游 stage 名、等距坐标
//   - PackageWatcher：Start 目录缺失报错（M20 不再静默）、Stop 幂等、
//     sync 空目录 no-op、listSubDirs 过滤文件
//   - Manager 查询：runtime 注册表计数/枚举、detect 管线代理、场景 ID 反查、
//     GetScenarioStatus 聚合（状态/健康分级/规则统计/部署通道集合）、
//     EnsureBuiltinScenario 幂等补绑
// ============================================================================

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/channel"
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── ROI 代理往返（runtime_health.go：经 detect pipeline 的 ROIManager）───────

// newRuntimeWithRealPipeline 构造挂真实 ChannelPipeline 的 running runtime。
func newRuntimeWithRealPipeline(t *testing.T) (*ChannelRuntime, *fakeInferenceService) {
	t.Helper()
	rt, svc, _ := seedRunningRuntime(t, minimalPipelineCfg())
	return rt, svc
}

func TestRuntimeROIPolygonProxyRoundTrip(t *testing.T) {
	rt, _ := newRuntimeWithRealPipeline(t)

	// nil 安全：无 detect pipeline 时代理静默无操作
	rt2, _ := newLifecycleRuntime(t, minimalPipelineCfg())
	rt2.SetROIPolygons(nil)
	rt2.ClearROIPolygons()
	if rt2.GetROIRegions() != nil {
		t.Error("GetROIRegions without pipeline must be nil")
	}

	polygons := []types.ROIPolygonData{{
		ID: "sa_zone1", Name: "Zone 1", Type: "region", IsLine: false,
		Points: [][]float64{{0, 0}, {100, 0}, {100, 100}},
		Config: map[string]any{},
	}}
	rt.SetROIPolygons(polygons)
	regions := rt.GetROIRegions()
	if len(regions) != 1 || regions[0].ID != "sa_zone1" {
		t.Fatalf("regions = %#v, want [sa_zone1]", regions)
	}

	rt.ClearROIPolygons()
	if got := rt.GetROIRegions(); len(got) != 0 {
		t.Errorf("regions after clear = %d, want 0", len(got))
	}
}

func TestRuntimeROILineProxyRoundTrip(t *testing.T) {
	rt, _ := newRuntimeWithRealPipeline(t)

	lines := []types.LineData{{ID: "ln1", X1: 0, Y1: 0, X2: 10, Y2: 10}}
	rt.SetROILines(lines)

	got := rt.GetROILines()
	if len(got) != 1 {
		t.Fatalf("lines = %d, want 1", len(got))
	}
	if got[0].ID != "ln1" || got[0].X1 != 0 || got[0].Y2 != 10 {
		t.Errorf("line fields = %+v", got[0])
	}

	// InjectSpatialAssets：region 落为多边形（空资产列表为 no-op 清理路径）
	rt.InjectSpatialAssets([]pipeline.SpatialAssetDef{{
		ID: "sa_a", Name: "A", Type: "region",
		Points: []pipeline.SpatialAssetPoint{{X: 0, Y: 0}, {X: 5, Y: 0}, {X: 5, Y: 5}},
	}})
	if regions := rt.GetROIRegions(); len(regions) != 1 || regions[0].ID != "sa_a" {
		t.Errorf("spatial assets not loaded: %#v", regions)
	}
}

func TestInjectDSLRulesAddsToRuleEngine(t *testing.T) {
	rt, _ := newRuntimeWithRealPipeline(t)

	rt.InjectDSLRules([]*dsl.DSLRuleDef{{
		ID: "r-ok", Enabled: true,
		Trigger: dsl.Trigger{Event: "enter_region"},
		When:    dsl.Condition{Fact: "class", Operator: "eq", Value: "person"},
	}})
	engine := rt.TaskPipelines["detect"].Pipeline.GetRuleEngine()
	if !engine.HasGlobalRules() {
		t.Error("global rule must be registered")
	}

	// 非法规则（未知事件）不终止其余规则加载：合法性由 AddGlobalRule 内部跳过判定
	rt.InjectDSLRules([]*dsl.DSLRuleDef{
		{ID: "r-bad", Enabled: true, Trigger: dsl.Trigger{Event: "definitely_not_a_trigger"}},
		{ID: "r-ok2", Enabled: true, Trigger: dsl.Trigger{Event: "enter_region"}},
	})
	// 契约：注入后引擎仍持有全局规则（bad 被跳过，ok2 生效）
	if !engine.HasGlobalRules() {
		t.Error("global rules must remain after mixed injection")
	}

	// 无 pipeline：静默无操作
	rt2, _ := newLifecycleRuntime(t, minimalPipelineCfg())
	rt2.InjectDSLRules([]*dsl.DSLRuleDef{{ID: "r-x", Enabled: true}})
}

// ─── Manager 端到端持久化：AddQuickROI / RemoveQuickROI / EnsureChannelRuntime / ReloadSpatialAssets ──

func seedActiveScenario(t *testing.T, m *Manager, s store.Store, channelID string) *model.Scenario {
	t.Helper()
	ctx := context.Background()
	// 校验链要求：通道记录（有 source）+ 默认模型注册且启用 + cfg.Channel.ModelKey
	if err := s.InsertChannel(ctx, &model.ChannelRecord{ID: channelID, Source: "rtsp://fake", Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModel(ctx, &model.ModelRecord{ID: "m1", Type: "detection", ModelPath: "models/m1.onnx", Task: "detect", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	m.cfg.Channel.ModelKey = "m1"

	sc, err := m.EnsureBuiltinScenario(ctx, channelID)
	if err != nil {
		t.Fatalf("EnsureBuiltinScenario: %v", err)
	}
	if err := m.DeployScenario(ctx, sc.ID); err != nil {
		t.Fatalf("DeployScenario: %v", err)
	}
	sc, err = s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestAddQuickROIPersistsAndDeploys(t *testing.T) {
	m, s := newQueryManager(t)
	const chID = "ch-qr"
	seedActiveScenario(t, m, s, chID)
	ctx := context.Background()

	sc, err := m.AddQuickROI(ctx, chID, QuickROIDef{
		ID: "sa_zone9", Name: "Zone 9", Type: "region",
		Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}},
		Preset: "intrusion",
	})
	if err != nil {
		t.Fatalf("AddQuickROI: %v", err)
	}

	// 空间资产已持久化 + 附加到场景
	assets, err := s.ListSpatialAssets(ctx, sc.ID)
	if err != nil || len(assets) != 1 || assets[0].ID != "sa_zone9" {
		t.Fatalf("assets = %#v err=%v, want [sa_zone9]", assets, err)
	}
	// preset/dwell 元数据契约
	if assets[0].Metadata["preset"] != "intrusion" {
		t.Errorf("preset metadata = %v", assets[0].Metadata["preset"])
	}

	// preset 工厂规则已落库并关联：intrusion → rule_<id>_enter
	rule, err := s.GetRule(ctx, "rule_sa_zone9_enter")
	if err != nil || rule == nil {
		t.Fatalf("rule_sa_zone9_enter missing: %v", err)
	}
	if rule.Trigger.Event != "enter_region" || len(rule.Trigger.RoiRefs) != 1 || rule.Trigger.RoiRefs[0] != "sa_zone9" {
		t.Errorf("rule trigger = %+v", rule.Trigger)
	}
	if len(rule.When.All) != 1 || rule.When.All[0].Fact != "class" {
		t.Errorf("rule when = %+v", rule.When)
	}

	// 默认 preset：区域检测规则
	sc2, err := m.AddQuickROI(ctx, chID, QuickROIDef{
		ID: "sa_zone10", Name: "Zone 10", Type: "region",
		Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}},
	})
	if err != nil {
		t.Fatalf("AddQuickROI default preset: %v", err)
	}
	if _, err := s.GetRule(ctx, "rule_sa_zone10"); err != nil {
		t.Errorf("default preset rule id = rule_<roiID>, get err: %v", err)
	}

	// runtime 附加契约：场景在运行 runtime 的附件表中
	rt := m.GetChannelRuntime(chID)
	if rt == nil {
		t.Fatal("runtime must exist after deploy")
	}
	rt.mu.RLock()
	_, attached := rt.AttachedScenarios[sc.ID]
	rt.mu.RUnlock()
	if !attached {
		t.Errorf("scenario %s not attached to runtime", sc.ID)
	}

	// RemoveQuickROI：资产/规则/动作清理 + 重部署
	if _, err := m.RemoveQuickROI(ctx, chID, "sa_zone9"); err != nil {
		t.Fatalf("RemoveQuickROI: %v", err)
	}
	if r, _ := s.GetRule(ctx, "rule_sa_zone9_enter"); r != nil {
		t.Error("rule must be deleted on RemoveQuickROI")
	}
	if a, _ := s.GetSpatialAsset(ctx, sc.ID, "sa_zone9"); a != nil {
		t.Error("asset must be deleted on RemoveQuickROI")
	}
	// 未触及的 zone10 保留
	if r, _ := s.GetRule(ctx, "rule_sa_zone10"); r == nil {
		t.Error("untouched rule must be kept")
	}
	_ = sc2
}

func TestAddQuickROIRuleActionCascade(t *testing.T) {
	m, s := newQueryManager(t)
	const chID = "ch-qa"
	seedActiveScenario(t, m, s, chID)
	ctx := context.Background()

	if _, err := m.AddQuickROI(ctx, chID, QuickROIDef{
		ID: "sa_x", Name: "X", Type: "region",
		Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}},
		Preset: "cross_line",
	}); err != nil {
		t.Fatalf("AddQuickROI: %v", err)
	}

	rule, err := s.GetRule(ctx, "rule_sa_x")
	if err != nil || rule == nil {
		t.Fatal("cross_line rule missing")
	}
	// 动作级联：then 里每个 actionRef 落 act_<rule>_<action>_<i>
	act, err := s.GetAction(ctx, "act_rule_sa_x_snapshot_1")
	if err != nil || act == nil {
		t.Fatalf("cascaded action missing: %v", err)
	}
	if act.Type != "snapshot" {
		t.Errorf("action type = %q", act.Type)
	}
}

func TestEnsureChannelRuntimeGuardAndRegistration(t *testing.T) {
	m, _ := newQueryManager(t)

	// 通道不在 channelMgr：返回 nil（不 panic）
	if rt := m.EnsureChannelRuntime("ch-nope"); rt != nil {
		t.Fatal("EnsureChannelRuntime for unknown channel must be nil")
	}

	// 已注册通道：创建并注册 runtime；二次调用返回同实例
	if _, err := m.channelMgr.CreateChannel("ch-ens", "rtsp://fake"); err != nil {
		t.Fatal(err)
	}
	rt1 := m.EnsureChannelRuntime("ch-ens")
	if rt1 == nil {
		t.Fatal("EnsureChannelRuntime must create runtime for registered channel")
	}
	rt2 := m.EnsureChannelRuntime("ch-ens")
	if rt1 != rt2 {
		t.Error("EnsureChannelRuntime must be idempotent (same instance)")
	}
	if rt1.ChannelID != "ch-ens" || rt1.GetState() != RuntimeStateInit {
		t.Errorf("runtime = %s state=%s, want ch-ens/init", rt1.ChannelID, rt1.GetState())
	}
}

func TestReloadSpatialAssetsPropagatesToAttachedRuntimes(t *testing.T) {
	m, s := newQueryManager(t)
	ctx := context.Background()

	if err := s.InsertChannel(ctx, &model.ChannelRecord{ID: "ch-r", Source: "rtsp://fake", Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	sc := &model.Scenario{
		ID: "sc-r", Name: "R", Status: string(ScenarioStatusActive),
		ChannelBindings: []model.ChannelBinding{{ChannelID: "ch-r"}},
		SpatialAssets: []*model.SpatialAsset{{
			ID: "sa_v2", Name: "V2", Type: "region",
			Points: []model.Point{{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 2, Y: 2}},
		}},
	}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatal(err)
	}

	// 预置一个 attached runtime（绕过 Start）
	rt, _ := newRuntimeWithRealPipeline(t)
	rt.ChannelID = "ch-r"
	rt.AttachedScenarios["sc-r"] = &ScenarioAttachment{ScenarioID: "sc-r"}
	m.runtimes["ch-r"] = rt

	if err := m.ReloadSpatialAssets(ctx, "sc-r"); err != nil {
		t.Fatalf("ReloadSpatialAssets: %v", err)
	}
	regions := rt.GetROIRegions()
	if len(regions) != 1 || regions[0].ID != "sa_v2" {
		t.Errorf("reloaded regions = %#v, want [sa_v2]", regions)
	}

	// 未附加的 runtime 不受影响
	rt2, _ := newRuntimeWithRealPipeline(t)
	rt2.ChannelID = "ch-r2"
	m.runtimes["ch-r2"] = rt2
	if err := m.ReloadSpatialAssets(ctx, "sc-r"); err != nil {
		t.Fatal(err)
	}
	if got := rt2.GetROIRegions(); len(got) != 0 {
		t.Errorf("unattached runtime must not receive assets, got %d", len(got))
	}

	// 未知场景：报错不 panic
	if err := m.ReloadSpatialAssets(ctx, "sc-ghost"); err == nil {
		t.Error("ReloadSpatialAssets for unknown scenario must fail")
	}
}

func readZipManifest(t *testing.T, zipBytes []byte) *Manifest {
	t.Helper()
	m, _, err := unpackExportedZip(zipBytes)
	if err != nil {
		t.Fatalf("unpack manifest: %v", err)
	}
	return m
}

func readZipManifestV2(t *testing.T, zipBytes []byte) (*ManifestV2, *PipelineDAG) {
	t.Helper()
	_, mv2, err := unpackExportedZip(zipBytes)
	if err != nil || mv2 == nil {
		t.Fatalf("unpack manifest v2: v=%v err=%v", mv2, err)
	}
	return mv2, mv2.PipelineDAG
}

// unpackExportedZip 解包导出 ZIP：返回 (v1 manifest 或 nil, v2 manifest 或 nil)
func unpackExportedZip(zipBytes []byte) (*Manifest, *ManifestV2, error) {
	r, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, nil, err
	}
	for _, f := range r.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, nil, err
		}
		defer rc.Close()
		data, err := io.ReadAll(rc)
		if err != nil {
			return nil, nil, err
		}
		var probe struct {
			SchemaVersion string `json:"schema_version"`
		}
		if err := json.Unmarshal(data, &probe); err != nil {
			return nil, nil, err
		}
		if probe.SchemaVersion == "2.0" {
			var mv2 ManifestV2
			if err := json.Unmarshal(data, &mv2); err != nil {
				return nil, nil, err
			}
			return nil, &mv2, nil
		}
		var mv1 Manifest
		if err := json.Unmarshal(data, &mv1); err != nil {
			return nil, nil, err
		}
		return &mv1, nil, nil
	}
	return nil, nil, errors.New("manifest.json not found in zip")
}

// ─── ChannelStateStore（纯内存组件）──────────────────────────────────────────

func TestChannelStateStoreAggregatesDetectionsByClass(t *testing.T) {
	s := NewChannelStateStore()
	defer func() { /* cleanupLoop goroutine 随进程退出，无句柄可停——TTL 清理天然无害 */ }()

	s.UpdateFromInferenceResult("ch-1", &types.InferenceResult{
		FrameID: 7,
		FPS:     25.0,
		Detections: []*types.Detection{
			{ClassName: "person", Score: 0.8},
			{ClassName: "person", Score: 0.9},
			{ClassName: "person", Score: 0.7},
			{ClassName: "car", Score: 0.95},
		},
	})

	st := s.GetChannelState("ch-1")
	if st == nil {
		t.Fatal("state missing after update")
	}
	if st.FrameID != 7 || st.FPS != 25.0 {
		t.Errorf("FrameID/FPS = %d/%v, want 7/25", st.FrameID, st.FPS)
	}
	if len(st.Detections) != 2 {
		t.Fatalf("detections = %d entries, want 2 classes", len(st.Detections))
	}
	byClass := map[string]ChannelDetection{}
	for _, d := range st.Detections {
		byClass[d.Class] = d
	}
	p := byClass["person"]
	if p.Count != 3 || p.Confidence != float64(float32(0.9)) {
		t.Errorf("person = count %d conf %v, want 3/%v (max, float32 转换保留源精度)", p.Count, p.Confidence, float64(float32(0.9)))
	}
	c := byClass["car"]
	if c.Count != 1 || c.Confidence != float64(float32(0.95)) {
		t.Errorf("car = count %d conf %v, want 1/%v", c.Count, c.Confidence, float64(float32(0.95)))
	}

	// 第二次更新整体替换该通道状态
	s.UpdateFromInferenceResult("ch-1", &types.InferenceResult{FrameID: 8, Detections: []*types.Detection{{ClassName: "dog", Score: 0.5}}})
	st = s.GetChannelState("ch-1")
	if st.FrameID != 8 || len(st.Detections) != 1 || st.Detections[0].Class != "dog" {
		t.Errorf("second update must replace state, got frame %d detections %#v", st.FrameID, st.Detections)
	}
}

func TestChannelStateStoreTTLMissingAndRemove(t *testing.T) {
	s := NewChannelStateStore()

	s.UpdateFromInferenceResult("ch-1", &types.InferenceResult{FrameID: 1, Detections: []*types.Detection{{ClassName: "person", Score: 0.9}}})
	s.UpdateFromInferenceResult("ch-2", &types.InferenceResult{FrameID: 2, Detections: []*types.Detection{{ClassName: "person", Score: 0.9}}})

	// TTL 过期（30s）：直改 UpdatedAt 模拟时间流逝（禁 sleep 原则的确定性替代）
	s.mu.Lock()
	s.states["ch-1"].UpdatedAt = time.Now().Add(-time.Minute)
	s.mu.Unlock()

	if st := s.GetChannelState("ch-1"); st != nil {
		t.Error("expired state must read as nil")
	}
	if st := s.GetChannelState("ch-2"); st == nil {
		t.Error("fresh state must be readable")
	}
	got := s.GetMultiChannelStates([]string{"ch-1", "ch-2", "ch-3"})
	if _, ok := got["ch-1"]; ok {
		t.Error("expired entry must be excluded from multi read")
	}
	if _, ok := got["ch-2"]; !ok {
		t.Error("fresh entry must be included in multi read")
	}
	if _, ok := got["ch-3"]; ok {
		t.Error("unknown entry must be absent")
	}
	all := s.GetAllStates()
	if len(all) != 1 {
		t.Errorf("GetAllStates = %d entries, want only fresh one", len(all))
	}

	s.RemoveChannel("ch-2")
	if st := s.GetChannelState("ch-2"); st != nil {
		t.Error("removed channel must read as nil")
	}
	if s.HasDetection("ch-2", "person") {
		t.Error("HasDetection on missing channel must be false")
	}
	if n := s.GetDetectionCount("ch-2", "person"); n != 0 {
		t.Errorf("GetDetectionCount on missing channel = %d, want 0", n)
	}
}

func TestChannelStateStoreHasDetectionAndCount(t *testing.T) {
	s := NewChannelStateStore()
	s.UpdateFromInferenceResult("ch-1", &types.InferenceResult{
		Detections: []*types.Detection{{ClassName: "person", Score: 0.9}, {ClassName: "person", Score: 0.8}},
	})

	if !s.HasDetection("ch-1", "person") {
		t.Error("HasDetection true case failed")
	}
	if s.HasDetection("ch-1", "dog") {
		t.Error("HasDetection unknown class must be false")
	}
	if n := s.GetDetectionCount("ch-1", "person"); n != 2 {
		t.Errorf("GetDetectionCount = %d, want 2", n)
	}
	if n := s.GetDetectionCount("ch-1", "dog"); n != 0 {
		t.Errorf("GetDetectionCount unknown class = %d, want 0", n)
	}
}

// ─── Exporter：v1/v2 manifest 构建 ───────────────────────────────────────────

func newTestStore(t *testing.T) store.Store {
	t.Helper()
	s, err := store.NewStore(config.StoreConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func seedScenario(t *testing.T, s store.Store) *model.Scenario {
	t.Helper()
	sc := &model.Scenario{
		ID:     "sc-exp",
		Name:   "Zone Watch",
		Status: string(ScenarioStatusDraft),
		ChannelBindings: []model.ChannelBinding{
			{ChannelID: "ch-a", IsPrimary: true, Profile: "person_detect"},
			{ChannelID: "ch-b"},
		},
		SpatialAssets: []*model.SpatialAsset{
			{ID: "sa_region1", Name: "Zone A", Type: "region", Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}}},
			{ID: "sa_line1", Name: "Gate Line", Type: "line", Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 1}}},
		},
		DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
			{Name: "decoder", Enabled: true},
			{Name: "inferencer", Enabled: true, ModelKey: "yolo-m1", Params: map[string]any{"roi_ref": "sa_region1", "conf": 0.5}},
		}},
		Rules: []*model.RuleDef{
			{ID: "r1", Name: "intrusion", Enabled: true, Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{"sa_region1"}}},
			{ID: "r2", Name: "global-count", Enabled: false, ChannelID: "ch-a", Trigger: model.RuleTrigger{Event: "count"}},
		},
		Tags: []string{"builtin"},
	}
	if err := s.CreateScenario(context.Background(), sc); err != nil {
		t.Fatalf("seed scenario: %v", err)
	}
	return sc
}

func TestExporterV1DefaultsAndContracts(t *testing.T) {
	s := newTestStore(t)
	seedScenario(t, s)
	e := NewExporter(s)

	zipBytes, err := e.ExportScenario(context.Background(), "sc-exp", nil)
	if err != nil {
		t.Fatalf("ExportScenario: %v", err)
	}
	manifest := readZipManifest(t, zipBytes)

	if manifest.SchemaVersion != "1.0" {
		t.Errorf("schema_version = %q, want 1.0", manifest.SchemaVersion)
	}
	if manifest.PkgID != "com.raven.scene.zone_watch" {
		t.Errorf("PkgID default = %q, want sanitized name", manifest.PkgID)
	}
	if manifest.Version != "1.0.0" {
		t.Errorf("Version default = %q", manifest.Version)
	}
	if manifest.Name != "Zone Watch" {
		t.Errorf("Name default = %q", manifest.Name)
	}
	if manifest.Profile != "person_detect" {
		t.Errorf("Profile = %q, want first binding's profile", manifest.Profile)
	}
	if len(manifest.RequiredChannels) != 2 {
		t.Fatalf("required_channels = %d, want 2", len(manifest.RequiredChannels))
	}
	if manifest.RequiredChannels[0].Key != "CH_0" || !manifest.RequiredChannels[0].IsPrimary {
		t.Errorf("CH_0 contract wrong: %#v", manifest.RequiredChannels[0])
	}
	if len(manifest.RequiredSpatialAssets) != 2 {
		t.Fatalf("required_spatial_assets = %d, want 2", len(manifest.RequiredSpatialAssets))
	}
	if manifest.RequiredSpatialAssets[0].MinPoints != 3 {
		t.Errorf("region minPoints = %d, want 3", manifest.RequiredSpatialAssets[0].MinPoints)
	}
	if manifest.RequiredSpatialAssets[1].MinPoints != 2 {
		t.Errorf("line minPoints = %d, want 2", manifest.RequiredSpatialAssets[1].MinPoints)
	}
	if manifest.Pipeline == nil || len(manifest.Pipeline.Stages) != 2 {
		t.Fatalf("pipeline stages missing")
	}
	infer := manifest.Pipeline.Stages[1]
	if infer.ModelKey != "${MODEL_0}" {
		t.Errorf("model placeholder = %q, want ${MODEL_0}", infer.ModelKey)
	}
	if infer.Params["roi_ref"] != "${SA_0}" {
		t.Errorf("roi placeholder = %v, want ${SA_0}", infer.Params["roi_ref"])
	}
	if infer.Params["conf"] != 0.5 {
		t.Errorf("other params must be preserved, got %v", infer.Params["conf"])
	}
	if len(manifest.Rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(manifest.Rules))
	}
	if manifest.Rules[0].ID != "r1" || manifest.Rules[0].Trigger.Event != "enter_region" {
		t.Errorf("rule passthrough broken: %#v", manifest.Rules[0])
	}
}

func TestExporterV1OverridesAndSchemaFallback(t *testing.T) {
	s := newTestStore(t)
	seedScenario(t, s)
	e := NewExporter(s)

	zipBytes, err := e.ExportScenario(context.Background(), "sc-exp", &ExportOptions{
		PkgID: "com.custom.pkg", Version: "2.3.4", Name: "Custom Name",
		Description: "desc", Author: "qa", SchemaVersion: "9.9",
	})
	if err != nil {
		t.Fatalf("ExportScenario: %v", err)
	}
	manifest := readZipManifest(t, zipBytes)
	if manifest.SchemaVersion != "1.0" {
		t.Errorf("unknown schema_version must fall back to 1.0, got %q", manifest.SchemaVersion)
	}
	if manifest.PkgID != "com.custom.pkg" || manifest.Version != "2.3.4" || manifest.Name != "Custom Name" || manifest.Description != "desc" || manifest.Author != "qa" {
		t.Errorf("override fields not applied: %#v", manifest)
	}
}

func TestExporterV2DAGAndCompat(t *testing.T) {
	s := newTestStore(t)
	seedScenario(t, s)
	e := NewExporter(s)

	zipBytes, err := e.ExportScenario(context.Background(), "sc-exp", &ExportOptions{SchemaVersion: "2.0", Category: "security", Thumbnail: "thumb.png"})
	if err != nil {
		t.Fatalf("ExportScenario: %v", err)
	}
	manifest, dag := readZipManifestV2(t, zipBytes)

	if manifest.SchemaVersion != "2.0" {
		t.Errorf("schema_version = %q", manifest.SchemaVersion)
	}
	if manifest.Category != "security" || manifest.Thumbnail != "thumb.png" {
		t.Errorf("v2 extension fields not applied: %#v", manifest)
	}
	if manifest.Pipeline == nil {
		t.Error("v1 Pipeline must be preserved for fallback")
	}
	if dag == nil || len(dag.Nodes) != 2 || len(dag.Edges) != 1 {
		t.Fatalf("dag nodes/edges = %d/%d, want 2/1", len(dag.Nodes), len(dag.Edges))
	}
	n0, n1 := dag.Nodes[0], dag.Nodes[1]
	if n0.ID != "node_0" || n0.Stage != "decoder" || n0.Position.X != 0 || n0.Position.Y != 100 {
		t.Errorf("node_0 wrong: %+v", n0)
	}
	if n1.Position.X != 250 {
		t.Errorf("node_1 X = %v, want 250 (i*250 spacing)", n1.Position.X)
	}
	if dag.Edges[0].From != "node_0" || dag.Edges[0].To != "node_1" || dag.Edges[0].Label != "inferencer" {
		t.Errorf("edge wrong: %+v", dag.Edges[0])
	}
}

func TestSanitizeForPkgID(t *testing.T) {
	cases := map[string]string{
		"Zone Watch":  "zone_watch",
		"Mine--Plan!": "mine_plan",
		"  --  ":      "",
	}
	for in, want := range cases {
		if got := sanitizeForPkgID(in); got != want {
			t.Errorf("sanitizeForPkgID(%q) = %q, want %q", in, got, want)
		}
	}
}

// ─── linearPipelineToDAG（3 节点等距链）───────────────────────────────────────

func TestLinearPipelineToDAGThreeNodeChain(t *testing.T) {
	p := &model.PipelineDef{Stages: []model.PipelineStageDef{
		{Name: "decoder", Enabled: true},
		{Name: "inferencer", Enabled: true, ModelKey: "${MODEL_0}"},
		{Name: "rule_engine", Enabled: false},
	}}
	dag := linearPipelineToDAG(p)

	if len(dag.Nodes) != 3 || len(dag.Edges) != 2 {
		t.Fatalf("nodes/edges = %d/%d, want 3/2", len(dag.Nodes), len(dag.Edges))
	}
	for i, n := range dag.Nodes {
		if n.ID != "node_"+string(rune('0'+i)) {
			t.Errorf("node id = %q, want node_%d", n.ID, i)
		}
		if n.Position.X != float64(i*250) {
			t.Errorf("node %d X = %v, want %d", i, n.Position.X, i*250)
		}
	}
	if dag.Edges[0].Label != "inferencer" || dag.Edges[1].Label != "rule_engine" {
		t.Errorf("edge labels = %q/%q, want downstream stage names", dag.Edges[0].Label, dag.Edges[1].Label)
	}
}

// ─── PackageWatcher ──────────────────────────────────────────────────────────

func TestPackageWatcherStartMissingDirFails(t *testing.T) {
	s := newTestStore(t)
	pw, err := NewPackageWatcher(s, filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("NewPackageWatcher: %v", err)
	}
	defer pw.Stop()

	if err := pw.Start(context.Background()); err == nil {
		t.Error("Start on missing dir must return error (M20), got nil")
	}
}

func TestPackageWatcherStopIdempotentAndEmptyDirSyncNoop(t *testing.T) {
	s := newTestStore(t)
	dir := t.TempDir()
	pw, err := NewPackageWatcher(s, dir)
	if err != nil {
		t.Fatalf("NewPackageWatcher: %v", err)
	}

	if err := pw.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	pw.Stop()
	pw.Stop() // 幂等：重复 Close 不得 panic

	// 空目录 sync：无 manifest → no-op
	if err := pw.sync(context.Background()); err != nil {
		t.Errorf("sync on empty dir must be no-op, got %v", err)
	}
}

func TestPackageWatcherSyncImportsManifest(t *testing.T) {
	s := newTestStore(t)
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "watch-demo")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema_version":"1.0","pkg_id":"com.watch.demo","version":"1.0.0","name":"Watch Demo","required_channels":[],"required_spatial_assets":[],"required_models":[],"rules":[]}`
	if err := os.WriteFile(filepath.Join(pkgDir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	pw, err := NewPackageWatcher(s, dir)
	if err != nil {
		t.Fatalf("NewPackageWatcher: %v", err)
	}
	defer pw.Stop()
	if err := pw.sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	pkgs, err := s.ListScenePackages(context.Background())
	if err != nil {
		t.Fatalf("ListScenePackages: %v", err)
	}
	found := false
	for _, p := range pkgs {
		if p.PkgID == "com.watch.demo" {
			found = true
		}
	}
	if !found {
		t.Errorf("synced packages = %+v, want com.watch.demo", pkgs)
	}
}

func TestListSubDirsFiltersFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg-a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirs := listSubDirs(dir)
	if len(dirs) != 1 || !strings.HasSuffix(dirs[0], "pkg-a") {
		t.Errorf("listSubDirs = %v, want only pkg-a", dirs)
	}
	if listSubDirs(filepath.Join(dir, "missing")) != nil {
		t.Error("missing dir must return nil slice")
	}
}

// ─── Manager 查询入口（GetChannelRuntime 代理已另行验证）─────────────────────

func newQueryManager(t *testing.T) (*Manager, store.Store) {
	t.Helper()
	s := newTestStore(t)
	// cfg.Pipeline 必须非 nil：runtime.Start() → NewTaskPipeline → NewChannelPipeline
	// 直接解引用 resolved.Pipeline（生产装配恒为完整配置）
	m := NewManager(s, channel.NewManager(&channel.ChannelConfig{}), minimalPipelineCfg())
	m.log = logger.With()
	// ChannelStateStore 无 Close：cleanupLoop 为 10s ticker 的纯内存清理，进程退出即回收
	return m, s
}

func TestManagerRuntimeRegistryQueries(t *testing.T) {
	m, _ := newQueryManager(t)

	if got := m.GetRunningRuntimeCount(); got != 0 {
		t.Errorf("empty manager count = %d", got)
	}
	if ids := m.GetRunningRuntimeChannelIDs(); len(ids) != 0 {
		t.Errorf("empty manager ids = %v", ids)
	}
	if m.GetChannelRuntime("ch-x") != nil {
		t.Error("unregistered runtime must be nil")
	}
	if id := m.GetScenarioIDForChannel("ch-x"); id != "" {
		t.Errorf("unknown channel scenario id = %q", id)
	}
	if m.GetPipeline("ch-x") != nil {
		t.Error("unknown channel pipeline must be nil")
	}

	rt, _ := newLifecycleRuntime(t, nil)
	rt.ChannelID = "ch-run"
	rt.stateStore = m.stateStore
	rt.AttachedScenarios["sc-run"] = &ScenarioAttachment{ScenarioID: "sc-run"}
	rt.TaskPipelines["detect"] = NewTaskPipeline("detect", "ch-run", "m1", minimalPipelineCfg())
	rt.State = RuntimeStateRunning
	m.runtimes["ch-run"] = rt

	if got := m.GetRunningRuntimeCount(); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
	if ids := m.GetRunningRuntimeChannelIDs(); len(ids) != 1 || ids[0] != "ch-run" {
		t.Errorf("ids = %v, want [ch-run]", ids)
	}
	if id := m.GetScenarioIDForChannel("ch-run"); id != "sc-run" {
		t.Errorf("scenario id = %q, want sc-run", id)
	}
	if m.GetPipeline("ch-run") == nil {
		t.Error("detect pipeline proxy must return pipeline")
	}
}

func TestManagerGetStoreAndAccessors(t *testing.T) {
	m, s := newQueryManager(t)
	if m.GetStore() != s {
		t.Error("GetStore must return constructor store")
	}
	if m.GetChannelStateStore() == nil || m.GetFrameTimelineStore() == nil {
		t.Error("accessors must return initialized stores")
	}
}

func TestEnsureBuiltinScenarioIdempotentPatch(t *testing.T) {
	m, s := newQueryManager(t)
	ctx := context.Background()

	sc, err := m.EnsureBuiltinScenario(ctx, "ch-b1")
	if err != nil {
		t.Fatalf("first EnsureBuiltinScenario: %v", err)
	}
	if sc.ID != "builtin_ch-b1" {
		t.Errorf("id = %q, want builtin_ch-b1", sc.ID)
	}
	if len(sc.ChannelBindings) != 1 || sc.ChannelBindings[0].ChannelID != "ch-b1" || !sc.ChannelBindings[0].IsPrimary {
		t.Fatalf("bindings = %#v", sc.ChannelBindings)
	}
	if sc.ChannelBindings[0].Profile != "person_detect" {
		t.Errorf("default profile = %q, want person_detect (no channel record)", sc.ChannelBindings[0].Profile)
	}
	if len(sc.Tags) != 2 || sc.Tags[0] != "builtin" {
		t.Errorf("tags = %v", sc.Tags)
	}

	// 幂等：再次调用返回既有场景；空绑定被补齐；缺 DefaultPipeline 从 profile 补齐
	if err := s.SaveProfile(ctx, &model.ProfileRecord{Name: "person_detect", ModelKey: "m1", Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "inferencer", Enabled: true}}}}); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	if err := s.UpdateScenario(ctx, &model.Scenario{ID: sc.ID}); err != nil {
		t.Fatalf("clear scenario for patch path: %v", err)
	}
	sc2, err := m.EnsureBuiltinScenario(ctx, "ch-b1")
	if err != nil {
		t.Fatalf("second EnsureBuiltinScenario: %v", err)
	}
	if sc2.ID != sc.ID {
		t.Error("second call must return same scenario id")
	}
}

func TestGetScenarioStatusAggregation(t *testing.T) {
	m, s := newQueryManager(t)
	ctx := context.Background()

	if err := s.InsertChannel(ctx, &model.ChannelRecord{ID: "ch-stop", Source: "rtsp://fake", Status: "stopped"}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if err := s.InsertChannel(ctx, &model.ChannelRecord{ID: "ch-run", Source: "rtsp://fake", Status: "running"}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	sc := &model.Scenario{
		ID:     "sc-status",
		Name:   "Status Scenario",
		Status: string(ScenarioStatusActive),
		ChannelBindings: []model.ChannelBinding{
			{ChannelID: "ch-run", IsPrimary: true},
			{ChannelID: "ch-stop"},
			{ChannelID: "ch-ghost"}, // 内存/DB 均无 → unknown
		},
		Rules: []*model.RuleDef{
			{ID: "r-g", Enabled: true, Trigger: model.RuleTrigger{Event: "count"}},
			{ID: "r-c", Enabled: true, ChannelID: "ch-run", Trigger: model.RuleTrigger{Event: "enter_region"}},
		},
		Actions:         []*model.ActionDef{{ID: "a1", Type: "snapshot"}},
		SpatialAssets:   []*model.SpatialAsset{{ID: "sa1", Type: "region"}},
		DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{{Name: "decoder", Enabled: true}}},
	}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("seed scenario: %v", err)
	}

	// 挂一个 attached runtime（ch-run）：验证 deployed_channels 与 runtime 聚合
	rt, _ := newLifecycleRuntime(t, nil)
	rt.ChannelID = "ch-run"
	rt.stateStore = m.stateStore
	rt.AttachedScenarios["sc-status"] = &ScenarioAttachment{ScenarioID: "sc-status"}
	rt.TaskPipelines["detect"] = NewTaskPipeline("detect", "ch-run", "m1", minimalPipelineCfg())
	rt.State = RuntimeStateRunning
	m.runtimes["ch-run"] = rt

	status, err := m.GetScenarioStatus(ctx, "sc-status")
	if err != nil {
		t.Fatalf("GetScenarioStatus: %v", err)
	}
	if status["id"] != "sc-status" || status["name"] != "Status Scenario" {
		t.Errorf("id/name wrong: %v/%v", status["id"], status["name"])
	}
	if status["health"] != "partial" {
		t.Errorf("health = %v, want partial (1 healthy + 1 stopped)", status["health"])
	}
	if status["active_rules"] != 2 || status["rule_count"] != 2 {
		t.Errorf("active/rule count = %v/%v, want 2/2 (active scenario)", status["active_rules"], status["rule_count"])
	}
	if status["global_rule_count"] != 1 || status["channel_rule_count"] != 1 {
		t.Errorf("global/channel rules = %v/%v, want 1/1", status["global_rule_count"], status["channel_rule_count"])
	}
	if status["action_count"] != 1 || status["active_assets"] != 1 || status["roi_count"] != 1 {
		t.Errorf("action/assets/roi counts = %v/%v/%v", status["action_count"], status["active_assets"], status["roi_count"])
	}
	chans, ok := status["channels"].([]map[string]any)
	if !ok || len(chans) != 3 {
		t.Fatalf("channels = %#v, want 3", status["channels"])
	}
	if chans[0]["state"] != "running" || chans[0]["is_primary"] != true {
		t.Errorf("ch-run channel info wrong: %#v", chans[0])
	}
	if chans[2]["state"] != "unknown" || chans[2]["health"] != "unknown" {
		t.Errorf("ghost channel must be unknown: %#v", chans[2])
	}
	deployed, ok := status["deployed_channels"].([]string)
	if !ok || len(deployed) != 1 || deployed[0] != "ch-run" {
		t.Errorf("deployed_channels = %#v, want [ch-run]", status["deployed_channels"])
	}
	if status["pipeline"] == nil {
		t.Error("effective pipeline must be surfaced")
	}
	runtimeMap, ok := status["runtime"].(map[string]any)
	if !ok {
		t.Fatalf("runtime aggregate missing")
	}
	rtInfo, ok := runtimeMap["ch-run"].(map[string]any)
	if !ok {
		t.Fatalf("runtime info for ch-run missing: %#v", runtimeMap)
	}
	if rtInfo["state"] != RuntimeStateRunning {
		t.Errorf("runtime state = %v", rtInfo["state"])
	}
}

func TestGetScenarioStatusAllStoppedUnavailable(t *testing.T) {
	m, s := newQueryManager(t)
	ctx := context.Background()

	if err := s.InsertChannel(ctx, &model.ChannelRecord{ID: "ch-x1", Source: "rtsp://fake", Status: "stopped"}); err != nil {
		t.Fatal(err)
	}
	sc := &model.Scenario{
		ID: "sc-dead", Name: "Dead", Status: string(ScenarioStatusActive),
		ChannelBindings: []model.ChannelBinding{{ChannelID: "ch-x1"}},
	}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatal(err)
	}

	status, err := m.GetScenarioStatus(ctx, "sc-dead")
	if err != nil {
		t.Fatalf("GetScenarioStatus: %v", err)
	}
	if status["health"] != "unavailable" {
		t.Errorf("health = %v, want unavailable", status["health"])
	}
}

// ============================================================================
// Quick ROI 入参校验回归（2026-09-18 真实场景演示发现：空 points 曾被静默接受）
// ============================================================================

func TestAddQuickROI_InputValidation(t *testing.T) {
	m, _ := newQueryManager(t)
	ctx := context.Background()

	cases := []struct {
		name    string
		roi     QuickROIDef
		errPart string
	}{
		{"空 ID", QuickROIDef{ID: "", Type: "region", Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}}}, "roi id is required"},
		{"region 点数不足", QuickROIDef{ID: "r1", Type: "region", Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}}}, "at least 3 points"},
		{"line 点数错误", QuickROIDef{ID: "l1", Type: "line", Points: []model.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}}}, "exactly 2 points"},
		{"未知类型", QuickROIDef{ID: "x1", Type: "circle", Points: []model.Point{{X: 0, Y: 0}}}, "unsupported roi type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.AddQuickROI(ctx, "ch-validate", tc.roi)
			if err == nil || !strings.Contains(err.Error(), tc.errPart) {
				t.Fatalf("应拒绝并含 %q，got: %v", tc.errPart, err)
			}
		})
	}
}
