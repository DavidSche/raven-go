package simulation

import (
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/rules"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── ProductionRuleAdapter ────────────────────────────────────────────────
//
// ProductionRuleAdapter wraps the production rules (IntrusionRule, CountRule,
// BlacklistRule, LoiteringRule) for use in simulation. This gives a more
// realistic simulation than SimRuleEngine, including:
//   - enter_region / leave_region / dwell events (IntrusionRule)
//   - Cooldown-based intrusion re-triggering
//   - Full blacklist filtering (removes blacklisted tracks from detections)
//   - Cross-frame count tracking
//   - Potential proximity rule support (when depth provider is available)
//
// Usage: when the simulation config requests "use_production_rules=true" or
// when you want the most accurate simulation of production behavior.

// ProductionRuleAdapter 包装生产环境规则用于仿真测试。
// 它为每个 ROI 创建对应的生产规则实例，并委托 Evaluate/Cleanup 给生产实现。
type ProductionRuleAdapter struct {
	mu    sync.Mutex
	rules []core.Rule // 生产规则实例列表
}

// NewProductionRuleAdapter 从 ROI manager 创建 ProductionRuleAdapter。
// loiteringDuration 是 loitering 规则的默认停留阈值（秒）。
func NewProductionRuleAdapter(roiMgr *ROIManagerForSim, loiteringDuration float64) *ProductionRuleAdapter {
	adapter := &ProductionRuleAdapter{}
	adapter.buildRules(roiMgr, loiteringDuration)
	return adapter
}

// buildRules 遍历 ROI 并为每个 ROI 创建对应的生产规则。
// 仅在 NewProductionRuleAdapter 构造期调用，无需加锁。
func (a *ProductionRuleAdapter) buildRules(roiMgr *ROIManagerForSim, loiteringDuration float64) {
	a.rules = make([]core.Rule, 0)
	if roiMgr == nil || !roiMgr.HasRegions() {
		return
	}

	for _, roi := range roiMgr.regions {
		if !roi.Enabled || roi.Type == "" || len(roi.Polygon) < 3 {
			continue
		}

		switch roi.Type {
		case "intrusion":
			id := "sim_intrusion_" + roi.ID
			rule := rules.NewIntrusionRule(id, roi)
			a.rules = append(a.rules, rule)

		case "loitering":
			id := "sim_loitering_" + roi.ID
			dur := time.Duration(loiteringDuration) * time.Second
			if dur <= 0 {
				dur = 5 * time.Second
			}
			rule := rules.NewLoiteringRule(id, roi, dur)
			a.rules = append(a.rules, rule)

		case "count":
			id := "sim_count_" + roi.ID
			rule := rules.NewCountRule(id, roi)
			a.rules = append(a.rules, rule)

		case "blacklist":
			id := "sim_blacklist_" + roi.ID
			rule := rules.NewBlacklistRule(id, roi)
			a.rules = append(a.rules, rule)

		default:
			// 未知规则类型，跳过
			continue
		}
	}
}

// HasROIRules 如果存在至少一个 ROI 规则则返回 true。
func (a *ProductionRuleAdapter) HasROIRules() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.rules) > 0
}

// HasGlobalRules ProductionRuleAdapter 不处理全局规则，始终返回 false。
func (a *ProductionRuleAdapter) HasGlobalRules() bool                               { return false }
func (a *ProductionRuleAdapter) AttachGroup(_ string, _ []core.Rule, _ []core.Rule) {}
func (a *ProductionRuleAdapter) DetachGroup(_ string)                               {}
func (a *ProductionRuleAdapter) AddGlobalRule(_ core.Rule)                          {}

// Process 执行所有生产规则并返回过滤后的检测结果和事件列表。
//
// 与 SimRuleEngine 不同，ProductionRuleAdapter:
//   - 产生完整的 enter_region/leave_region/dwell 事件序列
//   - 支持 blacklist 过滤（移除被黑名单轨迹的检测）
//   - 使用生产规则的 cooldown/dwellInterval 参数
//   - 支持跨帧状态追踪
func (a *ProductionRuleAdapter) Process(
	detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext,
) ([]*types.Detection, []*core.RuleEvent) {
	a.mu.Lock()
	currentRules := make([]core.Rule, len(a.rules))
	copy(currentRules, a.rules)
	a.mu.Unlock()

	if len(currentRules) == 0 {
		return detections, nil
	}

	var allEvents []*core.RuleEvent
	blacklistTrackIDs := make(map[int]bool)

	// 执行所有 ROI 规则
	for _, rule := range currentRules {
		ruleEvents := rule.Evaluate(detections, frameWidth, frameHeight, ctx)
		allEvents = append(allEvents, ruleEvents...)

		// 检查 FilteringRule（如 blacklist）是否需要过滤
		if fr, ok := rule.(core.FilteringRule); ok && fr.ShouldFilter() {
			for _, evt := range ruleEvents {
				blacklistTrackIDs[evt.TrackID] = true
			}
		}
	}

	// 定期清理（每30帧一次）
	if ctx.FrameID > 0 && ctx.FrameID%30 == 0 {
		now := ctx.Timestamp
		for _, rule := range currentRules {
			rule.Cleanup(now)
		}
	}

	// 过滤 blacklist 轨迹
	filtered := make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		if !blacklistTrackIDs[det.TrackID] {
			filtered = append(filtered, det)
		}
	}

	return filtered, allEvents
}
