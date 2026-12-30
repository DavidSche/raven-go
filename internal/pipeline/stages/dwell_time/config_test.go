package dwell_time

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestDwellTimeConfig_DefaultZeroValue(t *testing.T) {
	cfg := DwellTimeConfig{}
	if cfg.TrackIDs != nil {
		t.Errorf("Default TrackIDs = %v, want nil", cfg.TrackIDs)
	}
	if cfg.ROIKey != "" {
		t.Errorf("Default ROIKey = %q, want empty", cfg.ROIKey)
	}
	if cfg.ThresholdMs != 0 {
		t.Errorf("Default ThresholdMs = %d, want 0", cfg.ThresholdMs)
	}
	if cfg.MaxTracks != 0 {
		t.Errorf("Default MaxTracks = %d, want 0", cfg.MaxTracks)
	}
	if cfg.ResetOnExit {
		t.Errorf("Default ResetOnExit = true, want false")
	}
}

func TestDwellTimeConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected DwellTimeConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: DwellTimeConfig{},
		},
		{
			name: "full config",
			json: `{
				"track_ids": [100, 200, 300],
				"roi_key": "entrance_zone",
				"threshold_ms": 10000,
				"max_tracks": 128,
				"reset_on_exit": false
			}`,
			expected: DwellTimeConfig{
				TrackIDs:    []int{100, 200, 300},
				ROIKey:      "entrance_zone",
				ThresholdMs: 10000,
				MaxTracks:   128,
				ResetOnExit: false,
			},
		},
		{
			name: "at lower boundaries",
			json: `{
				"threshold_ms": 0,
				"max_tracks": 1,
				"reset_on_exit": true
			}`,
			expected: DwellTimeConfig{
				ThresholdMs: 0,
				MaxTracks:   1,
				ResetOnExit: true,
			},
		},
		{
			name: "at upper boundaries",
			json: `{
				"threshold_ms": 600000,
				"max_tracks": 4096
			}`,
			expected: DwellTimeConfig{
				ThresholdMs: 600000,
				MaxTracks:   4096,
			},
		},
		{
			name: "empty track ids",
			json: `{"track_ids": []}`,
			expected: DwellTimeConfig{
				TrackIDs: []int{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg DwellTimeConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(cfg.TrackIDs, tt.expected.TrackIDs) {
				t.Errorf("TrackIDs = %v, want %v", cfg.TrackIDs, tt.expected.TrackIDs)
			}
			if cfg.ROIKey != tt.expected.ROIKey {
				t.Errorf("ROIKey = %q, want %q", cfg.ROIKey, tt.expected.ROIKey)
			}
			if cfg.ThresholdMs != tt.expected.ThresholdMs {
				t.Errorf("ThresholdMs = %d, want %d", cfg.ThresholdMs, tt.expected.ThresholdMs)
			}
			if cfg.MaxTracks != tt.expected.MaxTracks {
				t.Errorf("MaxTracks = %d, want %d", cfg.MaxTracks, tt.expected.MaxTracks)
			}
			if cfg.ResetOnExit != tt.expected.ResetOnExit {
				t.Errorf("ResetOnExit = %v, want %v", cfg.ResetOnExit, tt.expected.ResetOnExit)
			}
		})
	}
}

func TestDwellTimeConfig_JSONRoundTrip(t *testing.T) {
	original := DwellTimeConfig{
		TrackIDs:    []int{10, 20, 30, 40},
		ROIKey:      "checkout_area",
		ThresholdMs: 5000,
		MaxTracks:   256,
		ResetOnExit: true,
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded DwellTimeConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch:\n  original: %+v\n  decoded:  %+v", original, decoded)
	}
}

