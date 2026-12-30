// 本文件覆盖 video_forward.go 的合并语义与 reconcile 集成路径。
//
// 范围说明：白盒构造 AttachedScenarios/TaskPipelines，验证的是 reconcile 的
// 语义契约（attach→设置 / 多场景并集 / detach→收窄 / 全清空关闭转发 / 错误跳过）。
// manager_deploy.go 中 4 处接线调用点（attach 成功、attach 回滚、detach-all、
// detach-unbound，含重启重挂载路径）是单行调用，其位置已在实施审查中逐行核实；
// 完整 DeployScenario 端到端依赖 running 运行时 + channel manager + inference 服务，
// 超出单测范围，作为已接受的限制不在此覆盖。
package scenario

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 测试辅助：最小 mock store ────────────────────────────────────────────
//
// 嵌入 nil store.Store 接口，仅覆盖 reconcile/collect 链路用到的两个方法，
// 其余方法调用会 panic（测试不应触达）。与 internal/api 的 mock 风格一致。

type videoForwardMockStore struct {
	store.Store // 嵌入接口：未覆盖方法走 nil 嵌入（panic），测试仅触达下面两个方法
	scenarios   map[string]*model.Scenario
	pkgs        []*model.ScenePackageRecord
	listPkgErr  error
	getScnErr   error
}

func (m *videoForwardMockStore) GetScenario(_ context.Context, id string) (*model.Scenario, error) {
	if m.getScnErr != nil {
		return nil, m.getScnErr
	}
	return m.scenarios[id], nil
}

func (m *videoForwardMockStore) ListScenePackages(_ context.Context) ([]*model.ScenePackageRecord, error) {
	if m.listPkgErr != nil {
		return nil, m.listPkgErr
	}
	return m.pkgs, nil
}

// newTestChannelPipeline — 构造真实 ChannelPipeline（空配置 + 空 pipeline 阶段）。
// 供 reconcile 集成测试写入白名单并读回断言。
func newTestChannelPipeline(channelID string) *pipeline.ChannelPipeline {
	return pipeline.NewChannelPipeline(channelID, &config.Config{}, config.ResolvedChannelConfig{
		Pipeline: &config.PipelineConfig{},
	})
}

// newVideoForwardTestManager — 构造 Manager + cam1 运行时（2 条 TaskPipeline：detect/depth）。
// 白盒构造：AttachedScenarios/TaskPipelines 直接填充，绕过 AttachScenario 的状态守卫
// （真实 attach 需要 running 运行时 + inference 服务，超出本测试范围）。
func newVideoForwardTestManager(mock *videoForwardMockStore) (*Manager, *ChannelRuntime) {
	rt := &ChannelRuntime{
		ChannelID:         "cam1",
		AttachedScenarios: make(map[string]*ScenarioAttachment),
		TaskPipelines: map[string]*TaskPipeline{
			"detect": {TaskType: "detect", ChannelID: "cam1", Pipeline: newTestChannelPipeline("cam1")},
			"depth":  {TaskType: "depth", ChannelID: "cam1", Pipeline: newTestChannelPipeline("cam1")},
		},
	}
	m := &Manager{
		store:    mock,
		runtimes: map[string]*ChannelRuntime{"cam1": rt},
	}
	return m, rt
}

// videoManifestJSON — 构造 v2.0 manifest JSON；video 传 nil 时不带 ui.video 字段。
func videoManifestJSON(pkgID string, video map[string]any) []byte {
	manifest := map[string]any{
		"schema_version": "2.0",
		"pkg_id":         pkgID,
		"version":        "1.0.0",
		"name":           pkgID,
	}
	if video != nil {
		manifest["ui"] = map[string]any{"video": video}
	}
	data, _ := json.Marshal(manifest)
	return data
}

func assertKeysEqual(t *testing.T, label string, got, want []string) {
	t.Helper()
	want2 := append([]string(nil), want...)
	sort.Strings(got)
	sort.Strings(want2)
	if len(got) != len(want2) {
		t.Fatalf("%s: got %v, want %v", label, got, want2)
	}
	for i := range want2 {
		if got[i] != want2[i] {
			t.Fatalf("%s: got %v, want %v", label, got, want2)
		}
	}
}

