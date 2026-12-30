package pipeline

import (
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/pipeline/rules"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// This file registers all built-in rule types via init().
// New rule types should add their own RegisterRuleType call in their own file's init().

// M8: 删除 priorityStr 本地实现，统一使用 events.PriorityString

// RegisterBuiltinRuleTypes registers all built-in rule types.
// Must be called once during application startup (before any RuleEngine is created).
func RegisterBuiltinRuleTypes() {
	// ── Register Trigger components ──
	registerTriggerComponents()

	// ── Register Fact components ──
	registerFactComponents()

	// ── Register Rule Templates ──
	registerRuleTemplates()
}

// ─── Trigger Components ──────────────────────────────────────────────────

func registerTriggerComponents() {
	// enter_region
	core.RegisterComponentTrigger(core.ComponentDescriptor{
		Kind:          core.ComponentTrigger,
		Name:          "enter_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "进入区域",
		Description:   "Triggers when an object enters a region of interest",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Trigger: &core.TriggerExt{
			Facts:    []core.FactRef{{Name: "enter_region"}},
			NeedsROI: true,
			ROIType:  "polygon",
		},
	})

	// exit_region
	core.RegisterComponentTrigger(core.ComponentDescriptor{
		Kind:          core.ComponentTrigger,
		Name:          "exit_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "离开区域",
		Description:   "Triggers when an object exits a region of interest",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Trigger: &core.TriggerExt{
			Facts:    []core.FactRef{{Name: "exit_region"}},
			NeedsROI: true,
			ROIType:  "polygon",
		},
	})

	// cross_line
	core.RegisterComponentTrigger(core.ComponentDescriptor{
		Kind:          core.ComponentTrigger,
		Name:          "cross_line",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "穿越线段",
		Description:   "Triggers when an object crosses a line",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Trigger: &core.TriggerExt{
			Facts:    []core.FactRef{{Name: "cross_line"}, {Name: "cross_line_dir"}},
			NeedsROI: true,
			ROIType:  "line",
		},
	})

	// dwell
	core.RegisterComponentTrigger(core.ComponentDescriptor{
		Kind:          core.ComponentTrigger,
		Name:          "dwell",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "停留",
		Description:   "Triggers when an object dwells in a region for a period",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections, core.DataTracks},
		Trigger: &core.TriggerExt{
			Facts:    []core.FactRef{{Name: "dwell_time"}},
			NeedsROI: true,
			ROIType:  "polygon",
		},
	})
}

// ─── Fact Components ─────────────────────────────────────────────────────

