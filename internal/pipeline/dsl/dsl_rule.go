package dsl

import (
	"fmt"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// M9: EvalContext 对象池，避免每帧 Evaluate 时重复分配 EvalContext + RegionCounts map。
// 安全性：EvalContext 在 Evaluate 返回前所有 RuleEvent 已构造完毕，
// RuleEvent 仅在构造时读取 EvalContext 数据（如 count 值），不持有 EvalContext 引用，
// 因此归还后由其他 Evaluate 调用复用不会导致 use-after-return。
var evalCtxPool = sync.Pool{
	New: func() any {
		return &EvalContext{
			RegionCounts: make(map[string]int),
		}
	},
}

// ─── m17: Trigger Builder 注册表 ──────────────────────────────────────────
// 替代原 switch/case 硬编码，新 trigger 类型只需调用 registerTriggerBuilder 注册。
type triggerBuilder func(t *Trigger) *FactCondition

var triggerBuilders = map[string]triggerBuilder{
	"dwell":        buildDwellTrigger,
	"dwell_time":   buildDwellTrigger,
	"region_count": buildRegionCountTrigger,
}

// buildDwellTrigger 构建 dwell_time 触发条件：停留时长 >= 阈值。
func buildDwellTrigger(t *Trigger) *FactCondition {
	triggerValue := make([]any, 0, len(t.RoiRefs))
	for _, roiRef := range t.RoiRefs {
		triggerValue = append(triggerValue, roiRef)
	}
	dwellSec := t.DwellThreshold
	if dwellSec <= 0 {
		dwellSec = 5
	}
	return &FactCondition{
		Fact:     "dwell_time",
		Operator: ">=",
		Value:    dwellSec,
		RoiRefs:  triggerValue,
	}
}

// buildRegionCountTrigger 构建 region_count 触发条件：区域计数 op 阈值。
// 历史缺陷：{event: region_count} 经 buildDefaultTrigger 生成 count == [roi...]，
// toFloat64 对列表退化为 0 → 实际语义变成 "区域为空时触发"（假阳性）。
// 新语义：CountOperator/CountValue 下发比较（默认 count >= 1），
// Value 承载阈值供事件透出。
func buildRegionCountTrigger(t *Trigger) *FactCondition {
	triggerValue := make([]any, 0, len(t.RoiRefs))
	for _, roiRef := range t.RoiRefs {
		triggerValue = append(triggerValue, roiRef)
	}
	op := t.CountOperator
	if op == "" {
		op = "ge"
	}
	threshold := t.CountValue
	if threshold <= 0 {
		threshold = 1
	}
	return &FactCondition{
		Fact:     "region_count",
		Operator: op,
		Value:    threshold,
		RoiRefs:  triggerValue,
	}
}

// buildDefaultTrigger 构建通用触发条件：事件 == ROI 引用列表。
func buildDefaultTrigger(t *Trigger) *FactCondition {
	triggerValue := make([]any, 0, len(t.RoiRefs))
	for _, roiRef := range t.RoiRefs {
		triggerValue = append(triggerValue, roiRef)
	}
	return &FactCondition{
		Fact:     t.Event,
		Operator: "==",
		Value:    triggerValue,
		RoiRefs:  triggerValue,
	}
}

type DSLRule struct {
	mu            sync.RWMutex
	id            string
	name          string
	enabled       bool
	dwellTimeMode string
	trigger       *FactCondition
	condition     ConditionEvaluator
	aggregate     *AggregateExecutor
	having        *HavingCondition
	actions       []ActionExecutor
	states        map[int]*DSLObjectState
	roiMgr        ROIProvider

	// Cumulative counts per (key, regionID) pair
	cumulativeCounts map[string]int
	// Cumulative direction counts per key and direction (forward/backward)
	cumulativeDirectionCounts map[string]map[string]int // key -> direction -> count
	// Tracks which TrackIDs have already been counted per regionID, to avoid double-counting
	countedTracks map[string]map[int]bool // regionID -> set of trackIDs
	// Tracks the direction of each already-counted TrackID per regionID
	countedTrackDirs map[string]map[int]string // regionID -> trackID -> direction
}

func NewDSLRule(def *DSLRuleDef, roiMgr ROIProvider) (*DSLRule, error) {
	var trigger *FactCondition
	if def.Trigger.Event != "" {
		// m17: 注册表模式替代 switch/case 硬编码，新 trigger 类型只需 registerTriggerBuilder。
		builder, ok := triggerBuilders[def.Trigger.Event]
		if !ok {
			builder = buildDefaultTrigger
		}
		trigger = builder(&def.Trigger)
	} else {
		trigger = extractTriggerFromWhen(def.When)
	}

	filterWhen := removeTriggerFromWhen(def.When, trigger)

	var condition ConditionEvaluator
	if filterWhen.IsLeaf() || len(filterWhen.All) > 0 || len(filterWhen.Any) > 0 {
		var err error
		condition, err = ParseCondition(filterWhen)
		if err != nil {
			return nil, fmt.Errorf("parse condition failed: %w", err)
		}
	}

	actions := make([]ActionExecutor, 0, len(def.Then))
	for i, a := range def.Then {
		executor, err := ParseActionExecutor(a)
		if err != nil {
			return nil, fmt.Errorf("parse action[%d] failed: %w", i, err)
		}
		setActionRuleID(executor, def.ID)
		actions = append(actions, executor)
	}

	var aggExecutor *AggregateExecutor
	if def.Aggregate != nil {
		aggExecutor = NewAggregateExecutor(def.Aggregate)
	}

	dwellTimeMode := "continuous"
	if def.DwellTimeMode != "" {
		dwellTimeMode = def.DwellTimeMode
	}

	logger.Infow("DSL rule created",
		"id", def.ID,
		"name", def.Name,
		"enabled", def.Enabled,
		"triggerEvent", def.Trigger.Event,
		"triggerRoiRefs", def.Trigger.RoiRefs,
		"triggerFact", func() string {
			if trigger != nil {
				return trigger.Fact
			}
			return ""
		}(),
		"triggerValue", func() any {
			if trigger != nil {
				return trigger.Value
			}
			return nil
		}(),
		"hasCondition", condition != nil,
		"actionCount", len(actions),
	)

	return &DSLRule{
		id:                        def.ID,
		name:                      def.Name,
		enabled:                   def.Enabled,
		dwellTimeMode:             dwellTimeMode,
		trigger:                   trigger,
		condition:                 condition,
		aggregate:                 aggExecutor,
		having:                    def.Having,
		actions:                   actions,
		states:                    make(map[int]*DSLObjectState),
		roiMgr:                    roiMgr,
		cumulativeCounts:          make(map[string]int),
		cumulativeDirectionCounts: make(map[string]map[string]int),
		countedTracks:             make(map[string]map[int]bool),
		countedTrackDirs:          make(map[string]map[int]string),
	}, nil
}

func (r *DSLRule) ID() string   { return r.id }
func (r *DSLRule) Type() string { return "dsl" }
func (r *DSLRule) Name() string { return r.name }

// AddCumulativeCount increments the cumulative count for the given key and returns the new total
func (r *DSLRule) AddCumulativeCount(key string, delta int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cumulativeCounts[key] += delta
	return r.cumulativeCounts[key]
}

// GetCumulativeCount returns the cumulative count for the given key
func (r *DSLRule) GetCumulativeCount(key string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cumulativeCounts[key]
}

func (r *DSLRule) isDisappearTrigger() bool {
	return r.trigger != nil && r.trigger.Fact == "object_disappear"
}

func (r *DSLRule) Evaluate(detections []*types.Detection, frameWidth, frameHeight int, ctx *RuleContext) []*RuleEvent {
	if !r.enabled {
		return nil
	}

	// M9: 从对象池获取 EvalContext，避免每帧分配
	evalCtx := evalCtxPool.Get().(*EvalContext)
	// 清理上一轮残留的 RegionCounts
	for k := range evalCtx.RegionCounts {
		delete(evalCtx.RegionCounts, k)
	}
	evalCtx.FrameWidth = frameWidth
	evalCtx.FrameHeight = frameHeight
	evalCtx.Frame = ctx.Frame
	evalCtx.ChannelID = ctx.ChannelID
	evalCtx.ROIMgr = r.roiMgr
	evalCtx.Timestamp = ctx.Timestamp
	evalCtx.Detections = detections
	evalCtx.CumulativeCounts = r.cumulativeCounts
	evalCtx.CumulativeDirectionCounts = r.cumulativeDirectionCounts
	evalCtx.CountedTracks = r.countedTracks
	evalCtx.CountedTrackDirs = r.countedTrackDirs
	defer func() {
		// 清除引用避免内存泄漏，然后归还到对象池
		evalCtx.Detections = nil
		evalCtx.Frame = nil
		evalCtx.AggResult = nil
		evalCtx.CumulativeCounts = nil
		evalCtx.CumulativeDirectionCounts = nil
		evalCtx.CountedTracks = nil
		evalCtx.CountedTrackDirs = nil
		evalCtxPool.Put(evalCtx)
	}()

	var events []*RuleEvent

	if r.aggregate != nil {
		matchedDets := r.collectMatchedDetections(detections, frameWidth, frameHeight, evalCtx)
		aggResult := r.aggregate.Process(len(matchedDets), ctx.Timestamp)
		evalCtx.AggResult = aggResult

		if r.having != nil && !r.evalHaving(aggResult) {
			return nil
		}

		for _, action := range r.actions {
			if evt := action.Execute(nil, nil, ctx, evalCtx); evt != nil {
				r.fillEventROI(evt, nil)
				events = append(events, evt)
			}
		}
	} else {
		currentTrackIDs := make(map[int]bool, len(detections))

		// M10: Phase 1 — 批量获取/创建 state，避免每检测一次写锁
		r.mu.Lock()
		stateByTrackID := make(map[int]*DSLObjectState, len(detections))
		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}
			currentTrackIDs[det.TrackID] = true
			state, exists := r.states[det.TrackID]
			if !exists {
				state = NewDSLObjectState(det, frameWidth, frameHeight)
				state.DwellTimeMode = r.dwellTimeMode
				r.states[det.TrackID] = state
			}
			stateByTrackID[det.TrackID] = state
		}
		r.mu.Unlock()

		// 在锁外更新 state（state 方法有自己的并发保护）
		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}
			state := stateByTrackID[det.TrackID]
			state.UpdatePosition(det, frameWidth, frameHeight)
			state.UpdateRegionState(r.roiMgr, ctx.Timestamp, ctx.FrameID)
			state.UpdateLineCrossing(r.roiMgr, ctx.Timestamp)
			state.UpdateSpeed(ctx.Timestamp)
			state.SetLastSeen(ctx.Timestamp)
			state.SetDisappearing(false)
		}

		// Compute RegionCounts (including line crossing counts) before evaluating actions
		r.countRegionDetections(detections, frameWidth, frameHeight, evalCtx, stateByTrackID)

		// M10: Phase 2 — 使用 stateByTrackID 而非每检测一次 RLock
		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}

			state := stateByTrackID[det.TrackID]
			if state == nil {
				continue
			}

			if r.trigger != nil && !r.trigger.Eval(state, evalCtx) {
				// Log trigger miss periodically (every 300 frames) to avoid log spam
				if ctx.FrameID%300 == 0 {
					logger.Debugw("DSL rule trigger not matched",
						"ruleID", r.id,
						"trackID", det.TrackID,
						"class", det.ClassName,
						"triggerFact", r.trigger.Fact,
						"frameID", ctx.FrameID,
					)
				}
				continue
			}

			if r.condition != nil && !r.condition.Eval(state, evalCtx) {
				// Log condition miss for enter_region triggers (intrusion detection)
				// M13: 热路径 INFO 日志降级为 Debug，避免高密度场景下每秒数千行日志
				if r.trigger != nil && (r.trigger.Fact == "enter_region" || r.trigger.Fact == "exit_region") {
					logger.Debugw("DSL rule trigger matched but condition failed",
						"ruleID", r.id,
						"trackID", det.TrackID,
						"class", det.ClassName,
						"triggerFact", r.trigger.Fact,
						"frameID", ctx.FrameID,
					)
				}
				continue
			}

			for _, action := range r.actions {
				if evt := action.Execute(state, det, ctx, evalCtx); evt != nil {
					r.fillEventROI(evt, state)
					events = append(events, evt)
				}
			}
		}

		if r.isDisappearTrigger() {
			r.mu.Lock()
			for trackID, state := range r.states {
				if currentTrackIDs[trackID] {
					continue
				}
				if ctx.Timestamp.Sub(state.LastSeen) > 2*time.Second {
					continue
				}
				state.SetDisappearing(true)
				if r.condition != nil && !r.condition.Eval(state, evalCtx) {
					continue
				}
				for _, action := range r.actions {
					if evt := action.Execute(state, nil, ctx, evalCtx); evt != nil {
						r.fillEventROI(evt, state)
						events = append(events, evt)
					}
				}
			}
			r.mu.Unlock()
		}

		// Clear IsNew flag after all triggers have been evaluated
		r.mu.Lock()
		for _, state := range r.states {
			state.IsNew = false
		}
		r.mu.Unlock()
	}

	return events
}

