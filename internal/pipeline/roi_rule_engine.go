package pipeline

import (
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type RuleGroup struct {
	ScenarioID  string
	ROIRules    []core.Rule
	GlobalRules []core.Rule
}

// m8: 提取 "__legacy__" 魔法字符串为具名常量，避免拼写漂移。
const legacyROIID = "__legacy__"

type RuleEngine struct {
	roiRules       atomic.Value
	globalRules    atomic.Value
	hasROIRules    atomic.Bool
	hasGlobalRules atomic.Bool
	groups         map[string]*RuleGroup
	groupsAtomic   atomic.Value // read-only snapshot for Process hot path
	// M7: 删除 triggerIndex 死代码字段（被维护但从未被读取）
	defaultLoiteringTime time.Duration
	cleanupInterval      int64
	frameCount           atomic.Int64
	mu                   sync.RWMutex
	roiMgr               *ROIManager
}

func NewRuleEngine(loiteringTime time.Duration, roiMgr *ROIManager) *RuleEngine {
	e := &RuleEngine{
		groups:               make(map[string]*RuleGroup),
		defaultLoiteringTime: loiteringTime,
		cleanupInterval:      30,
		roiMgr:               roiMgr,
	}
	e.roiRules.Store(make([]core.Rule, 0))
	e.globalRules.Store(make([]core.Rule, 0))
	e.groupsAtomic.Store(e.groups)
	e.refreshRulePresenceLocked()
	return e
}

func (e *RuleEngine) refreshRulePresenceLocked() {
	hasROIRules := len(e.loadROIRules()) > 0
	hasGlobalRules := len(e.loadGlobalRules()) > 0

	for _, group := range e.groups {
		if !hasROIRules && len(group.ROIRules) > 0 {
			hasROIRules = true
		}
		if !hasGlobalRules && len(group.GlobalRules) > 0 {
			hasGlobalRules = true
		}
		if hasROIRules && hasGlobalRules {
			break
		}
	}

	e.hasROIRules.Store(hasROIRules)
	e.hasGlobalRules.Store(hasGlobalRules)
	// M6: 创建新 map 副本存入 atomic，确保 Process 热路径读取的快照不可变。
	// RuleGroup 指针本身共享，但 RuleGroup 的切片字段在修改时总是创建新 RuleGroup（见 AddGlobalRule/removeRuleFromGroups），
	// 因此旧快照中的 RuleGroup 切片不会被篡改。
	snapshot := make(map[string]*RuleGroup, len(e.groups))
	for k, v := range e.groups {
		snapshot[k] = v
	}
	e.groupsAtomic.Store(snapshot)
}

func (e *RuleEngine) loadROIRules() []core.Rule {
	if v := e.roiRules.Load(); v != nil {
		return v.([]core.Rule)
	}
	return nil
}

func (e *RuleEngine) loadGlobalRules() []core.Rule {
	if v := e.globalRules.Load(); v != nil {
		return v.([]core.Rule)
	}
	return nil
}

func (e *RuleEngine) SyncROIRules(polygons []ROIPolygonData) {
	e.mu.Lock()
	defer e.mu.Unlock()

	newRules := make([]core.Rule, 0)
	for _, p := range polygons {
		roi := &types.ROI{
			ID:       p.ID,
			Name:     p.Name,
			Type:     p.Rule,
			Enabled:  true,
			Metadata: p.Config,
		}
		points := make([]image.Point, len(p.Points))
		for i, pt := range p.Points {
			points[i] = image.Point{
				X: int(pt[0] * 10000),
				Y: int(pt[1] * 10000),
			}
		}
		roi.Polygon = points

		tmpl, tmplOK := core.GetTemplate(core.TemplateTypeRule, p.Rule)
		if !tmplOK {
			logger.Warnw("unknown rule type in SyncROIRules, skipping",
				"ruleType", p.Rule,
				"roiID", p.ID,
			)
			continue
		}
		if tmplFactory, factoryOK := core.GetTemplateFactory(core.TemplateTypeRule, p.Rule); factoryOK {
			deps := core.RuleFactoryDeps{
				ROIManager:           e.roiMgr,
				DefaultLoiteringTime: e.defaultLoiteringTime.Seconds(),
			}
			rule := tmplFactory(fmt.Sprintf("%s_%s", tmpl.Name, p.ID), roi, p.Config, deps)
			if rule != nil {
				newRules = append(newRules, rule)
			}
		}
	}
	e.roiRules.Store(newRules)

	// m8: 使用包级常量 legacyROIID 替代局部魔法字符串。
	if len(newRules) > 0 {
		e.groups[legacyROIID] = &RuleGroup{
			ROIRules:    newRules,
			GlobalRules: nil,
		}
	} else {
		delete(e.groups, legacyROIID)
	}
	e.refreshRulePresenceLocked()

	logger.Infow("SyncROIRules completed",
		"ruleCount", len(newRules),
	)
}

func (e *RuleEngine) ClearROIRules() {
	// C2: 先持锁再写 atomic，与 SyncROIRules 保持一致的锁粒度，
	// 避免跨字段复合不变量被破坏（roiRules 与 groups 必须在同一时刻更新）
	e.mu.Lock()
	defer e.mu.Unlock()
	e.roiRules.Store(make([]core.Rule, 0))
	// m8: 使用包级常量 legacyROIID。
	delete(e.groups, legacyROIID)
	e.refreshRulePresenceLocked()
}

func (e *RuleEngine) AddGlobalRule(rule core.Rule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.loadGlobalRules()
	newRules := make([]core.Rule, len(old), len(old)+1)
	copy(newRules, old)
	newRules = append(newRules, rule)
	e.globalRules.Store(newRules)

	// m8: 使用包级常量 legacyROIID 替代局部魔法字符串。
	// M6: 创建新 RuleGroup 而非原地修改，保证旧快照不可变
	oldGroup := e.groups[legacyROIID]
	var newGlobalRules []core.Rule
	var roiRules []core.Rule
	if oldGroup != nil {
		newGlobalRules = make([]core.Rule, len(oldGroup.GlobalRules), len(oldGroup.GlobalRules)+1)
		copy(newGlobalRules, oldGroup.GlobalRules)
		roiRules = oldGroup.ROIRules
	}
	newGlobalRules = append(newGlobalRules, rule)
	e.groups[legacyROIID] = &RuleGroup{
		ScenarioID:  legacyROIID,
		ROIRules:    roiRules,
		GlobalRules: newGlobalRules,
	}

	// M7: 删除 triggerIndex.Add 死代码调用

	logger.Infow("global rule added",
		"ruleID", rule.ID(),
		"ruleType", rule.Type(),
		"totalGlobalRules", len(newRules),
	)
	e.refreshRulePresenceLocked()
}

func (e *RuleEngine) AttachGroup(scenarioID string, roiRules []core.Rule, globalRules []core.Rule) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.groups[scenarioID] = &RuleGroup{
		ScenarioID:  scenarioID,
		ROIRules:    roiRules,
		GlobalRules: globalRules,
	}

	allROIRules := e.loadROIRules()
	allROIRules = append(allROIRules, roiRules...)
	e.roiRules.Store(allROIRules)

	allGlobalRules := e.loadGlobalRules()
	allGlobalRules = append(allGlobalRules, globalRules...)
	e.globalRules.Store(allGlobalRules)

	// M7: 删除 triggerIndex.Add 死代码循环

	logger.Infow("rule group attached",
		"scenarioID", scenarioID,
		"roiRuleCount", len(roiRules),
		"globalRuleCount", len(globalRules),
	)
	e.refreshRulePresenceLocked()
}