// pipelineForwardKeys — 读取运行时所有 TaskPipeline 的下行白名单（断言用）。
func pipelineForwardKeys(rt *ChannelRuntime) map[string][]string {
	out := make(map[string][]string, len(rt.TaskPipelines))
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	for name, tp := range rt.TaskPipelines {
		if tp != nil && tp.Pipeline != nil {
			out[name] = tp.Pipeline.StageDataForwardKeys()
		}
	}
	return out
}

// ─── collectVideoDataKeysForScenario：合并语义 ─────────────────────────────

func TestCollectVideoDataKeysForScenario(t *testing.T) {
	adasVideo := map[string]any{
		"layout":       "pip",
		"overlay_mode": "mixed",
		"layers":       []map[string]any{{"id": "bbox", "type": "bbox", "data_key": "detections"}},
		"pip":          map[string]any{"data_key": "depth"},
	}

	t.Run("explicit video declaration plus template union", func(t *testing.T) {
		mock := &videoForwardMockStore{
			pkgs: []*model.ScenePackageRecord{{
				PkgID:    "com.raven.scene.adas_project",
				Manifest: videoManifestJSON("com.raven.scene.adas_project", adasVideo),
			}},
		}
		m := &Manager{store: mock}
		sc := &model.Scenario{ID: "s1", Tags: []string{"from_package:com.raven.scene.adas_project"}}
		// ① 显式声明 {detections, depth} ∪ ② 模板补全 {detections, collision_warning, distance}
		assertKeysEqual(t, "union", m.collectVideoDataKeysForScenario(context.Background(), sc),
			[]string{"detections", "collision_warning", "distance", "depth"})
	})

	t.Run("no ui.video declaration → template keys only", func(t *testing.T) {
		mock := &videoForwardMockStore{
			pkgs: []*model.ScenePackageRecord{{
				PkgID:    "com.raven.scene.adas_project",
				Manifest: videoManifestJSON("com.raven.scene.adas_project", nil),
			}},
		}
		m := &Manager{store: mock}
		sc := &model.Scenario{ID: "s1", Tags: []string{"from_package:com.raven.scene.adas_project"}}
		assertKeysEqual(t, "template only", m.collectVideoDataKeysForScenario(context.Background(), sc),
			[]string{"detections", "collision_warning", "distance"})
	})

	t.Run("no from_package tag → empty", func(t *testing.T) {
		m := &Manager{store: &videoForwardMockStore{}}
		sc := &model.Scenario{ID: "s1", Tags: []string{"sports"}}
		if got := m.collectVideoDataKeysForScenario(context.Background(), sc); len(got) != 0 {
			t.Fatalf("expected empty, got %v", got)
		}
	})

	t.Run("ListScenePackages error → template keys only (graceful)", func(t *testing.T) {
		mock := &videoForwardMockStore{listPkgErr: context.DeadlineExceeded}
		m := &Manager{store: mock}
		sc := &model.Scenario{ID: "s1", Tags: []string{"from_package:com.raven.scene.adas_project"}}
		assertKeysEqual(t, "graceful", m.collectVideoDataKeysForScenario(context.Background(), sc),
			[]string{"detections", "collision_warning", "distance"})
	})

	t.Run("invalid manifest → template keys only (graceful)", func(t *testing.T) {
		mock := &videoForwardMockStore{
			pkgs: []*model.ScenePackageRecord{{
				PkgID:    "com.raven.scene.adas_project",
				Manifest: json.RawMessage(`{"schema_version": "2.0", `), // 非法 JSON
			}},
		}
		m := &Manager{store: mock}
		sc := &model.Scenario{ID: "s1", Tags: []string{"from_package:com.raven.scene.adas_project"}}
		assertKeysEqual(t, "graceful", m.collectVideoDataKeysForScenario(context.Background(), sc),
			[]string{"detections", "collision_warning", "distance"})
	})

	t.Run("package record missing from store → template keys only", func(t *testing.T) {
		mock := &videoForwardMockStore{pkgs: nil}
		m := &Manager{store: mock}
		sc := &model.Scenario{ID: "s1", Tags: []string{"from_package:com.raven.scene.adas_project"}}
		assertKeysEqual(t, "template only", m.collectVideoDataKeysForScenario(context.Background(), sc),
			[]string{"detections", "collision_warning", "distance"})
	})
}

