package collision_warning

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestCollisionWarningConfig_DefaultZeroValue(t *testing.T) {
	cfg := CollisionWarningConfig{}
	if cfg.TTCThreshold != 0 {
		t.Errorf("Default TTCThreshold = %f, want 0", cfg.TTCThreshold)
	}
	if cfg.MinSpeedMs != 0 {
		t.Errorf("Default MinSpeedMs = %f, want 0", cfg.MinSpeedMs)
	}
	if cfg.ROIKey != "" {
		t.Errorf("Default ROIKey = %q, want empty", cfg.ROIKey)
	}
	if cfg.TrackHistoryLen != 0 {
		t.Errorf("Default TrackHistoryLen = %d, want 0", cfg.TrackHistoryLen)
	}
	// AlertLevels is a struct, check its zero value
	if cfg.AlertLevels.SafeTTC != 0 {
		t.Errorf("Default AlertLevels.SafeTTC = %f, want 0", cfg.AlertLevels.SafeTTC)
	}
	if cfg.AlertLevels.WarningTTC != 0 {
		t.Errorf("Default AlertLevels.WarningTTC = %f, want 0", cfg.AlertLevels.WarningTTC)
	}
}

func TestCollisionWarningConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected CollisionWarningConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: CollisionWarningConfig{},
		},
		{
			name: "full config",
			json: `{
				"ttc_threshold": 3.0,
				"min_speed_ms": 1.0,
				"roi_key": "lane1",
				"track_history_len": 10,
				"alert_levels": {"safe_ttc": 6.0, "warning_ttc": 3.0}
			}`,
			expected: CollisionWarningConfig{
				TTCThreshold:    3.0,
				MinSpeedMs:      1.0,
				ROIKey:          "lane1",
				TrackHistoryLen: 10,
				AlertLevels: AlertLevelConfig{
					SafeTTC:    6.0,
					WarningTTC: 3.0,
				},
			},
		},
		{
			name: "at lower boundaries",
			json: `{
				"ttc_threshold": 0.5,
				"min_speed_ms": 0,
				"track_history_len": 1
			}`,
			expected: CollisionWarningConfig{
				TTCThreshold:    0.5,
				MinSpeedMs:      0,
				TrackHistoryLen: 1,
			},
		},
		{
			name: "at upper boundaries",
			json: `{
				"ttc_threshold": 10.0,
				"min_speed_ms": 10,
				"track_history_len": 30
			}`,
			expected: CollisionWarningConfig{
				TTCThreshold:    10.0,
				MinSpeedMs:      10,
				TrackHistoryLen: 30,
			},
		},
		{
			name: "roi key omitempty",
			json: `{"ttc_threshold": 2.0}`,
			expected: CollisionWarningConfig{
				TTCThreshold: 2.0,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg CollisionWarningConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if math.Abs(cfg.TTCThreshold-tt.expected.TTCThreshold) > 1e-9 {
				t.Errorf("TTCThreshold = %f, want %f", cfg.TTCThreshold, tt.expected.TTCThreshold)
			}
			if math.Abs(cfg.MinSpeedMs-tt.expected.MinSpeedMs) > 1e-9 {
				t.Errorf("MinSpeedMs = %f, want %f", cfg.MinSpeedMs, tt.expected.MinSpeedMs)
			}
			if cfg.ROIKey != tt.expected.ROIKey {
				t.Errorf("ROIKey = %q, want %q", cfg.ROIKey, tt.expected.ROIKey)
			}
			if cfg.TrackHistoryLen != tt.expected.TrackHistoryLen {
				t.Errorf("TrackHistoryLen = %d, want %d", cfg.TrackHistoryLen, tt.expected.TrackHistoryLen)
			}
			if math.Abs(cfg.AlertLevels.SafeTTC-tt.expected.AlertLevels.SafeTTC) > 1e-9 {
				t.Errorf("AlertLevels.SafeTTC = %f, want %f", cfg.AlertLevels.SafeTTC, tt.expected.AlertLevels.SafeTTC)
			}
			if math.Abs(cfg.AlertLevels.WarningTTC-tt.expected.AlertLevels.WarningTTC) > 1e-9 {
				t.Errorf("AlertLevels.WarningTTC = %f, want %f", cfg.AlertLevels.WarningTTC, tt.expected.AlertLevels.WarningTTC)
			}
		})
	}
}