func (e *RuleEngine) DetachGroup(scenarioID string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	group, exists := e.groups[scenarioID]
	if !exists {
		return
	}

	delete(e.groups, scenarioID)

	roiRules := e.loadROIRules()
	filteredROI := make([]core.Rule, 0, len(roiRules))
	for _, r := range roiRules {
		if !e.ruleInGroup(r.ID(), group.ROIRules) {
			filteredROI = append(filteredROI, r)
		}
	}
	e.roiRules.Store(filteredROI)

	globalRules := e.loadGlobalRules()
	filteredGlobal := make([]core.Rule, 0, len(globalRules))
	for _, r := range globalRules {
		if !e.ruleInGroup(r.ID(), group.GlobalRules) {
			filteredGlobal = append(filteredGlobal, r)
		}
	}
	e.globalRules.Store(filteredGlobal)

	// M7: 删除 triggerIndex.RemoveByScenario 死代码调用
	e.refreshRulePresenceLocked()

	logger.Infow("rule group detached",
		"scenarioID", scenarioID,
		"roiRuleCount", len(group.ROIRules),
		"globalRuleCount", len(group.GlobalRules),
	)
}

func (e *RuleEngine) ruleInGroup(ruleID string, groupRules []core.Rule) bool {
	for _, r := range groupRules {
		if r.ID() == ruleID {
			return true
		}
	}
	return false
}

// M7: 删除 ruleEventType 死代码函数（原用于 triggerIndex.Add，现 triggerIndex 已移除）

