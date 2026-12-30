package scenario

import (
	"sort"
	"testing"
)

func TestExtractVideoDataKeys(t *testing.T) {
	v := &VideoDeclaration{
		Layers: []UIOverlay{
			{ID: "bbox", Type: "bbox", DataKey: "detections"},
			{ID: "heat", Type: "heatmap", DataKey: "heatmap"},
		},
		Decor: []VideoDecor{
			{ID: "speed", Kind: "readout", DataKey: "speed"},
		},
		PiP:   &VideoPip{DataKey: "depth"},
		Split: &VideoSplit{Second: "detections"},
		Focus: &VideoFocus{Readout: []string{"collision_warning", ""}},
	}
	got := extractVideoDataKeys(v)
	sort.Strings(got)
	want := []string{"collision_warning", "depth", "detections", "heatmap", "speed"}
	if len(got) != len(want) {
		t.Fatalf("extractVideoDataKeys got %d keys %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("key[%d]=%q want %q", i, got[i], want[i])
		}
	}
}

func TestExtractVideoDataKeys_Nil(t *testing.T) {
	if got := extractVideoDataKeys(nil); got != nil {
		t.Errorf("nil video should return nil, got %v", got)
	}
	if got := extractVideoDataKeys(&VideoDeclaration{}); len(got) != 0 {
		t.Errorf("empty video should return 0 keys, got %v", got)
	}
}

func TestTemplateKeysForPkgID(t *testing.T) {
	cases := []struct {
		pkgID string
		want  string // 期望匹配到的模板（检查是否命中任一模板）
	}{
		{"com.raven.scene.adas_project", "adas"},
		{"com.raven.scene.using_yolo_for_3d_cuboid_detection", "depth"},
		{"com.raven.scene.field_homograph", "bev"},
		{"com.raven.scene.vehicle_number_plate_recognition", "ocr"},
		{"com.raven.scene.road_safety_proximity", "road_safety"},
		{"com.raven.scene.yolo_model_comparison", "benchmark"},
	}
	for _, tc := range cases {
		keys := templateKeysForPkgID(tc.pkgID)
		if len(keys) == 0 {
			t.Errorf("pkgID=%s should match a template, got empty", tc.pkgID)
		}
	}
}

func TestTemplateKeysForPkgID_NoMatch(t *testing.T) {
	if got := templateKeysForPkgID("com.raven.scene.generic_unknown_pkg"); got != nil {
		t.Errorf("unknown pkg should not match, got %v", got)
	}
}

func TestTemplateKeysForPkgID_BottleAnomalyOverlay(t *testing.T) {
	for _, pkgID := range []string{
		"com.raven.scene.bottle_quality_inspection",
		"com.raven.scene.bottle_quality_anomaly_enhanced",
	} {
		keys := templateKeysForPkgID(pkgID)
		found := false
		for _, key := range keys {
			if key == "anomaly_overlay" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("pkgID=%s template whitelist %v must include anomaly_overlay", pkgID, keys)
		}
	}
}
func TestTemplateRules_KeyConsistency(t *testing.T) {
	// 模板引用的 data_key 必须非空，且不应包含未落地的规划 key（lane_lines/parking_grid/cuboids）
	// （方案 §7.2：未落地 data_key 不允许进入线上 manifest 的 layers）
	banned := map[string]bool{"lane_lines": true, "parking_grid": true, "cuboids": true}
	for _, rule := range videoTemplateRules {
		for _, k := range rule.keys {
			if k == "" {
				t.Error("template rule contains empty data_key")
			}
			if banned[k] {
				t.Errorf("template rule references not-deployed data_key %q（方案 §7.2 禁止）", k)
			}
		}
	}
}

func TestFromPackageTag(t *testing.T) {
	if got := fromPackageTag([]string{"from_package:com.raven.scene.adas_project", "other"}); got != "com.raven.scene.adas_project" {
		t.Errorf("got %q", got)
	}
	if got := fromPackageTag([]string{"no_tag"}); got != "" {
		t.Errorf("no from_package tag should return empty, got %q", got)
	}
	if got := fromPackageTag(nil); got != "" {
		t.Errorf("nil tags should return empty, got %q", got)
	}
}