// ─── reconcileVideoForwardKeys：attach/detach 集成路径 ────────────────────

func TestReconcileVideoForwardKeys_AttachDetach(t *testing.T) {
	mock := &videoForwardMockStore{
		scenarios: map[string]*model.Scenario{
			"sA": {ID: "sA", Tags: []string{"from_package:com.raven.scene.adas_project"}},
			"sB": {ID: "sB", Tags: []string{"from_package:com.raven.scene.road_safety_proximity"}},
		},
	}
	m, rt := newVideoForwardTestManager(mock)
	ctx := context.Background()

	// 初始：无 attach → 白名单为空（默认零回归）
	m.reconcileVideoForwardKeys(ctx, "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		if len(keys) != 0 {
			t.Fatalf("pipeline %s: initial whitelist should be empty, got %v", name, keys)
		}
	}

	// attach A（adas）→ 白名单 = adas 模板 keys
	rt.AttachedScenarios["sA"] = &ScenarioAttachment{ScenarioID: "sA"}
	m.reconcileVideoForwardKeys(ctx, "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		assertKeysEqual(t, "attach A "+name, keys, []string{"detections", "collision_warning", "distance"})
	}

	// attach B（road_safety）→ 多场景并集
	rt.AttachedScenarios["sB"] = &ScenarioAttachment{ScenarioID: "sB"}
	m.reconcileVideoForwardKeys(ctx, "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		assertKeysEqual(t, "attach A+B "+name, keys,
			[]string{"detections", "collision_warning", "distance", "proximity", "depth"})
	}

	// detach B → 收窄回 A
	delete(rt.AttachedScenarios, "sB")
	m.reconcileVideoForwardKeys(ctx, "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		assertKeysEqual(t, "detach B "+name, keys, []string{"detections", "collision_warning", "distance"})
	}

	// detach A → 清空（关闭转发）
	delete(rt.AttachedScenarios, "sA")
	m.reconcileVideoForwardKeys(ctx, "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		if len(keys) != 0 {
			t.Fatalf("pipeline %s: whitelist should be empty after detach all, got %v", name, keys)
		}
	}
}

func TestVideoForwardExcludesInternalAnomalySummaryKey(t *testing.T) {
	staleVideo := map[string]any{
		"layout":       "single",
		"overlay_mode": "mixed",
		"layers":       []map[string]any{{"id": "anomaly_heatmap", "type": "anomaly_heatmap", "data_key": "anomaly"}},
		"decor":        []map[string]any{{"id": "anomaly_score", "kind": "readout", "data_key": "anomaly"}},
	}
	mock := &videoForwardMockStore{
		scenarios: map[string]*model.Scenario{
			"sAnomaly": {ID: "sAnomaly", Tags: []string{"from_package:com.raven.scene.bottle_quality_anomaly_enhanced"}},
		},
		pkgs: []*model.ScenePackageRecord{{
			PkgID:    "com.raven.scene.bottle_quality_anomaly_enhanced",
			Manifest: videoManifestJSON("com.raven.scene.bottle_quality_anomaly_enhanced", staleVideo),
		}},
	}
	m, rt := newVideoForwardTestManager(mock)
	sc := mock.scenarios["sAnomaly"]
	assertKeysEqual(t, "collect excludes raw anomaly", m.collectVideoDataKeysForScenario(context.Background(), sc), []string{"anomaly_overlay"})

	rt.AttachedScenarios["sAnomaly"] = &ScenarioAttachment{ScenarioID: "sAnomaly"}
	m.reconcileVideoForwardKeys(context.Background(), "cam1")
	for name, keys := range pipelineForwardKeys(rt) {
		assertKeysEqual(t, "pipeline excludes raw anomaly "+name, keys, []string{"anomaly_overlay"})
	}
}

