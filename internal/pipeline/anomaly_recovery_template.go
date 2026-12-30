package pipeline

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/types"
)

func init() {
	core.RegisterTemplate(core.TemplateDescriptor{
		Type:               core.TemplateTypeRule,
		Name:               AnomalyRecoveryRuleType,
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Anomaly Recovery",
		Description:        "Emitted after the image-level anomaly score returns below its calibrated threshold",
		Category:           "anomaly",
		EventType:          string(events.EventType("anomaly_recovery")),
		EventPriority:      events.PriorityString(events.PriorityNormal),
		TriggerEvent:       string(core.TriggerEventEnterRegion),
		RequiresData:       []core.DataKey{core.DataAnomaly},
		RequiresCapability: []core.CapabilityID{"anomaly_detection"},
	}, func(string, *types.ROI, map[string]any, core.RuleFactoryDeps) core.Rule { return nil })
}
