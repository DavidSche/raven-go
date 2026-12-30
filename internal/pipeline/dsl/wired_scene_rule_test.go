package dsl

import (
	"math"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── 补接线场景包规则 DSL 单测 ───────────────────────────────────────────
//
// 背景：2026-08-11 场景包合规清理中，6 个包的 enter_region 规则补了 roi_refs
// （此前缺 roi_refs 导致规则永不触发）。本测试验证补接线后规则语义成立：
//   - trigger（enter_region + roi_refs）→ 目标进入 ROI 且 condition 满足时触发；
//   - ROI 外 / condition 不满足 → 不触发；
//   - roiMgr（IsPointInROI / GetRegionName）被正确消费。
//
// 同时覆盖 2026-08-11 引擎缺口修复：DSL evaluator 新增 class_count /
// pose_angle / ocr_text 属性类 fact 与 matches 正则运算符。

// makeKeypointsWithAngle 构造 17 点关键点，使 GetBodyAngle 返回给定躯干倾角。
// 角度语义：肩中点与髋中点连线相对竖直方向的角度（0 = 直立）。
func makeKeypointsWithAngle(angleDeg float64) []types.KeyPoint {
	kps := make([]types.KeyPoint, 17)
	// 肩中点与髋中点：以躯干中点 (50, 50) 为中心、半高 30 构造。
	// 角度 θ 时：dx = 30*sin(θ)，dy = 30*cos(θ)（GetBodyAngle 取 atan2(|dx|,|dy|)）。
	rad := angleDeg * math.Pi / 180.0
	dx := 30.0 * math.Sin(rad)
	dy := 30.0 * math.Cos(rad)
	// leftShoulder=kps[5], rightShoulder=kps[6], leftHip=kps[11], rightHip=kps[12]
	shoulderCX := 50.0
	shoulderCY := 50.0 - dy/2.0
	hipCX := 50.0 - dx/2.0
	hipCY := 50.0 + dy/2.0
	// 注意 GetBodyAngle 使用肩/髋各自中点，这里左右对称构造使中点符合预期
	kps[5] = types.KeyPoint{X: int(shoulderCX - dx/2), Y: int(shoulderCY), Score: 0.9}
	kps[6] = types.KeyPoint{X: int(shoulderCX + dx/2), Y: int(shoulderCY), Score: 0.9}
	kps[11] = types.KeyPoint{X: int(hipCX - dx/2), Y: int(hipCY), Score: 0.9}
	kps[12] = types.KeyPoint{X: int(hipCX + dx/2), Y: int(hipCY), Score: 0.9}
	// 其余关键点填默认，避免 len<17 早退
	for i := range kps {
		if kps[i].Score == 0 {
			kps[i] = types.KeyPoint{X: 50, Y: 50, Score: 0.5}
		}
	}
	return kps
}

// wiredROIManager 复用既有 mockROIManager，但暴露指定 ROI 的命中状态。
func wiredROIManager(roiID string, inside bool) *mockROIManager {
	return &mockROIManager{
		regions: []ROIRegion{
			&mockROIRegion{id: roiID, name: roiID, enabled: true},
		},
		lines:  []ROILine{},
		inside: map[string]bool{roiID: inside},
	}
}

// evalWiredRule 构建规则并评估一帧（进入帧），返回事件列表。
func evalWiredRule(t *testing.T, def *DSLRuleDef, roiID string, inside bool, det *types.Detection) []*RuleEvent {
	t.Helper()
	roiMgr := wiredROIManager(roiID, inside)
	rule, err := NewDSLRule(def, roiMgr)
	if err != nil {
		t.Fatalf("NewDSLRule failed: %v", err)
	}
	ctx := &RuleContext{Timestamp: time.Now(), ChannelID: "ch1"}
	return rule.Evaluate([]*types.Detection{det}, 640, 480, ctx)
}

// TestWiredRule_BloodCellClassCount: different_blood_cell_type_counting
// when: {fact: class_count, operator: gt, value: {class: WBC, threshold: 15}}
func TestWiredRule_BloodCellClassCount(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_wbc_abnormal",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"COUNT_ZONE"}},
		When: Condition{
			Fact:     "class_count",
			Operator: "gt",
			Value:    map[string]any{"class": "WBC", "threshold": float64(15)},
		},
		Then: []Action{{Action: "alert", Params: map[string]any{"event_type": "wbc_abnormal"}}},
	}

	// ROI 内 + WBC 计数 20 > 15 → 触发
	det := makeDetection(1, 1, "WBC", 0.9, 100, 100, 200, 200)
	det.Attributes = map[string]any{"class_count": 20}
	events := evalWiredRule(t, def, "COUNT_ZONE", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (inside+count>threshold), got %d", len(events))
	}
	if events[0].EventType != "wbc_abnormal" {
		t.Fatalf("expected wbc_abnormal, got %s", events[0].EventType)
	}

	// ROI 外 → 不触发
	events = evalWiredRule(t, def, "COUNT_ZONE", false, det)
	if len(events) != 0 {
		t.Fatalf("expected 0 events outside ROI, got %d", len(events))
	}

	// ROI 内但计数 10 ≤ 15 → 不触发
	det2 := makeDetection(2, 1, "WBC", 0.9, 100, 100, 200, 200)
	det2.Attributes = map[string]any{"class_count": 10}
	events = evalWiredRule(t, def, "COUNT_ZONE", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events (count<=threshold), got %d", len(events))
	}
}

