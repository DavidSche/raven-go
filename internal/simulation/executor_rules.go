package simulation

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/rules"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── SimRuleEngine ─────────────────────────────────────────────────────────

// SimRuleEngineState 跟踪单条轨迹的单帧状态（用于 count/blacklist 跨帧追踪）。
type SimRuleEngineState struct {
	IsInside     bool
	LastSeenTime time.Time
}

// SimRuleEngine 仿真规则引擎，支持 intrusion/loitering/count/blacklist 规则类型。
type SimRuleEngine struct {
	roiMgr             *ROIManagerForSim
	loiteringDuration  float64                        // seconds, from stage params
	areaRatioThreshold float64                        // 0 = disabled (center-point check); >0 = intersection area / box area ≥ threshold
	states             map[string]*SimRuleEngineState // "trackID_roiID" -> state (跨帧跟踪)
}

func NewSimRuleEngine(roiMgr *ROIManagerForSim, loiteringDuration float64, areaRatioThreshold float64) *SimRuleEngine {
	return &SimRuleEngine{
		roiMgr:             roiMgr,
		loiteringDuration:  loiteringDuration,
		areaRatioThreshold: areaRatioThreshold,
		states:             make(map[string]*SimRuleEngineState),
	}
}

func (s *SimRuleEngine) HasROIRules() bool                                  { return s.roiMgr != nil && s.roiMgr.HasRegions() }
func (s *SimRuleEngine) HasGlobalRules() bool                               { return false }
func (s *SimRuleEngine) AttachGroup(_ string, _ []core.Rule, _ []core.Rule) {}
func (s *SimRuleEngine) DetachGroup(_ string)                               {}
func (s *SimRuleEngine) AddGlobalRule(_ core.Rule)                          {}

func (s *SimRuleEngine) Process(
	detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext,
) ([]*types.Detection, []*core.RuleEvent) {
	if s.roiMgr == nil || !s.roiMgr.HasRegions() {
		return detections, nil
	}

	var events []*core.RuleEvent
	blacklistTrackIDs := make(map[int]bool)

	// 按 ROI 和轨迹更新状态
	now := ctx.Timestamp
	for _, roi := range s.roiMgr.regions {
		if !roi.Enabled || roi.Type == "" || len(roi.Polygon) < 3 {
			continue
		}

		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}

			// ROI 判断：支持两种模式
			//   1) 中心点包含判断（默认，areaRatioThreshold == 0）
			//   2) 交叉面积占比判断（areaRatioThreshold > 0）
			var inROI bool
			var areaRatio float64
			if s.areaRatioThreshold > 0 {
				areaRatio = calcBoxROIIntersectionRatio(det, roi, frameWidth, frameHeight)
				inROI = areaRatio >= s.areaRatioThreshold
			} else {
				inROI = rules.IsDetectionInROI(det, roi, frameWidth, frameHeight)
			}

			stateKey := fmt.Sprintf("%d_%s", det.TrackID, roi.ID)
			state, exists := s.states[stateKey]
			if !exists {
				state = &SimRuleEngineState{
					IsInside:     inROI,
					LastSeenTime: now,
				}
				s.states[stateKey] = state
			} else {
				state.IsInside = inROI
				state.LastSeenTime = now
			}

			if !inROI {
				continue
			}

			var attrs map[string]any

			switch roi.Type {
			case "intrusion", "zone":
				// intrusion/zone: 检测物在区域内触发事件
				attrs = s.buildAreaRatioAttrs(areaRatio)
				events = append(events, &core.RuleEvent{
					EventType:  roi.Type, // 使用 roi.Type 作为事件类型（保持向后兼容）
					ROI:        roi,
					Detection:  det,
					TrackID:    det.TrackID,
					Attributes: attrs,
				})

			case "loitering":
				attrs = s.buildAreaRatioAttrs(areaRatio)
				if s.loiteringDuration > 0 {
					if attrs == nil {
						attrs = make(map[string]any)
					}
					attrs["duration"] = s.loiteringDuration
				}
				events = append(events, &core.RuleEvent{
					EventType:  "loitering",
					ROI:        roi,
					Detection:  det,
					TrackID:    det.TrackID,
					Attributes: attrs,
				})

			case "count":
				// count 规则在遍历完所有 detections 后统一生成计数事件

			case "blacklist":
				blacklistTrackIDs[det.TrackID] = true
				events = append(events, &core.RuleEvent{
					EventType: "blacklist",
					ROI:       roi,
					Detection: det,
					TrackID:   det.TrackID,
				})

			default:
				// 未知类型：作为通用区域事件触发
				attrs = s.buildAreaRatioAttrs(areaRatio)
				events = append(events, &core.RuleEvent{
					EventType:  roi.Type,
					ROI:        roi,
					Detection:  det,
					TrackID:    det.TrackID,
					Attributes: attrs,
				})
			}
		}

		// 对 count 类型的 ROI，在遍历完所有 detections 后统计
		if roi.Type == "count" {
			count := 0
			for _, det := range detections {
				if det.TrackID <= 0 {
					continue
				}
				stateKey := fmt.Sprintf("%d_%s", det.TrackID, roi.ID)
				if state, ok := s.states[stateKey]; ok && state.IsInside {
					count++
				}
			}
			if count > 0 {
				events = append(events, &core.RuleEvent{
					EventType:  "count",
					ROI:        roi,
					Attributes: map[string]any{"count": count},
				})
			}
		}
	}

	// 清理过期状态（超过2秒未见的轨迹）
	for key, state := range s.states {
		if now.Sub(state.LastSeenTime) > 2*time.Second {
			delete(s.states, key)
		}
	}

	// 过滤 blacklist 轨迹
	filtered := make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		if !blacklistTrackIDs[det.TrackID] {
			filtered = append(filtered, det)
		}
	}

	return filtered, events
}