func (r *DSLRule) fillEventROI(evt *RuleEvent, state *DSLObjectState) {
	if evt.ROI != nil {
		return
	}

	// For cross_line events, always use the trigger's roi_refs (line ID)
	if r.trigger != nil && r.trigger.Fact == "cross_line" && len(r.trigger.RoiRefs) > 0 {
		roiID := fmt.Sprintf("%v", r.trigger.RoiRefs[0])
		roiName := r.roiMgr.GetRegionName(roiID)
		evt.ROI = &SimpleROIRegion{ID: roiID, Name: roiName, Enabled: true}
		// M13: 热路径 INFO 日志降级为 Debug
		logger.Debugw("fillEventROI: set ROI from cross_line trigger",
			"eventType", evt.EventType,
			"roiID", roiID,
			"roiName", roiName,
		)
		return
	}

	if state != nil {
		roiIDs := state.GetCurrentROIIDs()
		if len(roiIDs) > 0 {
			roiID := roiIDs[0]
			roiName := r.roiMgr.GetRegionName(roiID)
			evt.ROI = &SimpleROIRegion{ID: roiID, Name: roiName, Enabled: true}
			return
		}
	}

	if r.trigger != nil && len(r.trigger.RoiRefs) > 0 {
		roiID := fmt.Sprintf("%v", r.trigger.RoiRefs[0])
		roiName := r.roiMgr.GetRegionName(roiID)
		evt.ROI = &SimpleROIRegion{ID: roiID, Name: roiName, Enabled: true}
	}
}