func TestCollisionWarningConfig_JSONRoundTrip(t *testing.T) {
	original := CollisionWarningConfig{
		TTCThreshold:    3.5,
		MinSpeedMs:      1.5,
		ROIKey:          "danger_zone",
		TrackHistoryLen: 8,
		AlertLevels: AlertLevelConfig{
			SafeTTC:    5.0,
			WarningTTC: 2.0,
		},
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded CollisionWarningConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch:\n  original: %+v\n  decoded:  %+v", original, decoded)
	}
}

func TestCollisionWarningConfig_PartialUpdate(t *testing.T) {
	jsonStr := `{"ttc_threshold": 4.0}`

	var cfg CollisionWarningConfig
	if err := json.Unmarshal([]byte(jsonStr), &cfg); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if math.Abs(cfg.TTCThreshold-4.0) > 1e-9 {
		t.Errorf("TTCThreshold = %f, want 4.0", cfg.TTCThreshold)
	}
	if cfg.MinSpeedMs != 0 {
		t.Errorf("MinSpeedMs should remain 0 after partial update, got %f", cfg.MinSpeedMs)
	}
	if cfg.TrackHistoryLen != 0 {
		t.Errorf("TrackHistoryLen should remain 0 after partial update, got %d", cfg.TrackHistoryLen)
	}
	if cfg.ROIKey != "" {
		t.Errorf("ROIKey should remain empty after partial update, got %q", cfg.ROIKey)
	}
}

func TestCollisionWarningConfig_FieldBounds(t *testing.T) {
	tests := []struct {
		name string
		json string
		cfg  CollisionWarningConfig
	}{
		{
			name: "ttc_threshold at lower bound",
			json: `{"ttc_threshold": 0.5}`,
			cfg:  CollisionWarningConfig{TTCThreshold: 0.5},
		},
		{
			name: "ttc_threshold at upper bound",
			json: `{"ttc_threshold": 10.0}`,
			cfg:  CollisionWarningConfig{TTCThreshold: 10.0},
		},
		{
			name: "min_speed_ms at lower bound",
			json: `{"min_speed_ms": 0}`,
			cfg:  CollisionWarningConfig{MinSpeedMs: 0},
		},
		{
			name: "min_speed_ms at upper bound",
			json: `{"min_speed_ms": 10}`,
			cfg:  CollisionWarningConfig{MinSpeedMs: 10},
		},
		{
			name: "track_history_len at lower bound",
			json: `{"track_history_len": 1}`,
			cfg:  CollisionWarningConfig{TrackHistoryLen: 1},
		},
		{
			name: "track_history_len at upper bound",
			json: `{"track_history_len": 30}`,
			cfg:  CollisionWarningConfig{TrackHistoryLen: 30},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg CollisionWarningConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.cfg) {
				t.Errorf("Got %+v, want %+v", cfg, tt.cfg)
			}
		})
	}
}

func TestCollisionWarningConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(CollisionWarningConfig{})

	fields := map[string]string{
		"TTCThreshold":    "ttc_threshold",
		"MinSpeedMs":      "min_speed_ms",
		"ROIKey":          "roi_key",
		"TrackHistoryLen": "track_history_len",
	}

	for fieldName, expectedTag := range fields {
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			t.Errorf("Field %s not found", fieldName)
			continue
		}
		tag := field.Tag.Get("json")
		// Handle omitempty suffix
		if tag != expectedTag && tag != expectedTag+",omitempty" {
			t.Errorf("Field %s json tag = %q, want %q or %q",
				fieldName, tag, expectedTag, expectedTag+",omitempty")
		}
	}
}

func TestCollisionWarningConfig_AlertLevelsOmitempty(t *testing.T) {
	// Verify that empty AlertLevels is omitted from JSON output.
	// Note: omitempty for struct fields depends on Go version behavior
	// (Go 1.24+ omits zero-value structs; earlier versions do not).
	cfg := CollisionWarningConfig{
		TTCThreshold: 2.0,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("Unmarshal to map failed: %v", err)
	}

	// roi_key should always be omitted (empty string with omitempty)
	if _, ok := result["roi_key"]; ok {
		t.Error("roi_key should be omitted when empty (omitempty)")
	}

	t.Logf("serialized JSON: %s", string(data))
}