// buildAreaRatioAttrs 当 area_ratio_threshold > 0 时生成 area_ratio 属性。
func (s *SimRuleEngine) buildAreaRatioAttrs(areaRatio float64) map[string]any {
	if s.areaRatioThreshold <= 0 || areaRatio <= 0 {
		return nil
	}
	return map[string]any{
		"area_ratio": math.Round(areaRatio*10000) / 100, // %, 2 decimal
	}
}

// ─── ROIManagerForSim ──────────────────────────────────────────────────────

type ROIManagerForSim struct {
	regions map[string]*types.ROI
}

func NewROIManagerForSim() *ROIManagerForSim {
	return &ROIManagerForSim{regions: make(map[string]*types.ROI)}
}

func (m *ROIManagerForSim) AddFromMap(polyMap map[string]any) {
	id, _ := polyMap["id"].(string)
	if id == "" {
		return
	}
	name, _ := polyMap["name"].(string)
	rule, _ := polyMap["rule"].(string)

	roi := &types.ROI{
		ID:      id,
		Name:    name,
		Type:    rule,
		Enabled: true,
	}

	// Parse polygon points (normalized 0-1, same convention as production ROIManager.SetPolygons)
	if pointsRaw, ok := polyMap["points"].([]any); ok {
		polygon := make([]image.Point, 0, len(pointsRaw))
		for _, ptRaw := range pointsRaw {
			if ptArr, ok := ptRaw.([]any); ok && len(ptArr) >= 2 {
				x, _ := toFloat64(ptArr[0])
				y, _ := toFloat64(ptArr[1])
				polygon = append(polygon, image.Point{
					X: int(x * 10000),
					Y: int(y * 10000),
				})
			}
		}
		if len(polygon) >= 3 {
			roi.Polygon = polygon
		}
	}

	m.regions[id] = roi
}

func (m *ROIManagerForSim) HasRegions() bool               { return len(m.regions) > 0 }
func (m *ROIManagerForSim) GetRegion(id string) *types.ROI { return m.regions[id] }

// ─── CompositeRuleEngine ──────────────────────────────────────────────────