// m4: removed unused getOrCreateState/getState helpers.

func (r *DSLRule) collectMatchedDetections(detections []*types.Detection, frameWidth, frameHeight int, evalCtx *EvalContext) []*types.Detection {
	// M10: 批量获取/创建 state，避免每检测一次写锁
	r.mu.Lock()
	stateByTrackID := make(map[int]*DSLObjectState, len(detections))
	for _, det := range detections {
		if det.TrackID <= 0 {
			continue
		}
		state, exists := r.states[det.TrackID]
		if !exists {
			state = NewDSLObjectState(det, frameWidth, frameHeight)
			state.DwellTimeMode = r.dwellTimeMode
			r.states[det.TrackID] = state
		}
		stateByTrackID[det.TrackID] = state
	}
	r.mu.Unlock()

	matched := make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		if det.TrackID <= 0 {
			continue
		}
		state := stateByTrackID[det.TrackID]
		state.UpdatePosition(det, frameWidth, frameHeight)
		state.UpdateRegionState(r.roiMgr, evalCtx.Timestamp, 0)
		state.SetLastSeen(evalCtx.Timestamp)

		if r.trigger != nil && !r.trigger.Eval(state, evalCtx) {
			continue
		}

		if r.condition != nil && !r.condition.Eval(state, evalCtx) {
			continue
		}

		matched = append(matched, det)
	}
	return matched
}

