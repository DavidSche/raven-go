package core

import (
	"encoding/json"
	"testing"
)

// ─── ParseConfig tests ────────────────────────────────────────────────────

func TestParseConfig_BasicTypes(t *testing.T) {
	type TestConfig struct {
		Name    string  `json:"name"`
		Count   int     `json:"count"`
		Ratio   float64 `json:"ratio"`
		Enabled bool    `json:"enabled"`
	}

	params := map[string]any{
		"name":    "test",
		"count":   float64(42), // JSON numbers come as float64
		"ratio":   0.75,
		"enabled": true,
	}

	cfg, err := ParseConfig[TestConfig](params)
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}

	if cfg.Name != "test" {
		t.Errorf("Name = %q, want %q", cfg.Name, "test")
	}
	if cfg.Count != 42 {
		t.Errorf("Count = %d, want %d", cfg.Count, 42)
	}
	if cfg.Ratio != 0.75 {
		t.Errorf("Ratio = %f, want %f", cfg.Ratio, 0.75)
	}
	if !cfg.Enabled {
		t.Errorf("Enabled = false, want true")
	}
}

func TestParseConfig_Defaults(t *testing.T) {
	type TestConfig struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}

	// Missing fields should get zero values
	params := map[string]any{
		"name": "partial",
	}

	cfg, err := ParseConfig[TestConfig](params)
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}

	if cfg.Name != "partial" {
		t.Errorf("Name = %q, want %q", cfg.Name, "partial")
	}
	if cfg.Count != 0 {
		t.Errorf("Count = %d, want 0 (zero value)", cfg.Count)
	}
}

func TestParseConfig_SliceField(t *testing.T) {
	type TestConfig struct {
		Classes []int `json:"classes"`
	}

	params := map[string]any{
		"classes": []any{float64(1), float64(2), float64(3)},
	}

	cfg, err := ParseConfig[TestConfig](params)
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}

	if len(cfg.Classes) != 3 {
		t.Fatalf("Classes len = %d, want 3", len(cfg.Classes))
	}
	// JSON unmarshal converts float64 to int
	if cfg.Classes[0] != 1 || cfg.Classes[1] != 2 || cfg.Classes[2] != 3 {
		t.Errorf("Classes = %v, want [1 2 3]", cfg.Classes)
	}
}

func TestParseConfig_EmptyParams(t *testing.T) {
	type TestConfig struct {
		Name string `json:"name"`
	}

	cfg, err := ParseConfig[TestConfig](map[string]any{})
	if err != nil {
		t.Fatalf("ParseConfig failed: %v", err)
	}
	if cfg.Name != "" {
		t.Errorf("Name = %q, want empty string", cfg.Name)
	}
}

// ─── GenerateSchema tests ─────────────────────────────────────────────────