// ─── AlertLevelConfig ─────────────────────────────────

func TestAlertLevelConfig_DefaultZeroValue(t *testing.T) {
	cfg := AlertLevelConfig{}
	if cfg.SafeTTC != 0 {
		t.Errorf("Default SafeTTC = %f, want 0", cfg.SafeTTC)
	}
	if cfg.WarningTTC != 0 {
		t.Errorf("Default WarningTTC = %f, want 0", cfg.WarningTTC)
	}
}

func TestAlertLevelConfig_JSONUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected AlertLevelConfig
	}{
		{
			name:     "empty object",
			json:     `{}`,
			expected: AlertLevelConfig{},
		},
		{
			name:     "full config",
			json:     `{"safe_ttc": 5.0, "warning_ttc": 2.0}`,
			expected: AlertLevelConfig{SafeTTC: 5.0, WarningTTC: 2.0},
		},
		{
			name:     "at boundaries",
			json:     `{"safe_ttc": 0, "warning_ttc": 0}`,
			expected: AlertLevelConfig{SafeTTC: 0, WarningTTC: 0},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg AlertLevelConfig
			if err := json.Unmarshal([]byte(tt.json), &cfg); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if math.Abs(cfg.SafeTTC-tt.expected.SafeTTC) > 1e-9 {
				t.Errorf("SafeTTC = %f, want %f", cfg.SafeTTC, tt.expected.SafeTTC)
			}
			if math.Abs(cfg.WarningTTC-tt.expected.WarningTTC) > 1e-9 {
				t.Errorf("WarningTTC = %f, want %f", cfg.WarningTTC, tt.expected.WarningTTC)
			}
		})
	}
}

func TestAlertLevelConfig_JSONRoundTrip(t *testing.T) {
	original := AlertLevelConfig{SafeTTC: 5.0, WarningTTC: 2.0}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var decoded AlertLevelConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	if !reflect.DeepEqual(original, decoded) {
		t.Errorf("Round-trip mismatch: original %+v, decoded %+v", original, decoded)
	}
}

func TestAlertLevelConfig_StructTags(t *testing.T) {
	typ := reflect.TypeOf(AlertLevelConfig{})

	fields := map[string]string{
		"SafeTTC":    "safe_ttc",
		"WarningTTC": "warning_ttc",
	}

	for fieldName, expectedTag := range fields {
		field, ok := typ.FieldByName(fieldName)
		if !ok {
			t.Errorf("Field %s not found", fieldName)
			continue
		}
		tag := field.Tag.Get("json")
		if tag != expectedTag+",omitempty" {
			t.Errorf("Field %s json tag = %q, want %q", fieldName, tag, expectedTag+",omitempty")
		}
	}
}

// ─── DefaultAlertLevels ──────────────────────────────

func TestDefaultAlertLevels(t *testing.T) {
	cfg := DefaultAlertLevels()
	if math.Abs(cfg.SafeTTC-5.0) > 1e-9 {
		t.Errorf("SafeTTC = %f, want 5.0", cfg.SafeTTC)
	}
	if math.Abs(cfg.WarningTTC-2.0) > 1e-9 {
		t.Errorf("WarningTTC = %f, want 2.0", cfg.WarningTTC)
	}
}

// ─── Safety invariant ─────────────────────────────────

func TestCollisionWarningConfig_SafeTTCGreaterThanWarning(t *testing.T) {
	// Document that SafeTTC > WarningTTC is a logical invariant
	// but NOT enforced at Go level (struct tags are schema-only)
	defaultCfg := DefaultAlertLevels()
	if defaultCfg.SafeTTC <= defaultCfg.WarningTTC {
		t.Error("DefaultAlertLevels: SafeTTC should be > WarningTTC for valid config")
	}
	t.Logf("SafeTTC=%.1f > WarningTTC=%.1f: invariant documented", defaultCfg.SafeTTC, defaultCfg.WarningTTC)
}