func TestReconcileVideoForwardKeys_EdgeCases(t *testing.T) {
	t.Run("unknown channel is a no-op", func(t *testing.T) {
		m, _ := newVideoForwardTestManager(&videoForwardMockStore{})
		m.reconcileVideoForwardKeys(context.Background(), "no_such_channel") // 不应 panic
	})

	t.Run("scenario missing from store is skipped", func(t *testing.T) {
		mock := &videoForwardMockStore{
			scenarios: map[string]*model.Scenario{
				"sA": {ID: "sA", Tags: []string{"from_package:com.raven.scene.adas_project"}},
			},
		}
		m, rt := newVideoForwardTestManager(mock)
		// attach 一个 store 中不存在的场景
		rt.AttachedScenarios["sGhost"] = &ScenarioAttachment{ScenarioID: "sGhost"}
		m.reconcileVideoForwardKeys(context.Background(), "cam1")
		for name, keys := range pipelineForwardKeys(rt) {
			if len(keys) != 0 {
				t.Fatalf("pipeline %s: ghost scenario should contribute nothing, got %v", name, keys)
			}
		}
	})

	t.Run("store error is skipped gracefully", func(t *testing.T) {
		mock := &videoForwardMockStore{
			scenarios: map[string]*model.Scenario{
				"sA": {ID: "sA", Tags: []string{"from_package:com.raven.scene.adas_project"}},
			},
			getScnErr: context.DeadlineExceeded,
		}
		m, rt := newVideoForwardTestManager(mock)
		rt.AttachedScenarios["sA"] = &ScenarioAttachment{ScenarioID: "sA"}
		m.reconcileVideoForwardKeys(context.Background(), "cam1")
		for name, keys := range pipelineForwardKeys(rt) {
			if len(keys) != 0 {
				t.Fatalf("pipeline %s: store error should yield empty whitelist, got %v", name, keys)
			}
		}
	})

	t.Run("no task pipelines → no-op", func(t *testing.T) {
		mock := &videoForwardMockStore{
			scenarios: map[string]*model.Scenario{
				"sA": {ID: "sA", Tags: []string{"from_package:com.raven.scene.adas_project"}},
			},
		}
		rt := &ChannelRuntime{
			ChannelID:         "cam1",
			AttachedScenarios: map[string]*ScenarioAttachment{"sA": {ScenarioID: "sA"}},
			TaskPipelines:     map[string]*TaskPipeline{},
		}
		m := &Manager{store: mock, runtimes: map[string]*ChannelRuntime{"cam1": rt}}
		m.reconcileVideoForwardKeys(context.Background(), "cam1") // 不应 panic
	})
}

// ─── 与前端同源：模板映射奇偶性（契约 JSON 驱动） ──────────────────────────
//
// 镜像表已抽为机器可读契约 contracts/video-data-key-contract.json（与
// raven-console/contracts/ 同路径文件逐项一致），本测试从契约加载并断言
// 后端模板表 == 契约集合。CI 交叉校验脚本 scripts/check_video_data_key_contract.py
// 强制两侧契约一致（方案 §7.3 前后端共建 data_key 契约）。
// 任一端漂移（漏配/多配/改 key）都会失败。

func TestVideoTemplateFrontendParity(t *testing.T) {
	// 契约 JSON：pkg_id → data_keys（与 raven-console/contracts 同源）
	data, err := os.ReadFile(filepath.Join("..", "..", "contracts", "video-data-key-contract.json"))
	if err != nil {
		t.Fatalf("read video data-key contract: %v", err)
	}
	var contract struct {
		Entries []struct {
			PkgID    string   `json:"pkg_id"`
			DataKeys []string `json:"data_keys"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatalf("parse video data-key contract: %v", err)
	}
	if len(contract.Entries) == 0 {
		t.Fatal("video data-key contract is empty")
	}

	for _, e := range contract.Entries {
		assertKeysEqual(t, "template parity "+e.PkgID, templateKeysForPkgID(e.PkgID), e.DataKeys)
	}

	// 反向覆盖：契约中的 pkg_id 必须命中每条后端规则，防后端新增规则未入契约
	// （漏配即意味着前后端契约漂移）。
	matched := make(map[int]bool, len(videoTemplateRules))
	for _, e := range contract.Entries {
		for i, rule := range videoTemplateRules {
			if rule.pattern.MatchString(e.PkgID) {
				matched[i] = true
			}
		}
	}
	for i, rule := range videoTemplateRules {
		if !matched[i] {
			t.Errorf("videoTemplateRules[%d] (%s) 未被契约表命中，请同步后端规则与契约 JSON",
				i, rule.pattern.String())
		}
	}
}
