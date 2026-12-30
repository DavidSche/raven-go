package scenario

import (
	"context"
	"fmt"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func (m *Manager) EnsureBuiltinScenario(ctx context.Context, channelID string) (*model.Scenario, error) {
	scenarioID := "builtin_" + channelID

	profileName := ""
	if rec, err := m.store.GetChannel(ctx, channelID); err == nil && rec.Profile != "" {
		profileName = rec.Profile
	}
	if profileName == "" {
		profileName = "person_detect"
	}

	sc, err := m.store.GetScenario(ctx, scenarioID)
	if err == nil && sc != nil {
		needUpdate := false
		if len(sc.ChannelBindings) == 0 {
			sc.ChannelBindings = []model.ChannelBinding{
				{ChannelID: channelID, IsPrimary: true, Profile: profileName},
			}
			needUpdate = true
		}
		if sc.DefaultPipeline == nil {
			if profileRec, pErr := m.store.GetProfile(ctx, profileName); pErr == nil && profileRec != nil && profileRec.Pipeline != nil {
				sc.DefaultPipeline = profileRec.Pipeline
				needUpdate = true
			}
		}
		if needUpdate {
			if uErr := m.store.UpdateScenario(ctx, sc); uErr != nil {
				m.log.Warnw("failed to patch existing builtin scenario", "scenarioID", scenarioID, "error", uErr)
			}
		}
		return sc, nil
	}

	sc = &model.Scenario{
		ID:          scenarioID,
		Name:        channelID + " 内置场景",
		Description: "通道 " + channelID + " 的内置场景，由快速绘制自动创建",
		Status:      string(ScenarioStatusDraft),
		ChannelBindings: []model.ChannelBinding{
			{ChannelID: channelID, IsPrimary: true, Profile: profileName},
		},
		SpatialAssets: []*model.SpatialAsset{},
		Rules:         []*model.RuleDef{},
		Actions:       []*model.ActionDef{},
		Tags:          []string{"builtin", "quick-draw"},
	}

	if profileRec, err := m.store.GetProfile(ctx, profileName); err == nil && profileRec != nil && profileRec.Pipeline != nil {
		sc.DefaultPipeline = profileRec.Pipeline
	} else if m.cfg != nil && m.cfg.Pipeline != nil && len(m.cfg.Pipeline.Stages) > 0 {
		stages := make([]model.PipelineStageDef, len(m.cfg.Pipeline.Stages))
		for i, s := range m.cfg.Pipeline.Stages {
			stages[i] = model.PipelineStageDef{
				Name:       s.Name,
				Enabled:    s.Enabled,
				Params:     s.Params,
				ChannelRef: s.ChannelRef,
				ModelKey:   s.ModelKey,
			}
		}
		sc.DefaultPipeline = &model.PipelineDef{Stages: stages}
	}

	if err := m.store.CreateScenario(ctx, sc); err != nil {
		return nil, fmt.Errorf("create builtin scenario: %w", err)
	}

	m.log.Infow("builtin scenario created", "scenarioID", scenarioID, "channelID", channelID, "profile", profileName)
	return sc, nil
}

type QuickROIDef struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Type     string        `json:"type"`
	Points   []model.Point `json:"points"`
	DwellSec int           `json:"dwell_sec,omitempty"`
	Preset   string        `json:"preset,omitempty"`
}