// TestWiredRule_FireDetectionClass: fine_tune_yolo_for_fire_detection
// when: {fact: class, operator: eq, value: fire}
func TestWiredRule_FireDetectionClass(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_fire_detected",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"DETECT_ZONE"}},
		When:    Condition{Fact: "class", Operator: "eq", Value: "fire"},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "fire_detected"}}},
	}

	// ROI 内 + 类别 fire → 触发
	det := makeDetection(1, 1, "fire", 0.9, 100, 100, 200, 200)
	events := evalWiredRule(t, def, "DETECT_ZONE", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (inside+class=fire), got %d", len(events))
	}
	if events[0].EventType != "fire_detected" {
		t.Fatalf("expected fire_detected, got %s", events[0].EventType)
	}

	// ROI 内但类别 smoke → 该规则不触发
	det2 := makeDetection(2, 2, "smoke", 0.9, 100, 100, 200, 200)
	events = evalWiredRule(t, def, "DETECT_ZONE", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events for smoke class, got %d", len(events))
	}
}

// TestWiredRule_ParkingFullClassCount: fine_tune_yolo_for_parking_space_monitoring
// when: {fact: class_count, operator: eq, value: {class: empty_space, threshold: 0}}
func TestWiredRule_ParkingFullClassCount(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_parking_full",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"ROI_PARKING"}},
		When: Condition{
			Fact:     "class_count",
			Operator: "eq",
			Value:    map[string]any{"class": "empty_space", "threshold": float64(0)},
		},
		Then: []Action{{Action: "alert", Params: map[string]any{"event_type": "parking_full"}}},
	}

	// ROI 内 + empty_space 计数 0 → 停车场满 → 触发
	det := makeDetection(1, 1, "empty_space", 0.9, 100, 100, 200, 200)
	det.Attributes = map[string]any{"class_count": 0}
	events := evalWiredRule(t, def, "ROI_PARKING", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (empty_space count=0), got %d", len(events))
	}
	if events[0].EventType != "parking_full" {
		t.Fatalf("expected parking_full, got %s", events[0].EventType)
	}

	// 计数 3 ≠ 0 → 不触发
	det2 := makeDetection(2, 1, "empty_space", 0.9, 100, 100, 200, 200)
	det2.Attributes = map[string]any{"class_count": 3}
	events = evalWiredRule(t, def, "ROI_PARKING", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events (count!=0), got %d", len(events))
	}
}

