package simulation

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/pipeline/dsl"
	"github.com/DavidSche/raven-go/pkg/types"
)

// compile-time assertion: dsl package is used
var _ = &dsl.DSLRuleDef{}

// ──────────────────────────────────────────────────────────────────────────
// pointInPolygon
// ──────────────────────────────────────────────────────────────────────────

func TestPointInPolygon(t *testing.T) {
	// A simple triangle polygon (normalized coordinates multiplied by 10000)
	// Triangle: (0.1, 0.1), (0.5, 0.9), (0.9, 0.1)
	rightTriangle := []image.Point{
		{X: 1000, Y: 1000},
		{X: 5000, Y: 9000},
		{X: 9000, Y: 1000},
	}

	t.Run("point inside triangle", func(t *testing.T) {
		if !pointInPolygon(0.5, 0.4, rightTriangle) {
			t.Error("(0.5, 0.4) should be inside the triangle")
		}
	})

	t.Run("point inside near center", func(t *testing.T) {
		if !pointInPolygon(0.5, 0.5, rightTriangle) {
			t.Error("(0.5, 0.5) should be inside the triangle")
		}
	})

	t.Run("point outside below", func(t *testing.T) {
		if pointInPolygon(0.5, 0.05, rightTriangle) {
			t.Error("(0.5, 0.05) should be outside the triangle")
		}
	})

	t.Run("point outside left", func(t *testing.T) {
		if pointInPolygon(0.05, 0.5, rightTriangle) {
			t.Error("(0.05, 0.5) should be outside the triangle")
		}
	})

	t.Run("point outside right", func(t *testing.T) {
		if pointInPolygon(0.95, 0.5, rightTriangle) {
			t.Error("(0.95, 0.5) should be outside the triangle")
		}
	})

	t.Run("polygon with < 3 points returns false", func(t *testing.T) {
		if pointInPolygon(0.5, 0.5, []image.Point{{X: 1000, Y: 1000}, {X: 2000, Y: 2000}}) {
			t.Error("polygon with 2 points should return false")
		}
	})

	t.Run("nil polygon returns false", func(t *testing.T) {
		if pointInPolygon(0.5, 0.5, nil) {
			t.Error("nil polygon should return false")
		}
	})

	t.Run("empty polygon returns false", func(t *testing.T) {
		if pointInPolygon(0.5, 0.5, []image.Point{}) {
			t.Error("empty polygon should return false")
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// parseTriggerFromMap
// ──────────────────────────────────────────────────────────────────────────

func TestParseTriggerFromMap(t *testing.T) {
	t.Run("full trigger", func(t *testing.T) {
		m := map[string]any{
			"event":           "intrusion",
			"roi_refs":        []any{"roi-1", "roi-2"},
			"dwell_threshold": 5.0,
		}
		tr := parseTriggerFromMap(m)
		if tr.Event != "intrusion" {
			t.Errorf("Event = %q, want %q", tr.Event, "intrusion")
		}
		if len(tr.RoiRefs) != 2 || tr.RoiRefs[0] != "roi-1" {
			t.Errorf("RoiRefs = %v, want [roi-1 roi-2]", tr.RoiRefs)
		}
		if tr.DwellThreshold != 5.0 {
			t.Errorf("DwellThreshold = %f, want 5.0", tr.DwellThreshold)
		}
	})

	t.Run("empty map", func(t *testing.T) {
		tr := parseTriggerFromMap(map[string]any{})
		if tr.Event != "" || len(tr.RoiRefs) != 0 || tr.DwellThreshold != 0 {
			t.Errorf("empty trigger should be zero-valued, got %+v", tr)
		}
	})

	t.Run("nil map", func(t *testing.T) {
		tr := parseTriggerFromMap(nil)
		if tr.Event != "" {
			t.Errorf("nil trigger should be zero-valued, got %+v", tr)
		}
	})

	t.Run("roi_refs with non-string items", func(t *testing.T) {
		m := map[string]any{
			"roi_refs": []any{"roi-1", 123, "roi-3"},
		}
		tr := parseTriggerFromMap(m)
		if len(tr.RoiRefs) != 2 {
			t.Errorf("expected 2 valid roi_refs (skipped non-string), got %d", len(tr.RoiRefs))
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// parseConditionFromMap
// ──────────────────────────────────────────────────────────────────────────

func TestParseConditionFromMap(t *testing.T) {
	t.Run("simple condition", func(t *testing.T) {
		m := map[string]any{
			"fact":     "detection.count",
			"operator": "gte",
			"value":    3,
		}
		c := parseConditionFromMap(m)
		if c.Fact != "detection.count" || c.Operator != "gte" {
			t.Errorf("unexpected condition: %+v", c)
		}
		if c.Value != 3 {
			t.Errorf("Value = %v, want 3", c.Value)
		}
	})

	t.Run("nested all conditions", func(t *testing.T) {
		m := map[string]any{
			"all": []any{
				map[string]any{"fact": "a", "operator": "eq", "value": 1},
				map[string]any{"fact": "b", "operator": "eq", "value": 2},
			},
		}
		c := parseConditionFromMap(m)
		if len(c.All) != 2 {
			t.Fatalf("len(All) = %d, want 2", len(c.All))
		}
		if c.All[0].Fact != "a" || c.All[1].Fact != "b" {
			t.Errorf("unexpected nested conditions: %+v", c.All)
		}
	})

	t.Run("nested any conditions", func(t *testing.T) {
		m := map[string]any{
			"any": []any{
				map[string]any{"fact": "x", "operator": "eq", "value": true},
			},
		}
		c := parseConditionFromMap(m)
		if len(c.Any) != 1 || c.Any[0].Fact != "x" {
			t.Errorf("unexpected any conditions: %+v", c.Any)
		}
	})

	t.Run("empty map", func(t *testing.T) {
		c := parseConditionFromMap(map[string]any{})
		if c.Fact != "" || c.Operator != "" || c.Value != nil {
			t.Errorf("empty condition should be zero-valued, got %+v", c)
		}
	})

	t.Run("nil map", func(t *testing.T) {
		c := parseConditionFromMap(nil)
		if c.Fact != "" {
			t.Errorf("nil condition should be zero-valued, got %+v", c)
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// parseActionsFromArray
// ──────────────────────────────────────────────────────────────────────────

func TestParseActionsFromArray(t *testing.T) {
	t.Run("single action", func(t *testing.T) {
		arr := []any{
			map[string]any{
				"action": "webhook",
				"params": map[string]any{"url": "http://example.com"},
			},
		}
		actions := parseActionsFromArray(arr)
		if len(actions) != 1 {
			t.Fatalf("len = %d, want 1", len(actions))
		}
		if actions[0].Action != "webhook" {
			t.Errorf("Action = %q, want %q", actions[0].Action, "webhook")
		}
	})

	t.Run("multiple actions", func(t *testing.T) {
		arr := []any{
			map[string]any{"action": "log"},
			map[string]any{"action": "snapshot"},
		}
		actions := parseActionsFromArray(arr)
		if len(actions) != 2 {
			t.Fatalf("len = %d, want 2", len(actions))
		}
	})

	t.Run("empty array", func(t *testing.T) {
		actions := parseActionsFromArray([]any{})
		if len(actions) != 0 {
			t.Errorf("len = %d, want 0", len(actions))
		}
	})

	t.Run("nil array", func(t *testing.T) {
		actions := parseActionsFromArray(nil)
		if len(actions) != 0 {
			t.Errorf("len = %d, want 0", len(actions))
		}
	})

	t.Run("non-map items are skipped", func(t *testing.T) {
		arr := []any{
			map[string]any{"action": "log"},
			"not a map",
			123,
		}
		actions := parseActionsFromArray(arr)
		if len(actions) != 1 {
			t.Errorf("len = %d, want 1 (only the map item)", len(actions))
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// parseAggregateFromMap
// ──────────────────────────────────────────────────────────────────────────

func TestParseAggregateFromMap(t *testing.T) {
	t.Run("full aggregate", func(t *testing.T) {
		m := map[string]any{
			"type":       "count",
			"window_sec": 30.0,
			"group_by":   "track_id",
		}
		agg := parseAggregateFromMap(m)
		if agg.Type != "count" || agg.WindowSec != 30 || agg.GroupBy != "track_id" {
			t.Errorf("unexpected aggregate: %+v", agg)
		}
	})

	t.Run("empty map", func(t *testing.T) {
		agg := parseAggregateFromMap(map[string]any{})
		if agg.Type != "" || agg.WindowSec != 0 || agg.GroupBy != "" {
			t.Errorf("empty aggregate should be zero-valued, got %+v", agg)
		}
	})

	t.Run("nil map", func(t *testing.T) {
		agg := parseAggregateFromMap(nil)
		if agg == nil {
			t.Fatal("should not return nil")
		}
		if agg.Type != "" {
			t.Errorf("nil aggregate should be zero-valued")
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// parseHavingFromMap
// ──────────────────────────────────────────────────────────────────────────

func TestParseHavingFromMap(t *testing.T) {
	t.Run("full having", func(t *testing.T) {
		m := map[string]any{
			"operator": "gte",
			"value":    3.0,
		}
		h := parseHavingFromMap(m)
		if h.Operator != "gte" || h.Value != 3.0 {
			t.Errorf("unexpected having: %+v", h)
		}
	})

	t.Run("empty map", func(t *testing.T) {
		h := parseHavingFromMap(map[string]any{})
		if h.Operator != "" || h.Value != 0 {
			t.Errorf("empty having should be zero-valued, got %+v", h)
		}
	})

	t.Run("nil map", func(t *testing.T) {
		h := parseHavingFromMap(nil)
		if h.Operator != "" {
			t.Errorf("nil having should be zero-valued")
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────
// getString / getFloat64
// ──────────────────────────────────────────────────────────────────────────

func TestGetString(t *testing.T) {
	m := map[string]any{
		"key1": "hello",
		"key2": 123,
	}

	if got := getString(m, "key1"); got != "hello" {
		t.Errorf("getString(key1) = %q, want %q", got, "hello")
	}
	if got := getString(m, "key2"); got != "" {
		t.Errorf("getString(key2) should be empty for non-string, got %q", got)
	}
	if got := getString(m, "nonexistent"); got != "" {
		t.Errorf("getString(nonexistent) should be empty, got %q", got)
	}
	if got := getString(nil, "key"); got != "" {
		t.Errorf("getString(nil) should be empty, got %q", got)
	}
}

func TestGetFloat64(t *testing.T) {
	m := map[string]any{
		"f64": float64(3.14),
		"f32": float32(2.5),
		"i":   42,
		"s":   "not a number",
	}

	if got := getFloat64(m, "f64"); got != 3.14 {
		t.Errorf("getFloat64(f64) = %f, want 3.14", got)
	}
	if got := getFloat64(m, "f32"); got != 2.5 {
		t.Errorf("getFloat64(f32) = %f, want 2.5", got)
	}
	if got := getFloat64(m, "i"); got != 42 {
		t.Errorf("getFloat64(i) = %f, want 42", got)
	}
	if got := getFloat64(m, "s"); got != 0 {
		t.Errorf("getFloat64(s) should be 0 for non-numeric, got %f", got)
	}
	if got := getFloat64(m, "nonexistent"); got != 0 {
		t.Errorf("getFloat64(nonexistent) = %f, want 0", got)
	}
	if got := getFloat64(nil, "key"); got != 0 {
		t.Errorf("getFloat64(nil) = %f, want 0", got)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// EngineCache
// ──────────────────────────────────────────────────────────────────────────

func TestEngineCache_Snapshot_Empty(t *testing.T) {
	cache := NewEngineCache(10, time.Minute)
	snap := cache.Snapshot()
	if len(snap) != 0 {
		t.Errorf("snapshot should be empty, got %d items", len(snap))
	}
}

func TestEngineCache_Snapshot_AfterGetOrCreate(t *testing.T) {
	cache := NewEngineCache(10, time.Minute)
	createCalled := 0

	ce, hit, err := cache.GetOrCreate("model-a", func() (inference.Engine, error) {
		createCalled++
		return &testEngine{}, nil
	})
	if err != nil {
		t.Fatalf("GetOrCreate failed: %v", err)
	}
	if hit {
		t.Error("expected cache miss on first call")
	}
	if ce == nil {
		t.Fatal("cachedEngine should not be nil")
	}

	// Second call should hit cache
	ce2, hit2, err := cache.GetOrCreate("model-a", func() (inference.Engine, error) {
		createCalled++
		return &testEngine{}, nil
	})
	if err != nil {
		t.Fatalf("GetOrCreate second call failed: %v", err)
	}
	if !hit2 {
		t.Error("expected cache hit on second call")
	}
	if ce2 != ce {
		t.Error("second call should return same *cachedEngine")
	}
	if createCalled != 1 {
		t.Errorf("create should only be called once, got %d calls", createCalled)
	}

	snap := cache.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("snapshot should have 1 item, got %d", len(snap))
	}
	if snap[0].Key != "model-a" {
		t.Errorf("snapshot key = %q, want %q", snap[0].Key, "model-a")
	}
}

func TestEngineCache_LRU_Eviction(t *testing.T) {
	// Create cache with max 2 entries
	cache := NewEngineCache(2, time.Minute)

	// Add 3 entries - oldest should be evicted
	for i := 0; i < 3; i++ {
		key := string(rune('a' + i))
		_, _, err := cache.GetOrCreate(key, func() (inference.Engine, error) {
			return &testEngine{}, nil
		})
		if err != nil {
			t.Fatalf("GetOrCreate(%q) failed: %v", key, err)
		}
	}

	snap := cache.Snapshot()
	if len(snap) != 2 {
		t.Fatalf("expected 2 entries after LRU eviction, got %d", len(snap))
	}
	// 'a' should have been evicted (oldest)
	if snap[1].Key != "b" && snap[0].Key != "b" {
		t.Errorf("entry 'b' should still exist after eviction of 'a'")
	}
}

func TestEngineCache_CleanupExpired(t *testing.T) {
	cache := NewEngineCache(10, 10*time.Millisecond)

	// 可注入时钟（EngineCache.now 专为此设计）：将"当前时间"前移 1 小时，
	// 使刚创建的条目立即超过 idleTTL——确定性替代 time.Sleep 等待真实时间流逝。
	cache.now = func() time.Time { return time.Now().Add(time.Hour) }

	_, _, err := cache.GetOrCreate("model-x", func() (inference.Engine, error) {
		return &testEngine{}, nil
	})
	if err != nil {
		t.Fatalf("GetOrCreate failed: %v", err)
	}

	// Immediately after creation, should still have 1 entry
	snap := cache.Snapshot()
	if len(snap) != 1 {
		t.Errorf("expected 1 entry before cleanup, got %d", len(snap))
	}

	cache.cleanupExpired()

	snap = cache.Snapshot()
	if len(snap) != 0 {
		t.Errorf("expected 0 entries after TTL cleanup, got %d", len(snap))
	}
}

func TestEngineCache_StartCleanup_Cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cache := NewEngineCache(10, time.Minute)

	cache.StartCleanup(ctx, time.Millisecond)

	// Verify no panic after cancel
	cancel()
	// 确定性等待清理 goroutine 退出（cleanupWg 是 Stop 使用的同一 join 原语），
	// 替代固定 sleep
	cache.cleanupWg.Wait()
}

// testEngine implements inference.Engine for testing.
type testEngine struct{}

func (e *testEngine) Predict(img image.Image) ([]*types.Detection, error) {
	return nil, nil
}

func (e *testEngine) PredictBatch(imgs []image.Image) ([]*types.Detection, error) {
	return nil, nil
}

func (e *testEngine) Destroy() {}

func (e *testEngine) MaxBatchSupport() int { return 1 }

var errCreateFailed = errors.New("create engine failed")

func TestEngineCache_GetOrCreate_Error(t *testing.T) {
	cache := NewEngineCache(10, time.Minute)

	_, hit, err := cache.GetOrCreate("fail-key", func() (inference.Engine, error) {
		return nil, errCreateFailed
	})
	if err == nil {
		t.Fatal("expected error when create function fails")
	}
	if !errors.Is(err, errCreateFailed) {
		t.Errorf("error should wrap errCreateFailed, got: %v", err)
	}
	if hit {
		t.Error("expected cache miss (hit=false) when create fails")
	}

	// Verify error was NOT cached (should try again)
	_, hit2, err2 := cache.GetOrCreate("fail-key", func() (inference.Engine, error) {
		return nil, errCreateFailed
	})
	if err2 == nil {
		t.Fatal("expected error on second call")
	}
	if hit2 {
		t.Error("expected cache miss on second call after error")
	}
}

func TestEngineCache_GetOrCreate_NilCreate(t *testing.T) {
	cache := NewEngineCache(10, time.Minute)

	_, _, err := cache.GetOrCreate("nil-engine", func() (inference.Engine, error) {
		return nil, nil
	})
	if err != nil {
		t.Errorf("nil engine with nil error should be stored, got: %v", err)
	}
}

// ──────────────────────────────────────────────────────────────────────────
// parseDSLRuleFromPolygon / parseDSLDefFromMap
// ──────────────────────────────────────────────────────────────────────────

func TestParseDSLRuleFromPolygon(t *testing.T) {
	t.Run("returns nil when no id", func(t *testing.T) {
		pmap := map[string]any{
			"name": "test",
		}
		def := parseDSLRuleFromPolygon(pmap)
		if def != nil {
			t.Error("expected nil when no id")
		}
	})

	t.Run("parses with dsl_def embedded object", func(t *testing.T) {
		pmap := map[string]any{
			"id":   "rule-1",
			"name": "test-rule",
			"dsl_def": map[string]any{
				"trigger": map[string]any{
					"event":    "detection",
					"roi_refs": []any{"roi-1"},
				},
				"when": map[string]any{
					"fact":     "detection.count",
					"operator": "gte",
					"value":    3,
				},
				"then": []any{
					map[string]any{"action": "webhook"},
				},
				"aggregate": map[string]any{
					"type":       "count",
					"window_sec": 30.0,
					"group_by":   "track_id",
				},
				"having": map[string]any{
					"operator": "gte",
					"value":    5.0,
				},
				"dwell_time_mode": "loitering",
				"enabled":         false,
			},
		}

		def := parseDSLRuleFromPolygon(pmap)
		if def == nil {
			t.Fatal("expected non-nil DSLRuleDef")
		}
		if def.ID != "rule-1" {
			t.Errorf("ID = %q, want %q", def.ID, "rule-1")
		}
		if def.Name != "test-rule" {
			t.Errorf("Name = %q, want %q", def.Name, "test-rule")
		}
		if def.Enabled != false {
			t.Errorf("Enabled = %v, want false", def.Enabled)
		}
		if def.DwellTimeMode != "loitering" {
			t.Errorf("DwellTimeMode = %q, want %q", def.DwellTimeMode, "loitering")
		}
		if def.Trigger.Event != "detection" {
			t.Errorf("Trigger.Event = %q", def.Trigger.Event)
		}
		if len(def.Trigger.RoiRefs) != 1 || def.Trigger.RoiRefs[0] != "roi-1" {
			t.Errorf("Trigger.RoiRefs = %v", def.Trigger.RoiRefs)
		}
		if def.When.Fact != "detection.count" || def.When.Operator != "gte" {
			t.Errorf("When = %+v", def.When)
		}
		if len(def.Then) != 1 || def.Then[0].Action != "webhook" {
			t.Errorf("Then = %+v", def.Then)
		}
		if def.Aggregate == nil || def.Aggregate.Type != "count" {
			t.Errorf("Aggregate = %+v", def.Aggregate)
		}
		if def.Having == nil || def.Having.Operator != "gte" || def.Having.Value != 5.0 {
			t.Errorf("Having = %+v", def.Having)
		}
	})

	t.Run("falls back to top-level when no dsl_def", func(t *testing.T) {
		pmap := map[string]any{
			"id":   "rule-2",
			"name": "simple-rule",
			"trigger": map[string]any{
				"event": "intrusion",
			},
		}

		def := parseDSLRuleFromPolygon(pmap)
		if def == nil {
			t.Fatal("expected non-nil DSLRuleDef")
		}
		if def.ID != "rule-2" {
			t.Errorf("ID = %q, want %q", def.ID, "rule-2")
		}
		if def.Trigger.Event != "intrusion" {
			t.Errorf("Trigger.Event = %q", def.Trigger.Event)
		}
	})

	t.Run("nil id returns nil", func(t *testing.T) {
		pmap := map[string]any{
			"dsl_def": map[string]any{
				"trigger": map[string]any{"event": "detection"},
			},
		}
		def := parseDSLRuleFromPolygon(pmap)
		if def != nil {
			t.Error("expected nil when no id in either level")
		}
	})

	t.Run("id from dsl_def when missing from top", func(t *testing.T) {
		pmap := map[string]any{
			"name": "test",
			"dsl_def": map[string]any{
				"id": "rule-from-dsl-def",
			},
		}
		def := parseDSLRuleFromPolygon(pmap)
		if def == nil {
			t.Fatal("expected non-nil when id is in dsl_def")
		}
		if def.ID != "rule-from-dsl-def" {
			t.Errorf("ID = %q, want %q", def.ID, "rule-from-dsl-def")
		}
	})

	t.Run("dsl_def with nil id map returns nil", func(t *testing.T) {
		pmap := map[string]any{
			"name":    "test",
			"dsl_def": map[string]any{
				// no id field
			},
		}
		def := parseDSLRuleFromPolygon(pmap)
		if def != nil {
			t.Error("expected nil when no id in dsl_def")
		}
	})
}

func TestParseDSLDefFromMap(t *testing.T) {
	t.Run("parses complete dsl_def", func(t *testing.T) {
		dslDefMap := map[string]any{
			"enabled":         true,
			"name":            "test",
			"dwell_time_mode": "persistent",
			"trigger": map[string]any{
				"event": "detection",
			},
			"when": map[string]any{
				"fact":     "detection.count",
				"operator": "lte",
				"value":    10,
			},
			"then": []any{
				map[string]any{"action": "log"},
			},
			"aggregate": map[string]any{
				"type": "sum",
			},
			"having": map[string]any{
				"operator": "lte",
				"value":    100.0,
			},
		}

		pmap := map[string]any{
			"id":   "rule-1",
			"name": "override-name",
		}

		def := parseDSLDefFromMap(dslDefMap, pmap)
		if def == nil {
			t.Fatal("expected non-nil DSLRuleDef")
		}
		if def.ID != "rule-1" {
			t.Errorf("ID = %q, want %q", def.ID, "rule-1")
		}
		// Note: dslDefMap["name"] overrides pmap["name"] after init
		if def.Name != "test" {
			t.Errorf("Name = %q, want %q (dslDefMap name overrides pmap)", def.Name, "test")
		}
		if !def.Enabled {
			t.Error("Enabled should be true")
		}
		if def.DwellTimeMode != "persistent" {
			t.Errorf("DwellTimeMode = %q", def.DwellTimeMode)
		}
		if def.When.Fact != "detection.count" {
			t.Errorf("When.Fact = %q", def.When.Fact)
		}
		if len(def.Then) != 1 || def.Then[0].Action != "log" {
			t.Errorf("Then = %+v", def.Then)
		}
	})

	t.Run("returns nil when pmap has no id and dslDef has no id", func(t *testing.T) {
		def := parseDSLDefFromMap(map[string]any{}, map[string]any{})
		if def != nil {
			t.Error("expected nil when no id")
		}
	})

	t.Run("uses dsl_def id when pmap has no id", func(t *testing.T) {
		dslDefMap := map[string]any{
			"id": "id-from-dsl-def",
		}
		def := parseDSLDefFromMap(dslDefMap, map[string]any{})
		if def == nil {
			t.Fatal("expected non-nil")
		}
		if def.ID != "id-from-dsl-def" {
			t.Errorf("ID = %q", def.ID)
		}
	})

	t.Run("enabled defaults to true", func(t *testing.T) {
		def := parseDSLDefFromMap(map[string]any{}, map[string]any{"id": "x"})
		if def == nil {
			t.Fatal("expected non-nil")
		}
		if !def.Enabled {
			t.Error("Enabled should default to true")
		}
	})

	t.Run("invalid non-bool enabled is ignored (defaults to true)", func(t *testing.T) {
		dslDefMap := map[string]any{
			"enabled": "not-a-bool",
		}
		def := parseDSLDefFromMap(dslDefMap, map[string]any{"id": "x"})
		if def == nil {
			t.Fatal("expected non-nil")
		}
		if !def.Enabled {
			t.Error("Enabled should default to true when dsl_def has invalid type")
		}
	})
}