func (e *RuleEngine) RemoveRule(ruleID string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if newROI, found := removeRuleFromSlice(e.loadROIRules(), ruleID); found {
		e.roiRules.Store(newROI)
		// M7: 删除 triggerIndex.Remove 死代码调用
		e.removeRuleFromGroups(ruleID)
		e.refreshRulePresenceLocked()
		return
	}

	if newGlobal, found := removeRuleFromSlice(e.loadGlobalRules(), ruleID); found {
		e.globalRules.Store(newGlobal)
		// M7: 删除 triggerIndex.Remove 死代码调用
		e.removeRuleFromGroups(ruleID)
		e.refreshRulePresenceLocked()
		return
	}
}

func (e *RuleEngine) removeRuleFromGroups(ruleID string) {
	for scenarioID, group := range e.groups {
		if roiRules, found := removeRuleFromSlice(group.ROIRules, ruleID); found {
			// M6: 创建新 RuleGroup 而非原地修改，保证旧快照不可变
			if len(roiRules) == 0 && len(group.GlobalRules) == 0 {
				delete(e.groups, scenarioID)
			} else {
				e.groups[scenarioID] = &RuleGroup{
					ScenarioID:  group.ScenarioID,
					ROIRules:    roiRules,
					GlobalRules: group.GlobalRules,
				}
			}
			return
		}
		if globalRules, found := removeRuleFromSlice(group.GlobalRules, ruleID); found {
			// M6: 创建新 RuleGroup 而非原地修改，保证旧快照不可变
			if len(group.ROIRules) == 0 && len(globalRules) == 0 {
				delete(e.groups, scenarioID)
			} else {
				e.groups[scenarioID] = &RuleGroup{
					ScenarioID:  group.ScenarioID,
					ROIRules:    group.ROIRules,
					GlobalRules: globalRules,
				}
			}
			return
		}
	}
}

func removeRuleFromSlice(rules []core.Rule, ruleID string) ([]core.Rule, bool) {
	for i, r := range rules {
		if r.ID() == ruleID {
			newRules := make([]core.Rule, 0, len(rules)-1)
			newRules = append(newRules, rules[:i]...)
			newRules = append(newRules, rules[i+1:]...)
			return newRules, true
		}
	}
	return nil, false
}

func (e *RuleEngine) HasROIRules() bool {
	return e.hasROIRules.Load()
}

func (e *RuleEngine) HasGlobalRules() bool {
	return e.hasGlobalRules.Load()
}

func (e *RuleEngine) GetROIManager() *ROIManager {
	return e.roiMgr
}

func (e *RuleEngine) Process(detections []*types.Detection, frameWidth, frameHeight int, ctx *core.RuleContext) (filteredDetections []*types.Detection, events []*core.RuleEvent) {
	groups := e.groupsAtomic.Load().(map[string]*RuleGroup)

	blacklistTrackIDs := make(map[int]bool)

	for scenarioID, group := range groups {
		for _, rule := range group.ROIRules {
			ruleEvents := rule.Evaluate(detections, frameWidth, frameHeight, ctx)
			for i := range ruleEvents {
				ruleEvents[i].ScenarioID = scenarioID
			}
			events = append(events, ruleEvents...)
			if fr, ok := rule.(core.FilteringRule); ok && fr.ShouldFilter() {
				for _, evt := range ruleEvents {
					blacklistTrackIDs[evt.TrackID] = true
				}
			}
		}
	}

	filteredDetections = make([]*types.Detection, 0, len(detections))
	for _, det := range detections {
		if !blacklistTrackIDs[det.TrackID] {
			filteredDetections = append(filteredDetections, det)
		}
	}

	for scenarioID, group := range groups {
		for _, rule := range group.GlobalRules {
			ruleEvents := rule.Evaluate(filteredDetections, frameWidth, frameHeight, ctx)
			for i := range ruleEvents {
				ruleEvents[i].ScenarioID = scenarioID
			}
			events = append(events, ruleEvents...)
		}
	}

	count := e.frameCount.Add(1)
	if count%e.cleanupInterval == 0 {
		now := ctx.Timestamp
		for _, group := range groups {
			for _, rule := range group.ROIRules {
				rule.Cleanup(now)
			}
			for _, rule := range group.GlobalRules {
				rule.Cleanup(now)
			}
		}
	}

	return filteredDetections, events
}

func (e *RuleEngine) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.roiRules.Store(make([]core.Rule, 0))
	e.globalRules.Store(make([]core.Rule, 0))
	e.groups = make(map[string]*RuleGroup)
	// M7: 删除 triggerIndex = engine.NewTriggerIndex() 死代码调用
	e.frameCount.Store(0)
	e.refreshRulePresenceLocked()
}