func registerFactComponents() {
	// class
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "class",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "类别名称",
		Description:   "The class name of a detected object",
		Category:      "detection",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "string",
			Operators: []string{"eq", "ne", "in"},
			Source:    "Detection.Class",
		},
	})

	// class_id
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "class_id",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "类别ID",
		Description:   "The class ID of a detected object",
		Category:      "detection",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"eq", "ne", "gt", "ge", "lt", "le"},
			Source:    "Detection.ClassID",
		},
	})

	// confidence
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "confidence",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "置信度",
		Description:   "The confidence score of a detection",
		Category:      "detection",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"eq", "ne", "gt", "ge", "lt", "le"},
			Source:    "Detection.Confidence",
		},
	})

	// in_region
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "in_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "在区域内",
		Description:   "Whether an object is inside a region",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "region",
			Operators: []string{"eq", "ne"},
			NeedsROI:  true,
		},
	})

	// enter_region (fact)
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "enter_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "进入区域",
		Description:   "Whether an object entered a region",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "region",
			Operators: []string{"eq", "ne"},
			NeedsROI:  true,
		},
	})

	// exit_region (fact)
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "exit_region",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "离开区域",
		Description:   "Whether an object exited a region",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "region",
			Operators: []string{"eq", "ne"},
			NeedsROI:  true,
		},
	})

	// cross_line (fact)
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "cross_line",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "穿越线段",
		Description:   "Whether an object crossed a line",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "line",
			Operators: []string{"eq"},
			NeedsROI:  true,
		},
	})

	// cross_line_dir (fact)
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "cross_line_dir",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "穿越方向",
		Description:   "The direction of a line crossing",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "line_dir",
			Operators: []string{"eq"},
			NeedsROI:  true,
		},
	})

	// dwell_time
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "dwell_time",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "停留时间",
		Description:   "The dwell time of an object in a region",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections, core.DataTracks},
		Fact: &core.FactExt{
			ValueType: "number",
			Unit:      "秒",
			Operators: []string{"gt", "ge", "lt", "le"},
			NeedsROI:  true,
			Source:    "Track.DwellTime",
		},
	})

	// speed
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "speed",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "移动速度",
		Description:   "The speed of a tracked object",
		Category:      "motion",
		RequiresData:  []core.DataKey{core.DataSpeed},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"gt", "ge", "lt", "le"},
			Source:    "Track.Speed",
		},
	})

	// bbox_width
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "bbox_width",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "框宽度",
		Description:   "The width of a detection bounding box",
		Category:      "detection",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"gt", "ge", "lt", "le"},
			Source:    "Detection.BBox.Width",
		},
	})

	// bbox_height
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "bbox_height",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "框高度",
		Description:   "The height of a detection bounding box",
		Category:      "detection",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"gt", "ge", "lt", "le"},
			Source:    "Detection.BBox.Height",
		},
	})

	// track_id
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "track_id",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "跟踪ID",
		Description:   "The track ID of a tracked object",
		Category:      "tracking",
		RequiresData:  []core.DataKey{core.DataTracks},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"eq", "ne"},
			Source:    "Track.ID",
		},
	})

	// region_count
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "region_count",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "区域目标数",
		Description:   "The count of objects in a region",
		Category:      "spatial",
		RequiresData:  []core.DataKey{core.DataDetections},
		Fact: &core.FactExt{
			ValueType: "region_count",
			Operators: []string{"gt", "ge", "lt", "le", "eq"},
			NeedsROI:  true,
		},
	})

	// class_count
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "class_count",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "类别计数",
		Description:   "The count of detections of a class (from class_counter stage)",
		Category:      "analytics",
		RequiresData:  []core.DataKey{core.DataClassCounts},
		Fact: &core.FactExt{
			ValueType: "number",
			Operators: []string{"eq", "ne", "gt", "ge", "lt", "le"},
			Source:    "Detection.Attributes[class_count]",
		},
	})

	// pose_angle
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "pose_angle",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "姿态倾角",
		Description:   "The torso inclination angle computed from 17 keypoints",
		Category:      "pose",
		RequiresData:  []core.DataKey{core.DataKeypoints},
		Fact: &core.FactExt{
			ValueType: "number",
			Unit:      "deg",
			Operators: []string{"eq", "ne", "gt", "ge", "lt", "le"},
			Source:    "Track.KeyPoints -> BodyAngle",
		},
	})

	// ocr_text
	core.RegisterComponentFact(core.ComponentDescriptor{
		Kind:          core.ComponentFact,
		Name:          "ocr_text",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "OCR文本",
		Description:   "The text recognized by the OCR stage",
		Category:      "ocr",
		RequiresData:  []core.DataKey{core.DataOCRResult},
		Fact: &core.FactExt{
			ValueType: "string",
			Operators: []string{"eq", "ne", "matches"},
			Source:    "Detection.Attributes[ocr_text]",
		},
	})
}

// ─── Rule Templates ──────────────────────────────────────────────────────

