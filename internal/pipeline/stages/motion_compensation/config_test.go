package motion_compensation

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMotionCompensationConfig_DefaultZeroValue(t *testing.T) {
	cfg := MotionCompensationConfig{}
	if cfg.MaxLagMs != 0 {
		t.Errorf("Default MaxLagMs = %d, want 0", cfg.MaxLagMs)
	}
}

func TestMotionCompensationConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected MotionCompensationConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: MotionCompensationConfig{MaxLagMs: 0},
		},
		{
			name:     "typical value",
			json:     `{"max_lag_ms": 500}`,
			expected: MotionCompensationConfig{MaxLagMs: 500},
		},
		{
			name:     "zero lag (disabled)",
			json:     `{"max_lag_ms": 0}`,
			expected: MotionCompensationConfig{MaxLagMs: 0},
		},
		{
			name:     "upper bound",
			json:     `{"max_lag_ms": 5000}`,
			expected: MotionCompensationConfig{MaxLagMs: 5000},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg MotionCompensationConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if cfg.MaxLagMs != tt.expected.MaxLagMs {
				t.Errorf("MaxLagMs = %d, want %d", cfg.MaxLagMs, tt.expected.MaxLagMs)
			}
		})
	}
}

func TestMotionCompensationConfig_JSONRoundTrip(t *testing.T) {
	original := MotionCompensationConfig{MaxLagMs: 250}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded MotionCompensationConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestMotionCompensationConfig_StructTags(t *testing.T) {
	field, ok := reflect.TypeOf(MotionCompensationConfig{}).FieldByName("MaxLagMs")
	if !ok {
		t.Fatal("MaxLagMs field not found")
	}
	if tag := field.Tag.Get("json"); tag != "max_lag_ms" {
		t.Errorf("json tag = %q, want %q", tag, "max_lag_ms")
	}
}