func (r *DSLRule) evalHaving(result *AggResult) bool {
	if r.having == nil {
		return true
	}
	val := result.Value
	switch r.having.Operator {
	case ">":
		return val > r.having.Value
	case ">=":
		return val >= r.having.Value
	case "<":
		return val < r.having.Value
	case "<=":
		return val <= r.having.Value
	case "==", "=":
		return val == r.having.Value
	default:
		return false
	}
}

// M10: countRegionDetections 接收 stateByTrackID 避免每检测一次 RLock
func (r *DSLRule) countRegionDetections(detections []*types.Detection, frameWidth, frameHeight int, evalCtx *EvalContext, stateByTrackID map[int]*DSLObjectState) {
	for _, roi := range r.roiMgr.GetAllRegionsAsROIRegion() {
		count := 0
		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}
			centerX := float64(det.Box.Min.X+det.Box.Max.X) / 2.0 / float64(frameWidth)
			centerY := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0 / float64(frameHeight)
			if r.roiMgr.IsPointInROI(centerX, centerY, roi.GetID()) {
				count++
			}
		}
		evalCtx.RegionCounts[roi.GetID()] = count
	}

	// Count line crossings for each line
	for _, line := range r.roiMgr.GetAllLinesAsROILine() {
		count := 0
		for _, det := range detections {
			if det.TrackID <= 0 {
				continue
			}
			state := stateByTrackID[det.TrackID]
			if state != nil && state.GetCrossedLines(line.GetID()) {
				count++
			}
		}
		evalCtx.RegionCounts[line.GetID()] = count
	}
}

