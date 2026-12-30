package tracker

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestTrackerConfig_DefaultZeroValue(t *testing.T) {
	cfg := TrackerConfig{}
	if cfg.TrackThresh != 0 {
		t.Errorf("Default TrackThresh = %f, want 0", cfg.TrackThresh)
	}
	if cfg.MatchThresh != 0 {
		t.Errorf("Default MatchThresh = %f, want 0", cfg.MatchThresh)
	}
	if cfg.MinHits != 0 {
		t.Errorf("Default MinHits = %d, want 0", cfg.MinHits)
	}
	if cfg.MaxAge != 0 {
		t.Errorf("Default MaxAge = %d, want 0", cfg.MaxAge)
	}
}

func TestTrackerConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected TrackerConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: TrackerConfig{},
		},
		{
			name:     "full config",
			json:     `{"track_thresh": 0.6, "match_thresh": 0.85, "min_hits": 5, "max_age": 60}`,
			expected: TrackerConfig{TrackThresh: 0.6, MatchThresh: 0.85, MinHits: 5, MaxAge: 60},
		},
		{
			name:     "at boundaries",
			json:     `{"track_thresh": 0, "match_thresh": 0, "min_hits": 1, "max_age": 1}`,
			expected: TrackerConfig{TrackThresh: 0, MatchThresh: 0, MinHits: 1, MaxAge: 1},
		},
		{
			name:     "at upper bounds",
			json:     `{"track_thresh": 1, "match_thresh": 1, "min_hits": 30, "max_age": 300}`,
			expected: TrackerConfig{TrackThresh: 1, MatchThresh: 1, MinHits: 30, MaxAge: 300},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg TrackerConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if math.Abs(cfg.TrackThresh-tt.expected.TrackThresh) > 1e-9 {
				t.Errorf("TrackThresh = %f, want %f", cfg.TrackThresh, tt.expected.TrackThresh)
			}
			if math.Abs(cfg.MatchThresh-tt.expected.MatchThresh) > 1e-9 {
				t.Errorf("MatchThresh = %f, want %f", cfg.MatchThresh, tt.expected.MatchThresh)
			}
			if cfg.MinHits != tt.expected.MinHits {
				t.Errorf("MinHits = %d, want %d", cfg.MinHits, tt.expected.MinHits)
			}
			if cfg.MaxAge != tt.expected.MaxAge {
				t.Errorf("MaxAge = %d, want %d", cfg.MaxAge, tt.expected.MaxAge)
			}
		})
	}
}

func TestTrackerConfig_JSONRoundTrip(t *testing.T) {
	original := TrackerConfig{
		TrackThresh: 0.5,
		MatchThresh: 0.8,
		MinHits:     3,
		MaxAge:      30,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded TrackerConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestTrackerConfig_PartialUpdate(t *testing.T) {
	jsonStr := `{"match_thresh": 0.9}`

	var cfg TrackerConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if math.Abs(cfg.MatchThresh-0.9) > 1e-9 {
		t.Errorf("MatchThresh = %f, want 0.9", cfg.MatchThresh)
	}
	if cfg.TrackThresh != 0 {
		t.Errorf("TrackThresh should remain 0 after partial update, got %f", cfg.TrackThresh)
	}
	if cfg.MinHits != 0 {
		t.Errorf("MinHits should remain 0 after partial update, got %d", cfg.MinHits)
	}
}

func TestTrackerConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(TrackerConfig{})

	fields := map[string]string{
		"TrackThresh": "track_thresh",
		"MatchThresh": "match_thresh",
		"MinHits":     "min_hits",
		"MaxAge":      "max_age",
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
}