// CompositeRuleEngine 组合多个 RuleEvaluator 实例，按顺序逐一执行。
// 支持将 SimRuleEngine/ProductionRuleAdapter 与 DSL 规则适配器组合使用。
type CompositeRuleEngine struct {
	evaluators []core.RuleEvaluator
}

// NewCompositeRuleEngine 创建 CompositeRuleEngine。
func NewCompositeRuleEngine(evaluators ...core.RuleEvaluator) *CompositeRuleEngine {
	// 过滤 nil
	filtered := make([]core.RuleEvaluator, 0, len(evaluators))
	for _, e := range evaluators {
		if e != nil {
			filtered = append(filtered, e)
		}
	}
	return &CompositeRuleEngine{evaluators: filtered}
}

func (c *CompositeRuleEngine) HasROIRules() bool {
	for _, e := range c.evaluators {
		if e.HasROIRules() {
			return true
		}
	}
	return false
}

func (c *CompositeRuleEngine) HasGlobalRules() bool {
	for _, e := range c.evaluators {
		if e.HasGlobalRules() {
			return true
		}
	}
	return false
}

func (c *CompositeRuleEngine) AttachGroup(_ string, _ []core.Rule, _ []core.Rule) {}
func (c *CompositeRuleEngine) DetachGroup(_ string)                               {}
func (c *CompositeRuleEngine) AddGlobalRule(_ core.Rule)                          {}

func (c *CompositeRuleEngine) Process(
	detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext,
) ([]*types.Detection, []*core.RuleEvent) {
	result := detections
	var allEvents []*core.RuleEvent

	for _, e := range c.evaluators {
		filtered, events := e.Process(result, frameWidth, frameHeight, ctx)
		result = filtered
		allEvents = append(allEvents, events...)
	}

	return result, allEvents
}

// ─── SimDSLRuleEngine ───────────────────────────────────────────────────

// SimDSLRuleEngine 包装多个 core.Rule（如 SimDSLAdapter），作为 RuleEvaluator。
// 用于在 buildRuleEngine 中组合 DSL 规则和传统的 SimRuleEngine。
type SimDSLRuleEngine struct {
	rules []core.Rule
}

func NewSimDSLRuleEngine(rules []core.Rule) *SimDSLRuleEngine {
	return &SimDSLRuleEngine{rules: rules}
}

func (e *SimDSLRuleEngine) HasROIRules() bool                                  { return len(e.rules) > 0 }
func (e *SimDSLRuleEngine) HasGlobalRules() bool                               { return false }
func (e *SimDSLRuleEngine) AttachGroup(_ string, _ []core.Rule, _ []core.Rule) {}
func (e *SimDSLRuleEngine) DetachGroup(_ string)                               {}
func (e *SimDSLRuleEngine) AddGlobalRule(_ core.Rule)                          {}

func (e *SimDSLRuleEngine) Process(
	detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext,
) ([]*types.Detection, []*core.RuleEvent) {
	if len(e.rules) == 0 {
		return detections, nil
	}

	var allEvents []*core.RuleEvent
	blacklistTrackIDs := make(map[int]bool)

	for _, rule := range e.rules {
		evts := rule.Evaluate(detections, frameWidth, frameHeight, ctx)
		allEvents = append(allEvents, evts...)

		if fr, ok := rule.(core.FilteringRule); ok && fr.ShouldFilter() {
			for _, evt := range evts {
				blacklistTrackIDs[evt.TrackID] = true
			}
		}
	}

	// 定期清理：多帧模式每 30 帧清理，单帧模式（FrameID 不变）每帧都清理
	shouldCleanup := ctx.FrameID%30 == 0
	if !shouldCleanup && ctx.FrameID <= 1 {
		shouldCleanup = true
	}
	if shouldCleanup {
		now := ctx.Timestamp
		for _, rule := range e.rules {
			rule.Cleanup(now)
		}
	}

	// 过滤 blacklist
	filtered := make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		if !blacklistTrackIDs[det.TrackID] {
			filtered = append(filtered, det)
		}
	}

	return filtered, allEvents
}
