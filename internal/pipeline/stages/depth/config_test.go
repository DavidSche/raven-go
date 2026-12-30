package depth

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestDepthConfig_DefaultZeroValue(t *testing.T) {
	cfg := DepthConfig{}
	if cfg.ModelKey != "" {
		t.Errorf("Default ModelKey = %q, want empty string", cfg.ModelKey)
	}
}

func TestDepthConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected DepthConfig
	}{
		{
			name:     "empty object defaults to empty string",
			json:     `{}`,
			expected: DepthConfig{ModelKey: ""},
		},
		{
			name:     "explicit model key",
			json:     `{"model_key": "depth_anything_v2"}`,
			expected: DepthConfig{ModelKey: "depth_anything_v2"},
		},
		{
			name:     "empty string model key",
			json:     `{"model_key": ""}`,
			expected: DepthConfig{ModelKey: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg DepthConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if cfg.ModelKey != tt.expected.ModelKey {
				t.Errorf("ModelKey = %q, want %q", cfg.ModelKey, tt.expected.ModelKey)
			}
		})
	}
}

func TestDepthConfig_JSONRoundTrip(t *testing.T) {
	original := DepthConfig{ModelKey: "depth_anything_v3"}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded DepthConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestDepthConfig_StructTags(t *testing.T) {
	field, ok := reflect.TypeOf(DepthConfig{}).FieldByName("ModelKey")
	if !ok {
		t.Fatal("ModelKey field not found")
	}

	if tag := field.Tag.Get("json"); tag != "model_key" {
		t.Errorf("json tag = %q, want %q", tag, "model_key")
	}

	// Verify raven_ref tag for frontend schema
	if tag := field.Tag.Get("raven_ref"); tag != "model" {
		t.Errorf("raven_ref tag = %q, want %q", tag, "model")
	}
}
