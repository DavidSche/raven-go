package filter

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFilterConfig_DefaultZeroValue(t *testing.T) {
	cfg := FilterConfig{}
	if cfg.MinBoxSize != 0 {
		t.Errorf("Default MinBoxSize = %d, want 0", cfg.MinBoxSize)
	}
	if cfg.MinConf != 0 {
		t.Errorf("Default MinConf = %f, want 0", cfg.MinConf)
	}
	if cfg.MaxObjects != 0 {
		t.Errorf("Default MaxObjects = %d, want 0", cfg.MaxObjects)
	}
	if cfg.FilterClasses != nil {
		t.Errorf("Default FilterClasses = %v, want nil", cfg.FilterClasses)
	}
	if cfg.MinFrames != 0 {
		t.Errorf("Default MinFrames = %d, want 0", cfg.MinFrames)
	}
	if cfg.CooldownMs != 0 {
		t.Errorf("Default CooldownMs = %d, want 0", cfg.CooldownMs)
	}
}

func TestFilterConfig_JSONUnmarshal(t *testing.T) {
	jsonStr := `{
		"min_box_size": 10,
		"min_conf": 0.5,
		"max_objects": 50,
		"classes": [1, 2, 3],
		"min_frames": 3,
		"cooldown_ms": 1000
	}`

	var cfg FilterConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if cfg.MinBoxSize != 10 {
		t.Errorf("MinBoxSize = %d, want 10", cfg.MinBoxSize)
	}
	if cfg.MinConf != 0.5 {
		t.Errorf("MinConf = %f, want 0.5", cfg.MinConf)
	}
	if cfg.MaxObjects != 50 {
		t.Errorf("MaxObjects = %d, want 50", cfg.MaxObjects)
	}
	if len(cfg.FilterClasses) != 3 || cfg.FilterClasses[0] != 1 || cfg.FilterClasses[1] != 2 || cfg.FilterClasses[2] != 3 {
		t.Errorf("FilterClasses = %v, want [1 2 3]", cfg.FilterClasses)
	}
	if cfg.MinFrames != 3 {
		t.Errorf("MinFrames = %d, want 3", cfg.MinFrames)
	}
	if cfg.CooldownMs != 1000 {
		t.Errorf("CooldownMs = %d, want 1000", cfg.CooldownMs)
	}
}

func TestFilterConfig_JSONRoundTrip(t *testing.T) {
	original := FilterConfig{
		MinBoxSize:    20,
		MinConf:       0.75,
		MaxObjects:    100,
		FilterClasses: []int{2, 4, 6, 8},
		MinFrames:     5,
		CooldownMs:    2000,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded FilterConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch:\n  original: %+v\n  decoded:  %+v", original, decoded)
	}
}

func TestFilterConfig_PartialUpdate(t *testing.T) {
	// Unmarshal should only set the fields present in JSON
	jsonStr := `{"min_conf": 0.9}`

	var cfg FilterConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if cfg.MinConf != 0.9 {
		t.Errorf("MinConf = %f, want 0.9", cfg.MinConf)
	}
	// Other fields should remain zero values
	if cfg.MinBoxSize != 0 {
		t.Errorf("MinBoxSize should remain 0 after partial update, got %d", cfg.MinBoxSize)
	}
	if cfg.FilterClasses != nil {
		t.Errorf("FilterClasses should remain nil after partial update, got %v", cfg.FilterClasses)
	}
}

func TestFilterConfig_FieldBounds(t *testing.T) {
	// Verify that values at the tag-defined boundaries are valid (Go has no runtime enforcement)
	tests := []struct {
		name string
		json string
		cfg  FilterConfig
	}{
		{
			name: "min_box_size at lower bound",
			json: `{"min_box_size": 0}`,
			cfg:  FilterConfig{MinBoxSize: 0},
		},
		{
			name: "min_box_size at upper bound",
			json: `{"min_box_size": 1000}`,
			cfg:  FilterConfig{MinBoxSize: 1000},
		},
		{
			name: "min_conf at lower bound",
			json: `{"min_conf": 0}`,
			cfg:  FilterConfig{MinConf: 0},
		},
		{
			name: "min_conf at upper bound",
			json: `{"min_conf": 1}`,
			cfg:  FilterConfig{MinConf: 1},
		},
		{
			name: "max_objects at zero (unlimited)",
			json: `{"max_objects": 0}`,
			cfg:  FilterConfig{MaxObjects: 0},
		},
		{
			name: "max_objects at upper bound",
			json: `{"max_objects": 1000}`,
			cfg:  FilterConfig{MaxObjects: 1000},
		},
		{
			name: "empty classes slice",
			json: `{"classes": []}`,
			cfg:  FilterConfig{FilterClasses: []int{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg FilterConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.cfg) {
				t.Errorf("Got %+v, want %+v", cfg, tt.cfg)
			}
		})
	}
}

func TestFilterConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(FilterConfig{})

	fields := map[string]string{
		"MinBoxSize":    "min_box_size",
		"MinConf":       "min_conf",
		"MaxObjects":    "max_objects",
		"FilterClasses": "classes",
		"MinFrames":     "min_frames",
		"CooldownMs":    "cooldown_ms",
	}

	for fieldName, expectedTag := range fields {
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			t.Errorf("Field %s not found", fieldName)
			continue
		}
		if tag := field.Tag.Get("json"); tag != expectedTag {
			t.Errorf("Field %s json tag = %q, want %q", fieldName, tag, expectedTag)
		}
		// Verify raven_class_selector on FilterClasses
		if fieldName == "FilterClasses" {
			if tag := field.Tag.Get("raven_class_selector"); tag != "true" {
				t.Errorf("FilterClasses raven_class_selector tag = %q, want %q", tag, "true")
			}
		}
	}
}
