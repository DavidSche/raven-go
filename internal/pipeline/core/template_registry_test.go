package core

import (
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestTemplateRegistry_RegisterAndGet(t *testing.T) {
	ResetTemplateRegistry()

	desc := TemplateDescriptor{
		Type:               TemplateTypeRule,
		Name:               "intrusion",
		Version:            "1.0.0",
		SchemaVersion:      1,
		Label:              "Intrusion",
		Description:        "Intrusion detection rule",
		Category:           "security",
		RequiresData:       []DataKey{"detections", "tracks"},
		RequiresCapability: []CapabilityID{"tracking"},
		Aliases:            []string{"intrude"},
		EventType:          "intrusion",
		EventPriority:      "critical",
		TriggerEvent:       "enter_region",
	}

	factory := func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule {
		return nil
	}

	RegisterTemplate(desc, factory)

	// Test GetTemplate by name
	got, ok := GetTemplate(TemplateTypeRule, "intrusion")
	if !ok {
		t.Fatal("expected to find intrusion template")
	}
	if got.Name != "intrusion" {
		t.Errorf("got name %q, want %q", got.Name, "intrusion")
	}

	// Test GetTemplate by alias
	gotAlias, ok := GetTemplate(TemplateTypeRule, "intrude")
	if !ok {
		t.Fatal("expected to find intrusion template via alias")
	}
	if gotAlias.Name != "intrusion" {
		t.Errorf("got name %q via alias, want %q", gotAlias.Name, "intrusion")
	}

	// Test GetTemplateFactory
	gotFactory, ok := GetTemplateFactory(TemplateTypeRule, "intrusion")
	if !ok {
		t.Fatal("expected to find factory for intrusion")
	}
	if gotFactory == nil {
		t.Error("factory should not be nil")
	}
}

func TestTemplateRegistry_Idempotent(t *testing.T) {
	ResetTemplateRegistry()

	desc := TemplateDescriptor{
		Type:          TemplateTypeRule,
		Name:          "test_rule",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Test",
		Category:      "test",
	}

	factory := func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule {
		return nil
	}

	RegisterTemplate(desc, factory)
	RegisterTemplate(desc, factory) // should be idempotent

	if TemplateCount(TemplateTypeRule) != 1 {
		t.Errorf("expected 1 rule template, got %d", TemplateCount(TemplateTypeRule))
	}
}

func TestTemplateRegistry_ListTemplates(t *testing.T) {
	ResetTemplateRegistry()

	for _, name := range []string{"beta_rule", "alpha_rule"} {
		RegisterTemplate(TemplateDescriptor{
			Type:          TemplateTypeRule,
			Name:          name,
			Version:       "1.0.0",
			SchemaVersion: 1,
			Label:         name,
			Category:      "test",
		}, func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule {
			return nil
		})
	}

	templates := ListTemplates(TemplateTypeRule)
	if len(templates) != 2 {
		t.Fatalf("expected 2 templates, got %d", len(templates))
	}
	// Should be sorted by name
	if templates[0].Name != "alpha_rule" || templates[1].Name != "beta_rule" {
		t.Errorf("expected sorted order, got %q, %q", templates[0].Name, templates[1].Name)
	}
}

func TestTemplateRegistry_ResolveName(t *testing.T) {
	ResetTemplateRegistry()

	RegisterTemplate(TemplateDescriptor{
		Type:          TemplateTypeRule,
		Name:          "proximity",
		Version:       "1.0.0",
		SchemaVersion: 1,
		Label:         "Proximity",
		Category:      "safety",
		Aliases:       []string{"prox"},
	}, func(id string, roi *types.ROI, config map[string]any, deps RuleFactoryDeps) Rule {
		return nil
	})

	// Resolve canonical name
	name, ok := ResolveTemplateName(TemplateTypeRule, "proximity")
	if !ok || name != "proximity" {
		t.Errorf("expected proximity, got %q, ok=%v", name, ok)
	}

	// Resolve alias
	name, ok = ResolveTemplateName(TemplateTypeRule, "prox")
	if !ok || name != "proximity" {
		t.Errorf("expected proximity via alias, got %q, ok=%v", name, ok)
	}

	// Non-existent
	_, ok = ResolveTemplateName(TemplateTypeRule, "nonexistent")
	if ok {
		t.Error("expected not found for nonexistent template")
	}
}