func registerRuleTemplates() {
	// intrusion
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "intrusion",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "入侵检测",
		Description:        "Detects objects entering a restricted region",
		Category:           "security",
		Aliases:            []string{"hr"},
		EventType:          string(events.EventIntrusion),
		EventPriority:      events.PriorityString(events.PriorityCritical),
		TriggerEvent:       string(core.TriggerEventEnterRegion),
		RequiresData:       []core.DataKey{core.DataDetections},
		RequiresCapability: []core.CapabilityID{"tracking"},
	}, func(id string, roi *types.ROI, _ map[string]any, _ core.RuleFactoryDeps) core.Rule {
		return rules.NewIntrusionRule(id, roi)
	})

	// loitering
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "loitering",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "徘徊检测",
		Description:        "Detects objects lingering in a region",
		Category:           "security",
		Aliases:            []string{"stay"},
		EventType:          string(events.EventLoitering),
		EventPriority:      events.PriorityString(events.PriorityHigh),
		TriggerEvent:       string(core.TriggerEventDwell),
		RequiresData:       []core.DataKey{core.DataDetections, core.DataTracks},
		RequiresCapability: []core.CapabilityID{"tracking"},
		ConfigZero:         LoiteringConfig{},
	}, func(id string, roi *types.ROI, _ map[string]any, deps core.RuleFactoryDeps) core.Rule {
		loiteringTime := time.Duration(deps.DefaultLoiteringTime) * time.Second
		if loiteringTime <= 0 {
			loiteringTime = 5 * time.Second
		}
		return rules.NewLoiteringRule(id, roi, loiteringTime)
	})

	// blacklist
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "blacklist",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "黑名单检测",
		Description:        "Detects blacklisted objects in a region",
		Category:           "security",
		Aliases:            []string{"exclusion"},
		EventType:          string(events.EventExclusion),
		EventPriority:      events.PriorityString(events.PriorityCritical),
		TriggerEvent:       string(core.TriggerEventEnterRegion),
		RequiresData:       []core.DataKey{core.DataDetections},
		RequiresCapability: []core.CapabilityID{"tracking"},
	}, func(id string, roi *types.ROI, _ map[string]any, _ core.RuleFactoryDeps) core.Rule {
		return rules.NewBlacklistRule(id, roi)
	})

	// count
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "count",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "计数",
		Description:        "Counts objects in a region",
		Category:           "analytics",
		EventType:          string(events.EventObjectCount),
		EventPriority:      events.PriorityString(events.PriorityNormal),
		TriggerEvent:       string(core.TriggerEventObjectCount),
		RequiresData:       []core.DataKey{core.DataDetections},
		RequiresCapability: []core.CapabilityID{"tracking"},
	}, func(id string, roi *types.ROI, _ map[string]any, _ core.RuleFactoryDeps) core.Rule {
		return rules.NewCountRule(id, roi)
	})

	// proximity
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "proximity",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "接近检测",
		Description:        "Detects objects in proximity to each other",
		Category:           "safety",
		Aliases:            []string{"proximity_threshold"},
		EventType:          string(events.EventCustom),
		EventPriority:      events.PriorityString(events.PriorityHigh),
		TriggerEvent:       string(core.TriggerEventEnterRegion),
		RequiresData:       []core.DataKey{core.DataDetections, core.DataDepth},
		RequiresCapability: []core.CapabilityID{"depth_estimation"},
		ConfigZero:         ProximityConfig{},
	}, func(id string, roi *types.ROI, config map[string]any, _ core.RuleFactoryDeps) core.Rule {
		threshold := 60
		classFilter := ""
		cooldown := 5 * time.Second
		if config != nil {
			if v, ok := config["proximity_threshold"]; ok {
				if n, ok := toInt(v); ok {
					threshold = n
				}
			}
			if v, ok := config["class_filter"]; ok {
				if s, ok := v.(string); ok {
					classFilter = s
				}
			}
			if v, ok := config["cooldown"]; ok {
				if f, ok := toFloat64(v); ok && f > 0 {
					cooldown = time.Duration(f) * time.Second
				}
			}
		}
		return rules.NewProximityRule(id, roi, threshold, classFilter, cooldown)
	})

	// dsl
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               "dsl",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "DSL 规则",
		Description:        "Custom DSL-based rule with conditions and actions",
		Category:           "custom",
		EventType:          string(events.EventCustom),
		EventPriority:      events.PriorityString(events.PriorityNormal),
		TriggerEvent:       string(core.TriggerEventEnterRegion),
		RequiresData:       []core.DataKey{core.DataDetections},
		RequiresCapability: []core.CapabilityID{"tracking"},
		ConfigZero:         DslConfig{},
	}, func(id string, roi *types.ROI, config map[string]any, deps core.RuleFactoryDeps) core.Rule {
		polyData := ROIPolygonData{
			ID:     roi.ID,
			Name:   roi.Name,
			Rule:   "dsl",
			Config: config,
		}
		rule, err := dslRuleFromConfig(polyData, deps.ROIManager)
		if err == nil {
			return rule
		}
		// M26: DSL 规则解析失败是关键问题，记录 warn 日志而非静默返回 nil
		logger.Warnw("dsl rule construction failed, skipping rule",
			"ruleID", id, "roiID", roi.ID, "roiName", roi.Name, "error", err,
		)
		return nil
	})
}
