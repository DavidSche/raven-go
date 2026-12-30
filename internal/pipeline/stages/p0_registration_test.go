package stages

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// TestP0NewStagesRegistered 验证 P0 新增的 dwell_time 和 collision_warning Stage
// 已通过 init() 自注册到 ComponentRegistry。
//
// 这是 Phase 1（P0）落地的注册完整性校验：
//   - dwell_time Stage：驻留时间计算（DataDwellTime）
//   - collision_warning Stage：碰撞预警（DataCollisionWarning）
func TestP0NewStagesRegistered(t *testing.T) {
	t.Run("dwell_time stage registered", func(t *testing.T) {
		desc, ok := core.GetComponent(core.ComponentStage, core.StageDwellTime)
		if !ok {
			t.Fatalf("stage %q not registered in ComponentRegistry", core.StageDwellTime)
		}
		if desc.Name != core.StageDwellTime {
			t.Errorf("descriptor.Name = %q, want %q", desc.Name, core.StageDwellTime)
		}
		if desc.Label == "" {
			t.Error("descriptor.Label is empty")
		}
		// 校验 ProvidesData 包含 DataDwellTime
		found := false
		for _, dk := range desc.ProvidesData {
			if dk == core.DataDwellTime {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("descriptor.ProvidesData does not contain %q", core.DataDwellTime)
		}
		t.Logf("✓ dwell_time registered: label=%q, provides=%v", desc.Label, desc.ProvidesData)
	})

	t.Run("collision_warning stage registered", func(t *testing.T) {
		desc, ok := core.GetComponent(core.ComponentStage, core.StageCollisionWarning)
		if !ok {
			t.Fatalf("stage %q not registered in ComponentRegistry", core.StageCollisionWarning)
		}
		if desc.Name != core.StageCollisionWarning {
			t.Errorf("descriptor.Name = %q, want %q", desc.Name, core.StageCollisionWarning)
		}
		if desc.Label == "" {
			t.Error("descriptor.Label is empty")
		}
		// 校验 ProvidesData 包含 DataCollisionWarning
		found := false
		for _, dk := range desc.ProvidesData {
			if dk == core.DataCollisionWarning {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("descriptor.ProvidesData does not contain %q", core.DataCollisionWarning)
		}
		t.Logf("✓ collision_warning registered: label=%q, provides=%v", desc.Label, desc.ProvidesData)
	})

	t.Run("new stages have factories", func(t *testing.T) {
		for _, stageName := range []string{core.StageDwellTime, core.StageCollisionWarning} {
			factory, ok := core.GetComponentStageFactory(stageName)
			if !ok {
				t.Errorf("factory for stage %q not found", stageName)
				continue
			}
			if factory == nil {
				t.Errorf("factory for stage %q is nil", stageName)
			}
		}
		t.Log("✓ both new stages have non-nil factories")
	})
}