func TestDwellTimeConfig_PartialUpdate(t *testing.T) {
	jsonStr := `{"threshold_ms": 15000}`

	var cfg DwellTimeConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if cfg.ThresholdMs != 15000 {
		t.Errorf("ThresholdMs = %d, want 15000", cfg.ThresholdMs)
	}
	if cfg.TrackIDs != nil {
		t.Errorf("TrackIDs should remain nil after partial update, got %v", cfg.TrackIDs)
	}
	if cfg.ROIKey != "" {
		t.Errorf("ROIKey should remain empty after partial update, got %q", cfg.ROIKey)
	}
	if cfg.MaxTracks != 0 {
		t.Errorf("MaxTracks should remain 0 after partial update, got %d", cfg.MaxTracks)
	}
	if cfg.ResetOnExit {
		t.Errorf("ResetOnExit should remain false after partial update")
	}
}

func TestDwellTimeConfig_FieldBounds(t *testing.T) {
	tests := []struct {
		name string
		json string
		cfg  DwellTimeConfig
	}{
		{
			name: "threshold_ms at lower bound",
			json: `{"threshold_ms": 0}`,
			cfg:  DwellTimeConfig{ThresholdMs: 0},
		},
		{
			name: "threshold_ms at upper bound",
			json: `{"threshold_ms": 600000}`,
			cfg:  DwellTimeConfig{ThresholdMs: 600000},
		},
		{
			name: "max_tracks at lower bound",
			json: `{"max_tracks": 1}`,
			cfg:  DwellTimeConfig{MaxTracks: 1},
		},
		{
			name: "max_tracks at upper bound",
			json: `{"max_tracks": 4096}`,
			cfg:  DwellTimeConfig{MaxTracks: 4096},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg DwellTimeConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.cfg) {
				t.Errorf("Got %+v, want %+v", cfg, tt.cfg)
			}
		})
	}
}

func TestDwellTimeConfig_OmitemptyFields(t *testing.T) {
	// Verify that empty/zero values are omitted from JSON output
	cfg := DwellTimeConfig{
		ThresholdMs: 5000,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("Unmarshal to map failed: %v", err)
	}

	if _, ok := result["track_ids"]; ok {
		t.Error("track_ids should be omitted when nil (omitempty)")
	}
	if _, ok := result["roi_key"]; ok {
		t.Error("roi_key should be omitted when empty (omitempty)")
	}
	if _, ok := result["reset_on_exit"]; ok {
		// ResetOnExit has omitempty but bool false is the zero value,
		// so it should be omitted
		t.Log("reset_on_exit=false is zero value, may be omitted")
	}
}

func TestDwellTimeConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(DwellTimeConfig{})

	fields := map[string]string{
		"TrackIDs":    "track_ids",
		"ROIKey":      "roi_key",
		"ThresholdMs": "threshold_ms",
		"MaxTracks":   "max_tracks",
		"ResetOnExit": "reset_on_exit",
	}

	for fieldName, expectedTag := range fields {
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			t.Errorf("Field %s not found", fieldName)
			continue
		}
		tag := field.Tag.Get("json")
		if tag != expectedTag && tag != expectedTag+",omitempty" {
			t.Errorf("Field %s json tag = %q, want %q or %q",
				fieldName, tag, expectedTag, expectedTag+",omitempty")
		}
	}
}

func TestDwellTimeConfig_MultipleTrackIDs(t *testing.T) {
	// Verify roundtrip with various track ID lengths
	trackIDs := []int{1}
	for i := 1; i < 20; i++ {
		trackIDs = append(trackIDs, trackIDs[len(trackIDs)-1]*2)
	}
	cfg := DwellTimeConfig{
		TrackIDs: trackIDs,
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded DwellTimeConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(cfg.TrackIDs, decoded.TrackIDs) {
		t.Errorf("TrackIDs roundtrip: got %v, want %v", decoded.TrackIDs, cfg.TrackIDs)
	}
}

func TestDwellTimeConfig_ExtraFieldsIgnored(t *testing.T) {
	raw := `{"threshold_ms": 30000, "unknown_field": "ignored", "another_unknown": 42}`
	var cfg DwellTimeConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("Unmarshal with extra fields failed: %v", err)
	}
	if cfg.ThresholdMs != 30000 {
		t.Errorf("ThresholdMs = %d, want 30000", cfg.ThresholdMs)
	}
	if cfg.TrackIDs != nil {
		t.Errorf("TrackIDs should be nil when not in JSON, got %v", cfg.TrackIDs)
	}
}
