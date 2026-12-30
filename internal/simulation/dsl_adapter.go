package simulation

import (
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── SimROIProvider ──────────────────────────────────────────────────────
//
// SimROIProvider 实现 dsl.ROIProvider 接口，委托给 ROIManagerForSim。
// 使生产 DSL 规则（dsl.NewDSLRule）可以在仿真环境中正常运行。

// SimROIProvider 包装 ROIManagerForSim 以实现 dsl.ROIProvider。
type SimROIProvider struct {
	mgr *ROIManagerForSim
}

// NewSimROIProvider 创建 SimROIProvider。
func NewSimROIProvider(mgr *ROIManagerForSim) *SimROIProvider {
	return &SimROIProvider{mgr: mgr}
}

// GetAllRegionsAsROIRegion 返回所有 ROI 区域（实现 dsl.ROIProvider）。
func (p *SimROIProvider) GetAllRegionsAsROIRegion() []dsl.ROIRegion {
	if p.mgr == nil {
		return nil
	}
	regions := make([]dsl.ROIRegion, 0, len(p.mgr.regions))
	for _, roi := range p.mgr.regions {
		regions = append(regions, &dsl.SimpleROIRegion{
			ID:      roi.ID,
			Name:    roi.Name,
			Enabled: roi.Enabled,
		})
	}
	return regions
}

// GetAllLinesAsROILine 返回所有线（仿真环境中无 line，返回空）。
func (p *SimROIProvider) GetAllLinesAsROILine() []dsl.ROILine {
	return nil
}

// IsPointInROI 判断归一化坐标点是否在指定 ROI 内。
func (p *SimROIProvider) IsPointInROI(normX, normY float64, roiID string) bool {
	if p.mgr == nil {
		return false
	}
	roi := p.mgr.GetRegion(roiID)
	if roi == nil || len(roi.Polygon) < 3 {
		return false
	}
	// 使用 spatial.PointInPolygon 检查
	return pointInPolygon(normX, normY, roi.Polygon)
}

// GetRegionName 返回 ROI 名称。
func (p *SimROIProvider) GetRegionName(roiID string) string {
	if p.mgr == nil {
		return ""
	}
	roi := p.mgr.GetRegion(roiID)
	if roi == nil {
		return ""
	}
	return roi.Name
}

// ─── pointInPolygon 射线法判断点在多边形内 ──────────────────────────────
// 与 production rules.IsDetectionInROI 相同的算法，但不需要导入 spatial 包。

func pointInPolygon(normX, normY float64, polygon []image.Point) bool {
	if len(polygon) < 3 {
		return false
	}
	n := len(polygon)
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		xi := float64(polygon[i].X) / 10000
		yi := float64(polygon[i].Y) / 10000
		xj := float64(polygon[j].X) / 10000
		yj := float64(polygon[j].Y) / 10000

		if ((yi > normY) != (yj > normY)) &&
			(normX < (xj-xi)*(normY-yi)/(yj-yi)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// ─── SimDSLAdapter ──────────────────────────────────────────────────────
//
// SimDSLAdapter 将生产 DSL 规则（dsl.DSLRule）包装为 core.Rule，
// 使 DSL 规则可以在仿真 Pipeline 中运行。
//
// 与 production DSLRuleAdapter 的区别：
//   - 使用 SimROIProvider 替代生产 ROIManager
//   - 不依赖 TimelineStore（仿真环境无帧历史）
//   - 不支持需要时序查询的动作（如 webhook/snapshot 的帧保存）

// SimDSLAdapter 实现 core.Rule 接口，包装生产 DSL 规则。
type SimDSLAdapter struct {
	rule *dsl.DSLRule
}

// NewSimDSLAdapter 从 DSLRuleDef 创建 SimDSLAdapter。
// def 是 DSL 规则定义（JSON 结构）。
// roiMgr 提供 ROI 数据。
func NewSimDSLAdapter(def *dsl.DSLRuleDef, roiMgr *ROIManagerForSim) (*SimDSLAdapter, error) {
	provider := NewSimROIProvider(roiMgr)
	dslRule, err := dsl.NewDSLRule(def, provider)
	if err != nil {
		return nil, fmt.Errorf("failed to create DSL rule '%s': %w", def.ID, err)
	}
	return &SimDSLAdapter{rule: dslRule}, nil
}

// ─── 配置解析辅助函数 ───────────────────────────────────────────────────

func parseTriggerFromMap(m map[string]any) dsl.Trigger {
	t := dsl.Trigger{}
	if v, ok := m["event"]; ok {
		if s, ok := v.(string); ok {
			t.Event = s
		}
	}
	if v, ok := m["roi_refs"]; ok {
		if arr, ok := v.([]any); ok {
			t.RoiRefs = make([]string, 0, len(arr))
			for _, ref := range arr {
				if s, ok := ref.(string); ok {
					t.RoiRefs = append(t.RoiRefs, s)
				}
			}
		}
	}
	if v, ok := m["dwell_threshold"]; ok {
		if f, ok := toFloat64(v); ok {
			t.DwellThreshold = f
		}
	}
	if v, ok := m["count_operator"]; ok {
		if s, ok := v.(string); ok {
			t.CountOperator = s
		}
	}
	if v, ok := m["count_value"]; ok {
		if f, ok := toFloat64(v); ok {
			t.CountValue = f
		}
	}
	return t
}

func parseConditionFromMap(m map[string]any) dsl.Condition {
	c := dsl.Condition{}
	if v, ok := m["fact"]; ok {
		if s, ok := v.(string); ok {
			c.Fact = s
		}
	}
	if v, ok := m["operator"]; ok {
		if s, ok := v.(string); ok {
			c.Operator = s
		}
	}
	c.Value = m["value"]
	if v, ok := m["roi_refs"]; ok {
		if arr, ok := v.([]any); ok {
			for _, ref := range arr {
				if s, ok := ref.(string); ok {
					c.RoiRefs = append(c.RoiRefs, s)
				}
			}
		}
	}

	if allArr, ok := m["all"].([]any); ok {
		for _, item := range allArr {
			if itemMap, ok := item.(map[string]any); ok {
				c.All = append(c.All, parseConditionFromMap(itemMap))
			}
		}
	}
	if anyArr, ok := m["any"].([]any); ok {
		for _, item := range anyArr {
			if itemMap, ok := item.(map[string]any); ok {
				c.Any = append(c.Any, parseConditionFromMap(itemMap))
			}
		}
	}
	return c
}

func parseActionsFromArray(arr []any) []dsl.Action {
	actions := make([]dsl.Action, 0, len(arr))
	for _, item := range arr {
		if actionMap, ok := item.(map[string]any); ok {
			a := dsl.Action{}
			if v, ok := actionMap["action"]; ok {
				if s, ok := v.(string); ok {
					a.Action = s
				}
			}
			if params, ok := actionMap["params"].(map[string]any); ok {
				a.Params = params
			}
			actions = append(actions, a)
		}
	}
	return actions
}

func parseAggregateFromMap(m map[string]any) *dsl.Aggregate {
	return &dsl.Aggregate{
		Type:      getString(m, "type"),
		WindowSec: int(getFloat64(m, "window_sec")),
		GroupBy:   getString(m, "group_by"),
	}
}

func parseHavingFromMap(m map[string]any) *dsl.HavingCondition {
	return &dsl.HavingCondition{
		Operator: getString(m, "operator"),
		Value:    getFloat64(m, "value"),
	}
}

func getString(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func getFloat64(m map[string]any, key string) float64 {
	if v, ok := m[key]; ok {
		if f, ok := toFloat64(v); ok {
			return f
		}
	}
	return 0
}

// ─── core.Rule 接口实现 ────────────────────────────────────────────────

func (a *SimDSLAdapter) ID() string   { return a.rule.ID() }
func (a *SimDSLAdapter) Type() string { return "dsl" }

func (a *SimDSLAdapter) Evaluate(
	detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext,
) []*core.RuleEvent {
	dslCtx := &dsl.RuleContext{
		ChannelID: ctx.ChannelID,
		FrameID:   ctx.FrameID,
		StreamPTS: ctx.StreamPTS,
		Frame:     ctx.Frame,
		Timestamp: ctx.Timestamp,
		// TimelineStore is nil in simulation — DSL rules that require
		// temporal queries (like cross_line) degrade gracefully.
	}

	dslEvents := a.rule.Evaluate(detections, frameWidth, frameHeight, dslCtx)
	if len(dslEvents) == 0 {
		return nil
	}

	events := make([]*core.RuleEvent, 0, len(dslEvents))
	for _, de := range dslEvents {
		var roi *types.ROI
		if de.ROI != nil {
			roi = &types.ROI{
				ID:      de.ROI.GetID(),
				Name:    de.ROI.GetName(),
				Enabled: de.ROI.GetEnabled(),
			}
		}
		events = append(events, &core.RuleEvent{
			EventType:  de.EventType,
			ROI:        roi,
			Detection:  de.Detection,
			TrackID:    de.TrackID,
			Duration:   de.Duration,
			Attributes: de.Attributes,
		})
	}
	return events
}

func (a *SimDSLAdapter) Cleanup(now time.Time) {
	a.rule.Cleanup(now)
}
