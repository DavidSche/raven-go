package seed

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestDefaultModels_NotEmpty(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			ModelsDir: "../models",
		},
	}
	models := defaultModels(cfg)
	if len(models) == 0 {
		t.Fatal("defaultModels() returned empty slice")
	}
}

func TestDefaultModels_UniqueIDs(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			ModelsDir: "../models",
		},
	}
	models := defaultModels(cfg)
	seen := make(map[string]bool)
	for _, m := range models {
		if seen[m.ID] {
			t.Errorf("duplicate model ID: %s", m.ID)
		}
		seen[m.ID] = true
	}
}

func TestDefaultModels_RequiredFields(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			ModelsDir: "../models",
		},
	}
	models := defaultModels(cfg)
	for _, m := range models {
		if m.ID == "" {
			t.Error("model with empty ID found")
		}
		if m.Type == "" {
			t.Errorf("model %s has empty Type", m.ID)
		}
		if m.ModelPath == "" {
			t.Errorf("model %s has empty ModelPath", m.ID)
		}
		if m.InputSize <= 0 {
			t.Errorf("model %s has InputSize=%d", m.ID, m.InputSize)
		}
		if m.NumClasses <= 0 {
			t.Errorf("model %s has NumClasses=%d", m.ID, m.NumClasses)
		}
		if m.ConfThreshold <= 0 || m.ConfThreshold > 1 {
			t.Errorf("model %s has invalid ConfThreshold=%f", m.ID, m.ConfThreshold)
		}
	}
}

func TestDefaultModels_TaskTypes(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			ModelsDir: "../models",
		},
	}
	models := defaultModels(cfg)
	taskTypes := make(map[string]int)
	for _, m := range models {
		taskTypes[m.Task]++
	}
	// Should have at least detect, pose, seg, segmentation tasks
	if taskTypes["detect"] < 2 {
		t.Errorf("expected at least 2 detect models, got %d", taskTypes["detect"])
	}
	if taskTypes["pose"] < 1 {
		t.Error("expected at least 1 pose model")
	}
	if taskTypes["seg"] < 1 {
		t.Error("expected at least 1 seg model")
	}
}

func TestDefaultModels_SegmentationFlag(t *testing.T) {
	cfg := &config.Config{
		AI: config.AIConfig{
			ModelsDir: "../models",
		},
	}
	models := defaultModels(cfg)
	for _, m := range models {
		if m.Task == "seg" && !m.Segmentation {
			t.Errorf("model %s has task=seg but Segmentation=false", m.ID)
		}
		if m.Task == "segmentation" && !m.Segmentation {
			t.Errorf("model %s has task=segmentation but Segmentation=false", m.ID)
		}
	}
}

func TestDefaultProfiles_NotEmpty(t *testing.T) {
	profiles := defaultProfiles()
	if len(profiles) == 0 {
		t.Fatal("defaultProfiles() returned empty slice")
	}
}

func TestDefaultProfiles_UniqueNames(t *testing.T) {
	profiles := defaultProfiles()
	seen := make(map[string]bool)
	for _, p := range profiles {
		if seen[p.Name] {
			t.Errorf("duplicate profile name: %s", p.Name)
		}
		seen[p.Name] = true
	}
}

func TestDefaultProfiles_RequiredFields(t *testing.T) {
	profiles := defaultProfiles()
	for _, p := range profiles {
		if p.Name == "" {
			t.Error("profile with empty Name found")
		}
		if p.ModelKey == "" {
			t.Errorf("profile %s has empty ModelKey", p.Name)
		}
		if p.Pipeline == nil {
			t.Errorf("profile %s has nil Pipeline", p.Name)
			continue
		}
		if len(p.Pipeline.Stages) == 0 {
			t.Errorf("profile %s has empty Pipeline.Stages", p.Name)
		}
	}
}

