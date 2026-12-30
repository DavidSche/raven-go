package broadcast

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBroadcastConfig_DefaultZeroValue(t *testing.T) {
	// Zero-value struct should be valid (default: enabled=false)
	cfg := BroadcastConfig{}
	if cfg.Enabled {
		t.Error("Default BroadcastConfig.Enabled should be false")
	}
}

func TestBroadcastConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected BroadcastConfig
	}{
		{
			name:     "empty object defaults to false",
			json:     `{}`,
			expected: BroadcastConfig{Enabled: false},
		},
		{
			name:     "explicit true",
			json:     `{"enabled": true}`,
			expected: BroadcastConfig{Enabled: true},
		},
		{
			name:     "explicit false",
			json:     `{"enabled": false}`,
			expected: BroadcastConfig{Enabled: false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg BroadcastConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if cfg.Enabled != tt.expected.Enabled {
				t.Errorf("Enabled = %v, want %v", cfg.Enabled, tt.expected.Enabled)
			}
		})
	}
}

func TestBroadcastConfig_JSONRoundTrip(t *testing.T) {
	original := BroadcastConfig{Enabled: true}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded BroadcastConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestBroadcastConfig_JSONFieldTag(t *testing.T) {
	// The struct tag default says "true", but Go zero-value is false.
	// The tag is informational for schema generation.
	// Verify the json field name via reflection.
	field, ok := reflect.TypeOf(BroadcastConfig{}).FieldByName("Enabled")
	if !ok {
		t.Fatal("Enabled field not found")
	}
	if field.Tag.Get("json") != "enabled" {
		t.Errorf("json tag = %q, want %q", field.Tag.Get("json"), "enabled")
	}
}