func TestGenerateSchema_BasicTypes(t *testing.T) {
	type TestConfig struct {
		Name    string  `json:"name" title:"Name" desc:"The name" default:"hello"`
		Count   int     `json:"count" title:"Count" minimum:"0" maximum:"100"`
		Ratio   float64 `json:"ratio" minimum:"0" maximum:"1" raven_step:"0.05"`
		Enabled bool    `json:"enabled" default:"true"`
	}

	schema, err := GenerateSchema(TestConfig{})
	if err != nil {
		t.Fatalf("GenerateSchema failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(schema, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}

	props, ok := parsed["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema missing properties")
	}

	// Check string field
	nameProp := props["name"].(map[string]any)
	if nameProp["type"] != "string" {
		t.Errorf("name type = %v, want string", nameProp["type"])
	}
	if nameProp["title"] != "Name" {
		t.Errorf("name title = %v, want Name", nameProp["title"])
	}
	if nameProp["default"] != "hello" {
		t.Errorf("name default = %v, want hello", nameProp["default"])
	}

	// Check integer field
	countProp := props["count"].(map[string]any)
	if countProp["type"] != "integer" {
		t.Errorf("count type = %v, want integer", countProp["type"])
	}

	// Check number field with raven_step
	ratioProp := props["ratio"].(map[string]any)
	if ratioProp["type"] != "number" {
		t.Errorf("ratio type = %v, want number", ratioProp["type"])
	}
	if ratioProp["raven_step"] != 0.05 {
		t.Errorf("ratio raven_step = %v, want 0.05", ratioProp["raven_step"])
	}

	// Check boolean field
	enabledProp := props["enabled"].(map[string]any)
	if enabledProp["type"] != "boolean" {
		t.Errorf("enabled type = %v, want boolean", enabledProp["type"])
	}
}

func TestGenerateSchema_ArrayField(t *testing.T) {
	type TestConfig struct {
		Classes []int    `json:"classes" title:"Classes"`
		Tags    []string `json:"tags" title:"Tags"`
	}

	schema, err := GenerateSchema(TestConfig{})
	if err != nil {
		t.Fatalf("GenerateSchema failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(schema, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}

	props := parsed["properties"].(map[string]any)

	// Integer array
	classesProp := props["classes"].(map[string]any)
	if classesProp["type"] != "array" {
		t.Errorf("classes type = %v, want array", classesProp["type"])
	}
	items := classesProp["items"].(map[string]any)
	if items["type"] != "integer" {
		t.Errorf("classes items type = %v, want integer", items["type"])
	}

	// String array
	tagsProp := props["tags"].(map[string]any)
	if tagsProp["type"] != "array" {
		t.Errorf("tags type = %v, want array", tagsProp["type"])
	}
	tagItems := tagsProp["items"].(map[string]any)
	if tagItems["type"] != "string" {
		t.Errorf("tags items type = %v, want string", tagItems["type"])
	}
}

func TestGenerateSchema_RavenExtensions(t *testing.T) {
	type TestConfig struct {
		ZoneRef string `json:"zone_ref" raven_ref:"asset" raven_asset_kind:"polygon"`
		RuleRef string `json:"rule_ref" raven_ref:"rule"`
		Classes []int  `json:"classes" raven_class_selector:"true"`
		Method  string `json:"method" raven_widget:"select" enum:"median,mean,mode"`
	}

	schema, err := GenerateSchema(TestConfig{})
	if err != nil {
		t.Fatalf("GenerateSchema failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(schema, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}

	props := parsed["properties"].(map[string]any)

	// raven_ref: asset
	zoneProp := props["zone_ref"].(map[string]any)
	if zoneProp["raven-ref"] != "asset" {
		t.Errorf("zone_ref raven-ref = %v, want asset", zoneProp["raven-ref"])
	}
	if zoneProp["raven_asset_kind"] != "polygon" {
		t.Errorf("zone_ref raven_asset_kind = %v, want polygon", zoneProp["raven_asset_kind"])
	}

	// raven_ref: rule
	ruleProp := props["rule_ref"].(map[string]any)
	if ruleProp["raven-ref"] != "rule" {
		t.Errorf("rule_ref raven-ref = %v, want rule", ruleProp["raven-ref"])
	}

	// raven_class_selector
	classesProp := props["classes"].(map[string]any)
	if classesProp["raven_class_selector"] != true {
		t.Errorf("classes raven_class_selector = %v, want true", classesProp["raven_class_selector"])
	}

	// raven_widget + enum
	methodProp := props["method"].(map[string]any)
	if methodProp["raven_widget"] != "select" {
		t.Errorf("method raven_widget = %v, want select", methodProp["raven_widget"])
	}
	enumVals := methodProp["enum"].([]any)
	if len(enumVals) != 3 || enumVals[0] != "median" {
		t.Errorf("method enum = %v, want [median mean mode]", enumVals)
	}
}

func TestGenerateSchema_RequiredFields(t *testing.T) {
	type TestConfig struct {
		Name  string `json:"name" required:"true"`
		Count int    `json:"count"`
	}

	schema, err := GenerateSchema(TestConfig{})
	if err != nil {
		t.Fatalf("GenerateSchema failed: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(schema, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}

	required, ok := parsed["required"].([]any)
	if !ok {
		t.Fatal("schema missing required array")
	}
	if len(required) != 1 || required[0] != "name" {
		t.Errorf("required = %v, want [name]", required)
	}
}

// ─── SchemaRegistry tests ─────────────────────────────────────────────────

func TestSchemaRegistry_GetByDomainKindName(t *testing.T) {
	type TestConfig struct {
		Name string `json:"name" title:"Name"`
	}

	registry, err := NewSchemaRegistry(map[string]any{
		"test_stage": TestConfig{},
	})
	if err != nil {
		t.Fatalf("NewSchemaRegistry failed: %v", err)
	}

	entry, ok := registry.GetByDomainKindName("component", "stage", "test_stage")
	if !ok {
		t.Fatal("schema not found for test_stage")
	}

	var parsed map[string]any
	if err := json.Unmarshal(entry.Schema, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}

	props := parsed["properties"].(map[string]any)
	if _, ok := props["name"]; !ok {
		t.Error("schema missing 'name' property")
	}
}

func TestSchemaRegistry_MissingStage(t *testing.T) {
	registry, err := NewSchemaRegistry(map[string]any{})
	if err != nil {
		t.Fatalf("NewSchemaRegistry failed: %v", err)
	}
	_, ok := registry.GetByDomainKindName("component", "stage", "nonexistent")
	if ok {
		t.Error("expected schema not found for nonexistent stage")
	}
}