func TestDefaultProfiles_PipelineStructure(t *testing.T) {
	profiles := defaultProfiles()
	for _, p := range profiles {
		if p.Pipeline == nil {
			continue
		}
		hasBroadcast := false
		for _, s := range p.Pipeline.Stages {
			if s.Name == "" {
				t.Errorf("profile %s has a stage with empty name", p.Name)
			}
			if s.Name == "broadcast" {
				hasBroadcast = true
			}
		}
		if !hasBroadcast {
			t.Errorf("profile %s is missing broadcast stage", p.Name)
		}
	}
}

func TestDefaultProfiles_TargetFPS(t *testing.T) {
	profiles := defaultProfiles()
	for _, p := range profiles {
		if p.TargetFPS != nil {
			if *p.TargetFPS <= 0 {
				t.Errorf("profile %s has invalid TargetFPS=%d", p.Name, *p.TargetFPS)
			}
		}
	}
}

func TestDefaultScenarios_NotEmpty(t *testing.T) {
	scenarios := defaultScenarios()
	if len(scenarios) == 0 {
		t.Fatal("defaultScenarios() returned empty slice")
	}
}

func TestDefaultScenarios_UniqueIDs(t *testing.T) {
	scenarios := defaultScenarios()
	seen := make(map[string]bool)
	for _, s := range scenarios {
		if seen[s.ID] {
			t.Errorf("duplicate scenario ID: %s", s.ID)
		}
		seen[s.ID] = true
	}
}

func TestDefaultScenarios_RequiredFields(t *testing.T) {
	scenarios := defaultScenarios()
	for _, s := range scenarios {
		if s.ID == "" {
			t.Error("scenario with empty ID found")
		}
		if s.Name == "" {
			t.Errorf("scenario %s has empty Name", s.ID)
		}
		if s.Status == "" {
			t.Errorf("scenario %s has empty Status", s.ID)
		}
		if s.DefaultPipeline == nil {
			t.Errorf("scenario %s has nil DefaultPipeline", s.ID)
			continue
		}
		if len(s.DefaultPipeline.Stages) == 0 {
			t.Errorf("scenario %s has empty Pipeline.DefaultPipeline.Stages", s.ID)
		}
	}
}

func TestDefaultScenarios_HasRules(t *testing.T) {
	scenarios := defaultScenarios()
	for _, s := range scenarios {
		if len(s.Rules) == 0 {
			t.Errorf("scenario %s (%s) has no rules defined", s.ID, s.Name)
		}
		for _, r := range s.Rules {
			if r.ID == "" {
				t.Errorf("scenario %s has a rule with empty ID", s.ID)
			}
			if r.Name == "" {
				t.Errorf("scenario %s has a rule with empty Name", s.ID)
			}
			if len(r.Then) == 0 {
				t.Errorf("rule %s in scenario %s has no actions (Then)", r.ID, s.ID)
			}
		}
	}
}

func TestDefaultScenarios_HasTags(t *testing.T) {
	scenarios := defaultScenarios()
	for _, s := range scenarios {
		if len(s.Tags) == 0 {
			t.Errorf("scenario %s (%s) has no tags", s.ID, s.Name)
		}
	}
}

func TestDefaultScenarios_StatusDraft(t *testing.T) {
	scenarios := defaultScenarios()
	for _, s := range scenarios {
		if s.Status != "draft" {
			t.Errorf("scenario %s has Status=%q; want %q", s.ID, s.Status, "draft")
		}
	}
}

func TestDefaultScenarios_DefaultPipelineHasBroadcast(t *testing.T) {
	scenarios := defaultScenarios()
	for _, s := range scenarios {
		if s.DefaultPipeline == nil {
			continue
		}
		hasBroadcast := false
		for _, stage := range s.DefaultPipeline.Stages {
			if stage.Name == "broadcast" {
				hasBroadcast = true
				break
			}
		}
		if !hasBroadcast {
			t.Errorf("scenario %s (%s) DefaultPipeline missing broadcast stage", s.ID, s.Name)
		}
	}
}