func (r *DSLRule) Cleanup(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for trackID, state := range r.states {
		if state.IsStale(now, 2*time.Second) {
			delete(r.states, trackID)
		}
	}
}

var triggerFacts = map[string]bool{
	"enter_region":     true,
	"exit_region":      true,
	"in_region":        true,
	"cross_line":       true,
	"dwell_time":       true,
	"dwell":            true,
	"object_appear":    true,
	"object_disappear": true,
	"region_count":     true,
}

func extractTriggerFromWhen(cond Condition) *FactCondition {
	if cond.IsLeaf() && triggerFacts[cond.Fact] {
		return &FactCondition{
			Fact:     cond.Fact,
			Operator: cond.Operator,
			Value:    cond.Value,
			// m19: 填充 RoiRefs，使 cross_line 等事件 ROI 填充路径生效。
			RoiRefs: roiRefsToAny(cond.RoiRefs),
		}
	}
	if len(cond.All) > 0 {
		for _, child := range cond.All {
			if child.IsLeaf() && triggerFacts[child.Fact] {
				return &FactCondition{
					Fact:     child.Fact,
					Operator: child.Operator,
					Value:    child.Value,
					// m19: 填充 RoiRefs，使 cross_line 等事件 ROI 填充路径生效。
					RoiRefs: roiRefsToAny(child.RoiRefs),
				}
			}
		}
	}
	if len(cond.Any) > 0 {
		for _, child := range cond.Any {
			if child.IsLeaf() && triggerFacts[child.Fact] {
				return &FactCondition{
					Fact:     child.Fact,
					Operator: child.Operator,
					Value:    child.Value,
					// m19: 填充 RoiRefs，使 cross_line 等事件 ROI 填充路径生效。
					RoiRefs: roiRefsToAny(child.RoiRefs),
				}
			}
		}
	}
	return nil
}

func removeTriggerFromWhen(cond Condition, trigger *FactCondition) Condition {
	if trigger == nil {
		return cond
	}
	if cond.IsLeaf() {
		if cond.Fact == trigger.Fact {
			return Condition{}
		}
		return cond
	}
	if len(cond.All) > 0 {
		var filtered []Condition
		for _, child := range cond.All {
			if child.IsLeaf() && child.Fact == trigger.Fact {
				continue
			}
			filtered = append(filtered, child)
		}
		if len(filtered) == 0 {
			return Condition{}
		}
		if len(filtered) == 1 {
			return filtered[0]
		}
		return Condition{All: filtered}
	}
	return cond
}
