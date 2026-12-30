package scenario

import (
	"context"
	"regexp"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 视频模板 data_key 映射（与前端同源） ──────────────────────────────────
//
// 本表与前端 raven-console/src/registry/video-templates/index.tsx 的
// 模板注册（pkgIdPattern + 引用的 data_key）保持一一对应，作为后端
// 结构化数据下行白名单的推导依据。
//
// 注意：修改任一端时必须同步另一端（方案 §7.3 前后端共建 data_key 契约）。
//
// 白名单推导顺序（collectVideoDataKeysForScenario）：
//   1. manifest.ui.video 显式声明的 data_key（优先）
//   2. 模板表按 pkg_id 匹配补全（与前端 resolveVideoDeclaration 的合并语义一致）
// 两者取并集，保证前端实际渲染用到的 data_key 均有下行数据。

type videoTemplateRule struct {
	pattern *regexp.Regexp
	keys    []string
}

var videoTemplateRules = buildVideoTemplateRules()

func buildVideoTemplateRules() []videoTemplateRule {
	defs := []struct {
		pattern string
		keys    []string
	}{
		{`.*\.adas_project$`, []string{"detections", "collision_warning", "distance"}},
		{`.*\.using_yolo_for_3d_cuboid_detection$`, []string{"detections", "depth"}},
		{`.*\.field_homograph$`, []string{"world_positions"}},
		{`.*\.fine_tune_yolo_for_parking_space_monitoring$`, []string{"detections", "class_counts"}},
		{`.*\.vehicle_number_plate_recognition$`, []string{"detections", "ocr_result"}},
		{`.*\.(using_yolo_for_finding_athlete_speed|athlete_speed_analysis)$`, []string{"tracks", "speed"}},
		{`.*\.(deadlift|pullups_reps_counter|cricket_bowler_analyzer_using_yolov8_pose)$`, []string{"keypoints", "detections", "class_counts"}},
		{`.*\.crowd_analysis_using_yolov12$`, []string{"heatmap", "detections", "density"}},
		{`.*\.(fine_tune_yolo_for_fire_detection|fire_detection_system)$`, []string{"detections", "class_counts"}},
		{`.*\.(bone_surgery|breast_cancer_detection_cnn_priyanka|different_blood_cell_type_counting|cell_segmentation_using_yolo|fine_tune_yolo_for_cell_counting|fine_tune_yolo_for_egg_cell_detection|skin_cancer_detection_cv_priyanka)$`, []string{"detections", "class_counts"}},
		{`.*\.(multi_lane_conveyer_counting|assembly_line_inspection|fine_tune_yolo_production_line_counting|fruits_counting_on_conveyor|fine_tune_yolo_for_fruits_counting|pill_counting_using_yolov12)$`, []string{"detections", "class_counts"}},
		{`.*\.(yolo_model_comparison|yolo_vs_rt_detr|yolo11_vs_sam3|yolo26_comparision)$`, []string{"detections"}}, //nolint:misspell // yolo26_comparision 为场景包 pkg_id（契约 JSON 与两侧镜像表一致），保持拼写
		// road_safety 场景包 pkg_id 为 com.raven.scene.road_safety_proximity
		{`.*\.road_safety_proximity$`, []string{"proximity", "depth", "detections"}},
		// anomaly_heatmap is optional for bottle; the overlay degrades safely
		// when an RMP-backed anomaly model is not deployed.
		{`.*\.bottle_quality_inspection$`, []string{"detections", "class_counts", "anomaly_overlay"}},
		{`.*\.bottle_quality_anomaly_enhanced$`, []string{"anomaly_overlay"}},
	}
	rules := make([]videoTemplateRule, 0, len(defs))
	for _, d := range defs {
		rules = append(rules, videoTemplateRule{
			pattern: regexp.MustCompile(d.pattern),
			keys:    d.keys,
		})
	}
	return rules
}

// extractVideoDataKeys — 从 manifest.ui.video 显式声明提取 data_key。
// 与前端 video-schema.ts 的 extractDataKeys 语义一致。
func extractVideoDataKeys(v *VideoDeclaration) []string {
	if v == nil {
		return nil
	}
	set := make(map[string]struct{})
	add := func(k string) {
		if k != "" {
			set[k] = struct{}{}
		}
	}
	for _, l := range v.Layers {
		add(l.DataKey)
	}
	for _, d := range v.Decor {
		add(d.DataKey)
	}
	if v.PiP != nil {
		add(v.PiP.DataKey)
	}
	if v.Split != nil {
		add(v.Split.Second)
	}
	if v.Focus != nil {
		for _, r := range v.Focus.Readout {
			add(r)
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return keys
}

// templateKeysForPkgID — 按 pkg_id 匹配模板表，返回模板引用的 data_key。
func templateKeysForPkgID(pkgID string) []string {
	for _, rule := range videoTemplateRules {
		if rule.pattern.MatchString(pkgID) {
			return rule.keys
		}
	}
	return nil
}

// collectVideoDataKeysForScenario — 推导单个场景所需的下行 data_key。
// 来源：① manifest.ui.video 显式声明；② 模板表按 from_package pkg_id 匹配。
func (m *Manager) collectVideoDataKeysForScenario(ctx context.Context, sc *model.Scenario) []string {
	set := make(map[string]struct{})
	add := func(keys []string) {
		for _, k := range keys {
			if k == "" || k == string(core.DataAnomaly) {
				continue
			}
			set[k] = struct{}{}
		}
	}

	pkgID := fromPackageTag(sc.Tags)
	if pkgID != "" {
		// ① manifest.ui.video 显式声明（优先）
		// scenario tag 仅记录 pkg_id（无 version），故用 ListScenePackages 过滤出任意版本。
		if recs, err := m.store.ListScenePackages(ctx); err == nil {
			for _, rec := range recs {
				if rec == nil || rec.PkgID != pkgID {
					continue
				}
				if v2, perr := ParseManifestV2(rec.Manifest); perr == nil && v2 != nil && v2.UI != nil && v2.UI.Video != nil {
					add(extractVideoDataKeys(v2.UI.Video))
				}
				break
			}
		}
		// ② 模板表匹配补全（与前端 resolveVideoDeclaration 合并语义一致）
		add(templateKeysForPkgID(pkgID))
	}

	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	return keys
}

// reconcileVideoForwardKeys — 重算通道上所有 attach 场景的下行白名单并设置到 pipeline。
// 调用时机：场景 attach 成功后、场景 detach 后（该通道可能仍有其他场景）。
// 白名单为空时 SetStageDataForwardKeys 会关闭转发（零回归）。
func (m *Manager) reconcileVideoForwardKeys(ctx context.Context, channelID string) {
	rt := m.GetChannelRuntime(channelID)
	if rt == nil {
		return
	}

	rt.mu.RLock()
	attached := make([]*ScenarioAttachment, 0, len(rt.AttachedScenarios))
	for _, att := range rt.AttachedScenarios {
		attached = append(attached, att)
	}
	rt.mu.RUnlock()

	set := make(map[string]struct{})
	for _, att := range attached {
		if sc, err := m.store.GetScenario(ctx, att.ScenarioID); err == nil && sc != nil {
			for _, k := range m.collectVideoDataKeysForScenario(ctx, sc) {
				set[k] = struct{}{}
			}
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}

	rt.mu.RLock()
	defer rt.mu.RUnlock()
	for _, tp := range rt.TaskPipelines {
		if tp != nil && tp.Pipeline != nil {
			tp.Pipeline.SetStageDataForwardKeys(keys)
		}
	}
}

// fromPackageTag — 从 scenario tags 提取 from_package:<pkg_id>。
func fromPackageTag(tags []string) string {
	const prefix = "from_package:"
	for _, tag := range tags {
		if len(tag) > len(prefix) && tag[:len(prefix)] == prefix {
			return tag[len(prefix):]
		}
	}
	return ""
}
