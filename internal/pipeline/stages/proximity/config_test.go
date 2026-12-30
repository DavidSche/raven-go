package proximity

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestProximityConfig_DefaultZeroValue(t *testing.T) {
	cfg := ProximityConfig{}
	if cfg.SafeRatio != 0 {
		t.Errorf("Default SafeRatio = %f, want 0", cfg.SafeRatio)
	}
	if cfg.DangerRatio != 0 {
		t.Errorf("Default DangerRatio = %f, want 0", cfg.DangerRatio)
	}
	if cfg.DepthMethod != "" {
		t.Errorf("Default DepthMethod = %q, want empty string", cfg.DepthMethod)
	}
}

func TestProximityConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected ProximityConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: ProximityConfig{},
		},
		{
			name:     "full config",
			json:     `{"safe_ratio": 0.2, "danger_ratio": 0.8, "depth_method": "mean"}`,
			expected: ProximityConfig{SafeRatio: 0.2, DangerRatio: 0.8, DepthMethod: "mean"},
		},
		{
			name:     "at boundaries",
			json:     `{"safe_ratio": 0, "danger_ratio": 1, "depth_method": "min"}`,
			expected: ProximityConfig{SafeRatio: 0, DangerRatio: 1, DepthMethod: "min"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg ProximityConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if math.Abs(cfg.SafeRatio-tt.expected.SafeRatio) > 1e-9 {
				t.Errorf("SafeRatio = %f, want %f", cfg.SafeRatio, tt.expected.SafeRatio)
			}
			if math.Abs(cfg.DangerRatio-tt.expected.DangerRatio) > 1e-9 {
				t.Errorf("DangerRatio = %f, want %f", cfg.DangerRatio, tt.expected.DangerRatio)
			}
			if cfg.DepthMethod != tt.expected.DepthMethod {
				t.Errorf("DepthMethod = %q, want %q", cfg.DepthMethod, tt.expected.DepthMethod)
			}
		})
	}
}

func TestProximityConfig_JSONRoundTrip(t *testing.T) {
	original := ProximityConfig{
		SafeRatio:   0.15,
		DangerRatio: 0.7,
		DepthMethod: "median",
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded ProximityConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestProximityConfig_SafeDangerInvariant(t *testing.T) {
	// Document that SafeRatio <= DangerRatio is a logical invariant
	// but is NOT enforced at the Go level (tags are schema-only).
	t.Logf("SafeRatio=%.2f <= DangerRatio=%.2f: Go-level constraint not enforced", 0.8, 0.2)

	good := ProximityConfig{SafeRatio: 0.15, DangerRatio: 0.7}
	if good.SafeRatio > good.DangerRatio {
		t.Error("SafeRatio should be <= DangerRatio for valid config")
	}
}

func TestProximityConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(ProximityConfig{})

	fields := map[string]string{
		"SafeRatio":   "safe_ratio",
		"DangerRatio": "danger_ratio",
		"DepthMethod": "depth_method",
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
	}

	// Verify raven_widget on DepthMethod
	field, _ := typ.FieldByName("DepthMethod")
	if tag := field.Tag.Get("raven_widget"); tag != "select" {
		t.Errorf("DepthMethod raven_widget tag = %q, want %q", tag, "select")
	}
}
