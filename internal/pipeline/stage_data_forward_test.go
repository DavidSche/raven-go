package pipeline

import (
	"slices"
	"sort"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── forwardStageData 白盒测试 ─────────────────────────────────────────────
//
// 与 internal/scenario/video_forward_integration_test.go 形成闭环：
//   - scenario 侧验证 reconcile 把白名单正确设置到 pipeline（写侧）；
//   - 本文件验证 pipeline 按白名单把 ctx.StageData 转发到 result.StageData（读侧）。
//
// 直接构造裸 &ChannelPipeline{}（stageDataForwardKeys 为 atomic.Value，零值可用），
// 不启动任何 stage / goroutine，聚焦 forwardStageData 的语义。

func TestForwardStageData_WhitelistSubset(t *testing.T) {
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"detections", "depth"})

	ctx := &core.PipelineContext{StageData: map[string]any{
		"detections": []any{map[string]any{"x": 1}},
		"depth":      &core.DepthContext{ModelKey: "m"},
		"speed":      3.2, // 不在白名单，不得转发
	}}
	result := &types.InferenceResult{}

	p.forwardStageData(ctx, result)

	if result.StageData == nil {
		t.Fatal("expected result.StageData to be set")
	}
	if _, ok := result.StageData["detections"]; !ok {
		t.Error("whitelisted key 'detections' should be forwarded")
	}
	if _, ok := result.StageData["depth"]; !ok {
		t.Error("whitelisted key 'depth' should be forwarded")
	}
	if _, ok := result.StageData["speed"]; ok {
		t.Error("non-whitelisted key 'speed' must NOT be forwarded")
	}
	if len(result.StageData) != 2 {
		t.Errorf("expected exactly 2 forwarded keys, got %d (%v)", len(result.StageData), result.StageData)
	}
}

func TestForwardStageData_PartialMatch(t *testing.T) {
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"detections", "ghost_key"})

	ctx := &core.PipelineContext{StageData: map[string]any{
		"detections": 1,
		"other":      2,
	}}
	result := &types.InferenceResult{}

	p.forwardStageData(ctx, result)

	if _, ok := result.StageData["detections"]; !ok {
		t.Error("'detections' should be forwarded")
	}
	if _, ok := result.StageData["ghost_key"]; ok {
		t.Error("whitelisted-but-absent key must not appear in result")
	}
	if _, ok := result.StageData["other"]; ok {
		t.Error("non-whitelisted key must not be forwarded")
	}
}

func TestForwardStageData_EmptyWhitelist_EarlyReturn(t *testing.T) {
	// 默认未设置 / 显式 nil / 显式空切片 → 一律零成本早退，result.StageData 保持 nil
	setups := []struct {
		name string
		keys []string
	}{
		{"never set", nil},
		{"explicit nil", nil},
		{"empty slice", []string{}},
	}
	for _, tc := range setups {
		t.Run(tc.name, func(t *testing.T) {
			p := &ChannelPipeline{}
			if tc.name != "never set" {
				p.SetStageDataForwardKeys(tc.keys)
			}
			ctx := &core.PipelineContext{StageData: map[string]any{"detections": 1}}
			result := &types.InferenceResult{}
			p.forwardStageData(ctx, result)
			if result.StageData != nil {
				t.Errorf("result.StageData should stay nil, got %v", result.StageData)
			}
		})
	}
}

func TestForwardStageData_DisjointSets_NoForward(t *testing.T) {
	// 白名单与 StageData 均非空但零交集：循环无命中、out 为空 → result.StageData 保持 nil
	// （独立于顶部早退的第四分支：len(out) > 0 守卫）
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"whitelisted_key"})

	ctx := &core.PipelineContext{StageData: map[string]any{"other_key": 1}}
	result := &types.InferenceResult{}

	p.forwardStageData(ctx, result)

	if result.StageData != nil {
		t.Errorf("disjoint whitelist/stage data: result.StageData should stay nil, got %v", result.StageData)
	}
}

func TestForwardStageData_EmptyStageData_EarlyReturn(t *testing.T) {
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"detections"})

	// nil StageData 与空 map 均早退
	for _, sd := range []map[string]any{nil, {}} {
		ctx := &core.PipelineContext{StageData: sd}
		result := &types.InferenceResult{}
		p.forwardStageData(ctx, result)
		if result.StageData != nil {
			t.Errorf("result.StageData should stay nil for empty ctx, got %v", result.StageData)
		}
	}
}

func TestForwardStageData_ShallowCopySemantics(t *testing.T) {
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"depth"})

	shared := &core.DepthContext{ModelKey: "shared-ref"}
	ctx := &core.PipelineContext{StageData: map[string]any{"depth": shared}}
	result := &types.InferenceResult{}

	p.forwardStageData(ctx, result)

	if result.StageData == nil {
		t.Fatal("expected result.StageData to be set")
	}
	// 外壳必须新建：向 result 注入 key 不影响 ctx（两者非同一 map）
	result.StageData["injected"] = true
	if _, exists := ctx.StageData["injected"]; exists {
		t.Error("outer map must be a fresh map (浅拷贝: map 外壳新建), not shared with ctx")
	}
	got, ok := result.StageData["depth"].(*core.DepthContext)
	if !ok {
		t.Fatalf("expected *core.DepthContext value, got %T", result.StageData["depth"])
	}
	if got != shared {
		t.Error("value must be shared by reference (浅拷贝: 值引用共享), not deep-copied")
	}
	// 通过 result 修改值对象，ctx 侧可见 —— 证实引用共享而非深拷贝
	got.ModelKey = "mutated-via-result"
	if ctx.StageData["depth"].(*core.DepthContext).ModelKey != "mutated-via-result" {
		t.Error("mutation via result should be visible in ctx (reference shared)")
	}
}

func TestForwardStageData_WhitelistClear(t *testing.T) {
	p := &ChannelPipeline{}
	p.SetStageDataForwardKeys([]string{"detections"})

	ctx := &core.PipelineContext{StageData: map[string]any{"detections": 1}}
	result := &types.InferenceResult{}
	p.forwardStageData(ctx, result)
	if len(result.StageData) != 1 {
		t.Fatal("precondition: whitelist should forward before clear")
	}

	// 清空白名单（detach 全部场景后场景管理器调用）→ 转发关闭
	p.SetStageDataForwardKeys(nil)
	result2 := &types.InferenceResult{}
	p.forwardStageData(ctx, result2)
	if result2.StageData != nil {
		t.Errorf("whitelist cleared: result.StageData should stay nil, got %v", result2.StageData)
	}
}

// ─── StageDataForwardKeys getter（与 scenario 集成测试共享的读侧接口）────────

func TestStageDataForwardKeys_GetterSetter(t *testing.T) {
	p := &ChannelPipeline{}

	if got := p.StageDataForwardKeys(); len(got) != 0 {
		t.Errorf("fresh pipeline should return empty keys, got %v", got)
	}

	keys := []string{"depth", "detections"}
	p.SetStageDataForwardKeys(keys)
	got := p.StageDataForwardKeys()
	sort.Strings(got)
	want := append([]string(nil), keys...)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// 返回切片为副本：修改返回值不影响内部状态
	got[0] = "mutated"
	if again := p.StageDataForwardKeys(); slices.Contains(again, "mutated") {
		t.Error("mutating returned slice must not affect internal whitelist")
	}
}