func (m *Manager) AddQuickROI(ctx context.Context, channelID string, roi QuickROIDef) (*model.Scenario, error) {
	// 入参校验：ID 非空、类型合法（region/line/polygon）、点集数量符合类型几何
	// （2026-09-18 真实场景演示发现：空 points 曾被静默接受并落库）
	if roi.ID == "" {
		return nil, fmt.Errorf("roi id is required")
	}
	switch roi.Type {
	case "region", "polygon":
		if len(roi.Points) < 3 {
			return nil, fmt.Errorf("roi type %q requires at least 3 points, got %d", roi.Type, len(roi.Points))
		}
	case "line":
		if len(roi.Points) != 2 {
			return nil, fmt.Errorf("roi type %q requires exactly 2 points, got %d", roi.Type, len(roi.Points))
		}
	default:
		return nil, fmt.Errorf("unsupported roi type %q (must be region/polygon/line)", roi.Type)
	}

	sc, err := m.EnsureBuiltinScenario(ctx, channelID)
	if err != nil {
		return nil, err
	}

	asset := &model.SpatialAsset{
		ID:        roi.ID,
		Name:      roi.Name,
		Type:      roi.Type,
		Points:    roi.Points,
		ChannelID: channelID,
	}
	if roi.Preset != "" {
		asset.Metadata = map[string]any{"preset": roi.Preset}
	}
	if roi.DwellSec > 0 {
		if asset.Metadata == nil {
			asset.Metadata = map[string]any{}
		}
		asset.Metadata["dwell_sec"] = roi.DwellSec
	}
	if err := m.store.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
		return nil, fmt.Errorf("create spatial asset: %w", err)
	}

	var rules []*model.RuleDef
	switch roi.Preset {
	case "intrusion":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID + "_enter",
				Name:      roi.Name + " - 闯入检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 2, "message": "检测到人员闯入 " + roi.Name}},
				},
			},
			{
				ID:        "rule_" + roi.ID + "_dwell",
				Name:      roi.Name + " - 驻留检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:          "dwell",
					RoiRefs:        []string{roi.ID},
					DwellThreshold: 5,
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "dwell", "cooldown": 3, "message": "检测到人员驻留 " + roi.Name}},
				},
				DwellTimeMode: "continuous",
			},
			{
				ID:        "rule_" + roi.ID + "_exit",
				Name:      roi.Name + " - 离开检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "exit_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "roi_exit", "cooldown": 2, "message": "检测到人员离开 " + roi.Name}},
				},
			},
		}
	case "dwell":
		dwellSec := roi.DwellSec
		if dwellSec <= 0 {
			dwellSec = 5
		}
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID + "_enter",
				Name:      roi.Name + " - 进入检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 2, "message": "检测到人员进入 " + roi.Name}},
				},
			},
			{
				ID:        "rule_" + roi.ID + "_dwell",
				Name:      roi.Name + " - 驻留检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:          "dwell",
					RoiRefs:        []string{roi.ID},
					DwellThreshold: dwellSec,
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "dwell", "cooldown": 3, "message": "检测到人员驻留 " + roi.Name}},
				},
				DwellTimeMode: "continuous",
			},
			{
				ID:        "rule_" + roi.ID + "_exit",
				Name:      roi.Name + " - 离开检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "exit_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "roi_exit", "cooldown": 2, "message": "检测到人员离开 " + roi.Name}},
				},
			},
		}
	case "exclusion":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID + "_enter",
				Name:      roi.Name + " - 禁区闯入检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "exclusion", "cooldown": 5, "message": "检测到目标进入禁区 " + roi.Name}},
				},
			},
			{
				ID:        "rule_" + roi.ID + "_exit",
				Name:      roi.Name + " - 禁区离开检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "exit_region",
					RoiRefs: []string{roi.ID},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "roi_exit", "cooldown": 3, "message": "检测到目标离开禁区 " + roi.Name}},
				},
			},
		}
	case "parking_slot":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - 停车位占用",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle"}},
					},
				},
				Then: []model.ActionRef{
					{Action: "count", Params: map[string]any{"key": "parking_occupied", "region_id": roi.ID}},
					{Action: "tag", Params: map[string]any{"key": "slot_status", "value": "occupied"}},
				},
			},
		}
	case "cross_line":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - 越线计数",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "cross_line",
					RoiRefs: []string{roi.ID},
				},
				Then: []model.ActionRef{
					{Action: "count", Params: map[string]any{"key": "cross_count", "region_id": roi.ID}},
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "cross_line", "cooldown": 3, "message": "检测到目标越线 " + roi.Name}},
				},
			},
		}
	case "ppe_zone":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - PPE合规检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 10, "message": "检测到人员进入PPE区域 " + roi.Name}},
					{Action: "count", Params: map[string]any{"key": "ppe_zone_count", "region_id": roi.ID}},
				},
			},
		}
	case "fall_zone":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - 摔倒检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "class", Operator: "eq", Value: "person"},
						{Fact: "body_angle", Operator: ">", Value: 45},
						{Fact: "keypoint_height", Operator: "<", Value: 0.4},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 90, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 5, "message": "检测到人员摔倒 " + roi.Name}},
				},
			},
		}
	case "speed_zone":
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - 超速检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				When: model.RuleCondition{
					All: []model.RuleCondition{
						{Fact: "speed", Operator: ">", Value: 0.01},
					},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 5, "message": "检测到目标超速 " + roi.Name}},
				},
			},
		}
	default:
		rules = []*model.RuleDef{
			{
				ID:        "rule_" + roi.ID,
				Name:      roi.Name + " - 区域检测",
				Enabled:   true,
				ChannelID: channelID,
				Trigger: model.RuleTrigger{
					Event:   "enter_region",
					RoiRefs: []string{roi.ID},
				},
				Then: []model.ActionRef{
					{Action: "snapshot", Params: map[string]any{"format": "jpeg", "quality": 85, "draw_roi": true, "draw_bbox": true, "draw_keypoints": true, "draw_label": true, "draw_all_detections": false, "save_raw": true}},
					{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 5, "message": "检测到目标进入 " + roi.Name}},
				},
			},
		}
	}

	if len(rules) > 0 {
		for _, r := range rules {
			if err := m.store.SaveRule(ctx, r); err != nil {
				m.log.Warnw("failed to create rule for quick ROI", "roiID", roi.ID, "ruleID", r.ID, "error", err)
			} else if aErr := m.store.AssociateRuleWithScenario(ctx, r.ID, sc.ID); aErr != nil {
				m.log.Warnw("failed to associate rule with scenario", "ruleID", r.ID, "scenarioID", sc.ID, "error", aErr)
			}

			for i, actionRef := range r.Then {
				actionID := fmt.Sprintf("act_%s_%s_%d", r.ID, actionRef.Action, i)
				actionDef := &model.ActionDef{
					ID:     actionID,
					Name:   actionRef.Action + " (" + r.Name + ")",
					Type:   actionRef.Action,
					Params: actionRef.Params,
				}
				if err := m.store.SaveAction(ctx, actionDef); err != nil {
					m.log.Warnw("failed to save action for quick ROI rule", "actionID", actionID, "ruleID", r.ID, "error", err)
				} else if aErr := m.store.AssociateActionWithScenario(ctx, actionID, sc.ID); aErr != nil {
					m.log.Warnw("failed to associate action with scenario", "actionID", actionID, "scenarioID", sc.ID, "error", aErr)
				}
			}
		}
	}

	if err := m.DeployScenario(ctx, sc.ID); err != nil {
		return nil, fmt.Errorf("deploy scenario %s after adding ROI: %w", sc.ID, err)
	}

	sc, err = m.store.GetScenario(ctx, sc.ID)
	if err != nil {
		return nil, fmt.Errorf("reload scenario: %w", err)
	}

	m.log.Infow("quick ROI added to builtin scenario",
		"scenarioID", sc.ID, "channelID", channelID, "roiID", roi.ID, "preset", roi.Preset)
	return sc, nil
}

