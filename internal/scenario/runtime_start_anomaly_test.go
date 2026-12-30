package scenario

import (
	"sort"
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestChannelRuntimeStart_ResolvesAnomalyPrimaryTask(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.Models = map[string]config.ModelConfig{
		"anomaly-model": {
			Task: "anomaly",
			AnomalyContext: &config.AnomalyContextConfig{
				DeploymentBindingID: "binding-1",
				StreamID:            "stream-1",
				ROIPolicyHash:       "hash-1",
				ROIPolicyVersion:    "v1",
			},
		},
	}
	cfg.Pipeline = &config.PipelineConfig{
		Stages: []config.StageConfig{
			{Name: "filter", Enabled: true},
			{Name: "tracker", Enabled: true},
			{Name: "dwell_time", Enabled: true},
		},
	}

	rt, svc := newLifecycleRuntime(t, cfg)
	rt.resolvedCfg = config.ResolvedChannelConfig{ModelKey: "anomaly-model"}
	rt.State = RuntimeStateInit
	if rt.inferenceSvc == nil {
		t.Fatal("runtime inference service was not injected")
	}

	if err := rt.Start(); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	t.Cleanup(func() {
		rt.Stop()
	})

	rt.mu.RLock()
	tp, exists := rt.TaskPipelines["anomaly"]
	rt.mu.RUnlock()
	if !exists {
		t.Fatalf("TaskPipelines keys = %v, want anomaly", pipelineKeys(rt))
	}
	if tp.TaskType != "anomaly" || tp.ModelKey != "anomaly-model" {
		t.Fatalf("pipeline = (%s, %s), want (anomaly, anomaly-model)", tp.TaskType, tp.ModelKey)
	}
	if tp.Pipeline.Tracker != nil {
		t.Fatal("anomaly primary pipeline started an object tracker")
	}
	for _, stage := range tp.Pipeline.GetStages() {
		if stage.Name() == "tracker" || stage.Name() == "motion_compensation" || stage.Name() == "dwell_time" {
			t.Fatalf("anomaly primary pipeline contains identity stage %q", stage.Name())
		}
	}

	callbackModelKeys := svc.registeredModelKeys()
	if len(callbackModelKeys) != 1 || callbackModelKeys[0] != "anomaly-model" {
		t.Fatalf("registered callback model keys = %v, want [anomaly-model]", callbackModelKeys)
	}
}

func pipelineKeys(rt *ChannelRuntime) []string {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	keys := make([]string, 0, len(rt.TaskPipelines))
	for key := range rt.TaskPipelines {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