// TestWiredRule_PatientFallPoseAngle: patient_fall_detection
// when: {fact: pose_angle, operator: gt, value: 60}
//
// 语义说明：GetBodyAngle 返回躯干相对竖直方向的倾角（直立=0°、倒地=90°），
// 跌倒检测应为倾角 > 60°（2026-08-11 修正：原 manifest 为 lt 30，方向反了）。
func TestWiredRule_PatientFallPoseAngle(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_fall_detected",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"DETECT_ZONE"}},
		When:    Condition{Fact: "pose_angle", Operator: "gt", Value: float64(60)},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "fall_detected"}}},
	}

	// ROI 内 + 躯干倾角 75° > 60° → 跌倒 → 触发
	det := makeDetection(1, 0, "person", 0.9, 100, 100, 200, 200)
	det.KeyPoints = makeKeypointsWithAngle(75)
	events := evalWiredRule(t, def, "DETECT_ZONE", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (angle=75>60), got %d", len(events))
	}
	if events[0].EventType != "fall_detected" {
		t.Fatalf("expected fall_detected, got %s", events[0].EventType)
	}

	// 直立（15° ≤ 60°）→ 不触发
	det2 := makeDetection(2, 0, "person", 0.9, 100, 100, 200, 200)
	det2.KeyPoints = makeKeypointsWithAngle(15)
	events = evalWiredRule(t, def, "DETECT_ZONE", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events (angle=15<=60), got %d", len(events))
	}
}

// TestWiredRule_PillCountClassCount: pill_counting_using_yolov12
// when: {fact: class_count, operator: lt, value: {class: pill_type_a, threshold: 5}}
func TestWiredRule_PillCountClassCount(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_pill_count_anomaly",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"COUNT_ZONE"}},
		When: Condition{
			Fact:     "class_count",
			Operator: "lt",
			Value:    map[string]any{"class": "pill_type_a", "threshold": float64(5)},
		},
		Then: []Action{{Action: "alert", Params: map[string]any{"event_type": "pill_count_anomaly"}}},
	}

	// ROI 内 + pill_type_a 计数 2 < 5 → 药量不足 → 触发
	det := makeDetection(1, 1, "pill_type_a", 0.9, 100, 100, 200, 200)
	det.Attributes = map[string]any{"class_count": 2}
	events := evalWiredRule(t, def, "COUNT_ZONE", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (count=2<5), got %d", len(events))
	}
	if events[0].EventType != "pill_count_anomaly" {
		t.Fatalf("expected pill_count_anomaly, got %s", events[0].EventType)
	}

	// 计数 8 ≥ 5 → 不触发
	det2 := makeDetection(2, 1, "pill_type_a", 0.9, 100, 100, 200, 200)
	det2.Attributes = map[string]any{"class_count": 8}
	events = evalWiredRule(t, def, "COUNT_ZONE", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events (count=8>=5), got %d", len(events))
	}
}

// TestWiredRule_PlateOcrText: vehicle_number_plate_recognition
// when: {fact: ocr_text, operator: matches, value: "^[A-Z0-9]{6,8}$"}
func TestWiredRule_PlateOcrText(t *testing.T) {
	def := &DSLRuleDef{
		ID:      "rule_plate_match",
		Enabled: true,
		Trigger: Trigger{Event: "enter_region", RoiRefs: []string{"DETECT_ZONE"}},
		When:    Condition{Fact: "ocr_text", Operator: "matches", Value: "^[A-Z0-9]{6,8}$"},
		Then:    []Action{{Action: "alert", Params: map[string]any{"event_type": "plate_recognized"}}},
	}

	// ROI 内 + OCR 文本匹配车牌正则 → 触发
	det := makeDetection(1, 0, "plate", 0.9, 100, 100, 200, 200)
	det.Attributes = map[string]any{"ocr_text": "ABC1234"}
	events := evalWiredRule(t, def, "DETECT_ZONE", true, det)
	if len(events) != 1 {
		t.Fatalf("expected 1 event (ocr matches plate regex), got %d", len(events))
	}
	if events[0].EventType != "plate_recognized" {
		t.Fatalf("expected plate_recognized, got %s", events[0].EventType)
	}

	// OCR 文本不匹配（含小写/过短）→ 不触发
	det2 := makeDetection(2, 0, "plate", 0.9, 100, 100, 200, 200)
	det2.Attributes = map[string]any{"ocr_text": "ab12"}
	events = evalWiredRule(t, def, "DETECT_ZONE", true, det2)
	if len(events) != 0 {
		t.Fatalf("expected 0 events (ocr not matching), got %d", len(events))
	}

	// ROI 外即使匹配 → 不触发
	det3 := makeDetection(3, 0, "plate", 0.9, 100, 100, 200, 200)
	det3.Attributes = map[string]any{"ocr_text": "XYZ7890"}
	events = evalWiredRule(t, def, "DETECT_ZONE", false, det3)
	if len(events) != 0 {
		t.Fatalf("expected 0 events outside ROI, got %d", len(events))
	}
}