func (m *Manager) RemoveQuickROI(ctx context.Context, channelID string, roiID string) (*model.Scenario, error) {
	sc, err := m.EnsureBuiltinScenario(ctx, channelID)
	if err != nil {
		return nil, err
	}

	if err := m.store.DeleteSpatialAsset(ctx, sc.ID, roiID); err != nil {
		return nil, fmt.Errorf("delete spatial asset: %w", err)
	}

	for _, suffix := range []string{"", "_enter", "_dwell", "_exit"} {
		ruleID := "rule_" + roiID + suffix
		rule, ruleErr := m.store.GetRule(ctx, ruleID)
		if ruleErr == nil && rule != nil {
			for i, actionRef := range rule.Then {
				actionID := fmt.Sprintf("act_%s_%s_%d", ruleID, actionRef.Action, i)
				if dErr := m.store.DissociateActionFromScenario(ctx, actionID, sc.ID); dErr != nil {
					m.log.Warnw("failed to dissociate action from scenario", "actionID", actionID, "scenarioID", sc.ID, "error", dErr)
				}
				if dErr := m.store.DeleteAction(ctx, actionID); dErr != nil {
					m.log.Warnw("failed to delete action", "actionID", actionID, "error", dErr)
				}
			}
		}
		if err := m.store.DeleteRule(ctx, ruleID); err != nil {
			m.log.Warnw("failed to delete rule for quick ROI", "roiID", roiID, "ruleID", ruleID, "error", err)
		}
	}

	if err := m.DeployScenario(ctx, sc.ID); err != nil {
		return nil, fmt.Errorf("deploy scenario %s after removing ROI: %w", sc.ID, err)
	}

	sc, err = m.store.GetScenario(ctx, sc.ID)
	if err != nil {
		return nil, fmt.Errorf("reload deployed scenario: %w", err)
	}

	m.log.Infow("quick ROI removed from builtin scenario",
		"scenarioID", sc.ID, "channelID", channelID, "roiID", roiID)
	return sc, nil
}

func (m *Manager) ReloadSpatialAssets(ctx context.Context, scenarioID string) error {
	sc, err := m.store.GetScenario(ctx, scenarioID)
	if err != nil {
		return fmt.Errorf("get scenario: %w", err)
	}

	assets := m.buildSpatialAssets(sc)

	m.rtMu.RLock()
	runtimes := make([]*ChannelRuntime, 0, len(m.runtimes))
	for _, rt := range m.runtimes {
		runtimes = append(runtimes, rt)
	}
	m.rtMu.RUnlock()

	for _, rt := range runtimes {
		rt.mu.RLock()
		_, attached := rt.AttachedScenarios[scenarioID]
		rt.mu.RUnlock()
		if attached {
			rt.InjectSpatialAssets(assets)
			m.log.Infow("spatial assets reloaded for runtime",
				"scenarioID", scenarioID, "channelID", rt.ChannelID)
		}
	}

	return nil
}
