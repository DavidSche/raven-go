package seed

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"

	"golang.org/x/crypto/bcrypt"
)

func SeedIfEmpty(ctx context.Context, s store.Store, cfg *config.Config) error {
	if err := seedModels(ctx, s, cfg); err != nil {
		return err
	}
	if err := seedProfiles(ctx, s); err != nil {
		return err
	}
	if err := seedAIGlobalConfig(ctx, s, cfg); err != nil {
		return err
	}
	if err := seedScenarios(ctx, s); err != nil {
		return err
	}
	if err := seedScenePackages(ctx, s, cfg); err != nil {
		return err
	}
	if err := seedDefaultUser(ctx, s); err != nil {
		return err
	}
	if err := seedDefaultSystemConfigs(ctx, s); err != nil {
		return err
	}
	return nil
}

func seedModels(ctx context.Context, s store.Store, cfg *config.Config) error {
	models, err := s.ListModels(ctx)
	if err != nil {
		return err
	}
	if len(models) > 0 {
		return nil
	}
	// When auto_sync is enabled, skip seeding default models -
	// the ModelScanner will auto-register them from the models directory.
	if cfg.AI.AutoSync {
		return nil
	}
	for _, m := range defaultModels(cfg) {
		if err := s.SaveModel(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func seedProfiles(ctx context.Context, s store.Store) error {
	profiles, err := s.ListProfiles(ctx)
	if err != nil {
		return err
	}
	if len(profiles) > 0 {
		return nil
	}
	for _, p := range defaultProfiles() {
		if err := s.SaveProfile(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func seedAIGlobalConfig(ctx context.Context, s store.Store, cfg *config.Config) error {
	val, err := s.GetAIGlobalConfig(ctx, "use_cuda")
	if err != nil {
		return err
	}
	if val == "" {
		useCUDA := fmt.Sprintf("%v", cfg.AI.UseCUDA)
		if err := s.SaveAIGlobalConfig(ctx, "use_cuda", useCUDA); err != nil {
			return err
		}
	}

	// use_coreml：macOS GPU/ANE 加速开关（与 use_cuda 同语义：YAML 缺省、DB 覆盖）
	val, err = s.GetAIGlobalConfig(ctx, "use_coreml")
	if err != nil {
		return err
	}
	if val == "" {
		useCoreML := fmt.Sprintf("%v", cfg.AI.UseCoreML)
		if err := s.SaveAIGlobalConfig(ctx, "use_coreml", useCoreML); err != nil {
			return err
		}
	}

	val, err = s.GetAIGlobalConfig(ctx, "onnx_lib_path")
	if err != nil {
		return err
	}
	if val == "" {
		onnxLibPath := cfg.AI.OnnxLibPath
		if onnxLibPath == "" {
			// 按 GOOS 选择动态库扩展名（dll/so/dylib），非 Windows 下
			// .so 对 darwin 是无效路径——macOS 动态库为 .dylib
			// （2026-09-18 macOS 部署说明编写时实测捕获）。
			switch runtime.GOOS {
			case "windows":
				onnxLibPath = "./lib/onnxruntime.dll"
			case "darwin":
				onnxLibPath = "./lib/onnxruntime.dylib"
			default:
				onnxLibPath = "./lib/onnxruntime.so"
			}
		}
		if err := s.SaveAIGlobalConfig(ctx, "onnx_lib_path", onnxLibPath); err != nil {
			return err
		}
	}

	val, err = s.GetAIGlobalConfig(ctx, "models_dir")
	if err != nil {
		return err
	}
	if val == "" {
		modelsDir := cfg.AI.GetEffectiveModelsDir()
		if err := s.SaveAIGlobalConfig(ctx, "models_dir", modelsDir); err != nil {
			return err
		}
	}

	val, err = s.GetAIGlobalConfig(ctx, "auto_sync")
	if err != nil {
		return err
	}
	if val == "" {
		autoSync := fmt.Sprintf("%v", cfg.AI.AutoSync)
		if err := s.SaveAIGlobalConfig(ctx, "auto_sync", autoSync); err != nil {
			return err
		}
	}

	return nil
}

func defaultModels(cfg *config.Config) []*model.ModelRecord {
	modelsDir := cfg.AI.GetEffectiveModelsDir()
	return []*model.ModelRecord{
		{
			ID:         "default",
			Type:       "yolo26",
			ModelPath:  filepath.Join(modelsDir, "yolo26", "yolo26n.onnx"),
			NumThreads: 1,
			// 与 yolo26 引擎 DefaultConfig 对齐：Conf 0.45 / IOU 0.45 / InputSize 1280
			ConfThreshold: 0.45,
			IOUThreshold:  0.45,
			InputSize:     1280,
			NumClasses:    80,
			Classes:       []int{0},
			Half:          false,
			Segmentation:  false,
			Task:          "detect",
			Description:   "默认人体检测模型（COCO class 0: person）",
			// 默认模型开箱即用：channel.model_key 与 AI.DefaultModel 均指向 default，
			// 若种子不启用，全新库上任何场景部署校验都会被「模型未启用」拦住
			// （2026-09-18 真实场景演示实测发现）。
			Enabled: true,
		},
		{
			ID:         "pose",
			Type:       "yolo26-pose",
			ModelPath:  filepath.Join(modelsDir, "yolo26", "yolo26n-pose.onnx"),
			NumThreads: 1,
			// 与 yolo26 引擎 DefaultPoseConfig 对齐：Conf 0.45 / IOU 0.45 / InputSize 1280
			ConfThreshold: 0.45,
			IOUThreshold:  0.45,
			InputSize:     1280,
			NumClasses:    1,
			Classes:       []int{0},
			Half:          false,
			Segmentation:  false,
			Task:          "pose",
			Description:   "人体姿态估计模型，输出17个关键点",
		},
		{
			ID:         "seg",
			Type:       "yolo26-seg",
			ModelPath:  filepath.Join(modelsDir, "yolo26", "yolo26n-seg.onnx"),
			NumThreads: 1,
			// 与 yolo26 引擎 DefaultSegConfig 对齐：IOU 0.45 / MaskThreshold 0.5 / InputSize 1280
			ConfThreshold: 0.45,
			IOUThreshold:  0.45,
			MaskThreshold: 0.5,
			InputSize:     1280,
			NumClasses:    80,
			Classes:       []int{0},
			Half:          false,
			Segmentation:  true,
			Task:          "seg",
			Description:   "实例分割模型，输出bbox+mask",
		},
		{
			ID:            "vehicle",
			Type:          "yolo26",
			ModelPath:     filepath.Join(modelsDir, "yolo26", "yolo26n-vehicle.onnx"),
			NumThreads:    1,
			ConfThreshold: 0.4,
			IOUThreshold:  0.5,
			InputSize:     640,
			NumClasses:    8,
			Classes:       []int{1, 2, 3, 5, 7},
			Half:          false,
			Segmentation:  false,
			Task:          "detect",
			Description:   "车辆检测模型（COCO: bicycle/car/motorcycle/bus/truck）",
		},
		{
			ID:         "dfine-det",
			Type:       "dfine",
			ModelPath:  filepath.Join(modelsDir, "dfine", "dfine_n_coco.onnx"),
			NumThreads: 1,
			// 与 dfine 引擎 DefaultConfig 对齐：Conf 0.5
			ConfThreshold: 0.5,
			InputSize:     640,
			NumClasses:    80,
			Classes:       []int{0},
			Half:          false,
			Segmentation:  false,
			Task:          "detect",
			Description:   "D-FINE detection（Fine-grained Distribution Refinement），基于Transformer的端到端检测",
		},
		{
			ID:         "dfine-seg",
			Type:       "dfine-seg",
			ModelPath:  filepath.Join(modelsDir, "dfine_seg", "dfine_seg_s_1x3x640x640.onnx"),
			NumThreads: 1,
			// 与 dfine 引擎 DefaultConfig 对齐：Conf 0.5
			ConfThreshold: 0.5,
			InputSize:     640,
			NumClasses:    80,
			Classes:       []int{0},
			Half:          false,
			Segmentation:  true,
			Task:          "segmentation",
			Description:   "D-FINE-seg 实例分割，输出bbox+mask，基于Transformer的端到端分割",
		},
	}
}

func defaultProfiles() []*model.ProfileRecord {
	fps10 := 10
	fps5 := 5
	fps15 := 15
	return []*model.ProfileRecord{
		{
			Name:        "crowd_count",
			Description: "人流密度统计，关闭跟踪和规则引擎，最大化吞吐",
			ModelKey:    "default",
			Version:     1,
			TargetFPS:   &fps10,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: false},
				{Name: "rule_engine", Enabled: false},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.3}},
				{Name: "motion_compensation", Enabled: false},
				{Name: "overlay", Enabled: true},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "person_detect",
			Description: "普通人员检测，启用跟踪和 ROI 规则",
			ModelKey:    "default",
			Version:     1,
			TargetFPS:   &fps15,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.35}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "person_pose",
			Description: "人员姿态/行为检测，detect+pose多模型协作，pose使用ROI模式裁剪推理",
			ModelKey:    "default",
			Version:     1,
			TargetFPS:   &fps5,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.6}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": false, "draw_keypoints": true, "draw_skeleton": true, "keypoint_radius": 4, "keypoint_thresh": 0.5}},
				{Name: "inferencer", Enabled: true, ModelKey: "default", Mode: "frame"},
				{Name: "inferencer", Enabled: true, ModelKey: "pose", Mode: "roi"},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "ppe_detect",
			Description: "安全帽/反光衣检测，detect+seg多模型协作，seg使用ROI模式裁剪推理",
			ModelKey:    "default",
			Version:     1,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: false},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0, 1, 2}, "min_conf": 0.45}},
				{Name: "motion_compensation", Enabled: false},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_mask": true}},
				{Name: "inferencer", Enabled: true, ModelKey: "default", Mode: "frame"},
				{Name: "inferencer", Enabled: true, ModelKey: "seg", Mode: "roi"},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "parking",
			Description: "智能停车场管理，车辆检测+停车位占用判断+跟踪",
			ModelKey:    "vehicle",
			Version:     1,
			TargetFPS:   &fps10,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{1, 2, 3, 5, 7}, "min_conf": 0.4}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_label": true, "draw_conf": true, "line_thickness": 2}},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "traffic",
			Description: "交通流量分析，车辆检测+跟踪+越线计数+速度估算",
			ModelKey:    "vehicle",
			Version:     1,
			TargetFPS:   &fps10,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "speed_estimator", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{1, 2, 3, 5, 7}, "min_conf": 0.4}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_label": true, "draw_conf": true, "line_thickness": 2}},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "fall_detect_pose",
			Description: "人员摔倒检测，使用pose模型+关键点分析+规则引擎",
			ModelKey:    "pose",
			Version:     1,
			TargetFPS:   &fps5,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.5}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_keypoints": true, "draw_skeleton": true, "keypoint_radius": 5, "keypoint_thresh": 0.4}},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "fall_detect_multi",
			Description: "人员摔倒检测，detect+pose多模型协作，pose使用ROI模式裁剪推理",
			ModelKey:    "default",
			Version:     1,
			TargetFPS:   &fps5,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.5}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_keypoints": true, "draw_skeleton": true, "keypoint_radius": 5, "keypoint_thresh": 0.4}},
				{Name: "inferencer", Enabled: true, ModelKey: "default", Mode: "frame"},
				{Name: "inferencer", Enabled: true, ModelKey: "pose", Mode: "roi"},
				{Name: "broadcast", Enabled: true},
			}},
		},
		{
			Name:        "vehicle_detect",
			Description: "通用车辆检测，启用跟踪和规则引擎",
			ModelKey:    "vehicle",
			TargetFPS:   &fps10,
			Pipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{1, 2, 3, 5, 7}, "min_conf": 0.4}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true},
				{Name: "broadcast", Enabled: true},
			}},
		},
	}
}

func seedScenarios(ctx context.Context, s store.Store) error {
	existing, err := s.ListScenarios(ctx)
	if err != nil {
		return err
	}
	existingIDs := make(map[string]bool)
	for _, sc := range existing {
		existingIDs[sc.ID] = true
	}
	for _, sc := range defaultScenarios() {
		if existingIDs[sc.ID] {
			continue
		}
		if err := s.CreateScenario(ctx, sc); err != nil {
			return err
		}
		for _, asset := range sc.SpatialAssets {
			if err := s.CreateSpatialAsset(ctx, sc.ID, asset); err != nil {
				return err
			}
		}
		for _, rule := range sc.Rules {
			if err := s.SaveRule(ctx, rule); err != nil {
				return err
			}
			if err := s.AssociateRuleWithScenario(ctx, rule.ID, sc.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func defaultScenarios() []*model.Scenario {
	return []*model.Scenario{
		{
			ID:              "preset_parking",
			Name:            "智能停车场管理",
			Description:     "停车位占用检测与计数，车辆进出监控。需绑定摄像头通道后绘制停车位ROI",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{1, 2, 3, 5, 7}, "min_conf": 0.4}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_label": true, "draw_conf": true, "line_thickness": 2}},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_parking_spot_occupied", Name: "停车位占用检测", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{}, ClassValue: ""},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle"}}}},
					Then: []model.ActionRef{
						{Action: "tag", Params: map[string]any{"key": "parking_status", "value": "occupied"}},
						{Action: "alert", Params: map[string]any{"event_type": "parking_occupied", "message": "停车位被车辆占用"}},
					},
				},
				{
					ID: "rule_parking_spot_released", Name: "停车位释放通知", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "exit_region", RoiRefs: []string{}, ClassValue: ""},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle"}}}},
					Then: []model.ActionRef{
						{Action: "tag", Params: map[string]any{"key": "parking_status", "value": "available"}},
						{Action: "alert", Params: map[string]any{"event_type": "parking_released", "message": "停车位已释放"}},
					},
				},
				{
					ID: "rule_parking_spot_count", Name: "停车位占用计数", Enabled: true, ChannelID: "",
					Trigger:   model.RuleTrigger{Event: "in_region", RoiRefs: []string{}, ClassValue: ""},
					When:      model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle"}}}},
					Aggregate: &model.AggregateDef{Type: "count", WindowSec: 0},
					Having:    &model.HavingCondition{Operator: ">", Value: 0},
					Then: []model.ActionRef{
						{Action: "count", Params: map[string]any{"key": "parking_occupied_count"}},
					},
				},
			},
			Tags: []string{"preset", "parking", "vehicle"},
		},
		{
			ID:              "preset_traffic",
			Name:            "交通流量分析",
			Description:     "车辆越线计数、方向统计、速度监控。需绑定摄像头通道后绘制计数线",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "speed_estimator", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{1, 2, 3, 5, 7}, "min_conf": 0.4}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_label": true, "draw_conf": true, "line_thickness": 2}},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_traffic_cross_line", Name: "车辆越线计数", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "cross_line", RoiRefs: []string{}, ClassValue: ""},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle", "bicycle"}}}},
					Then: []model.ActionRef{
						{Action: "alert", Params: map[string]any{"event_type": "traffic_cross_line", "message": "车辆越线通过"}},
						{Action: "count", Params: map[string]any{"key": "traffic_cross_count"}},
					},
				},
				{
					ID: "rule_traffic_enter_zone", Name: "车辆进入监控区", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{}, ClassValue: ""},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "in", Value: []any{"car", "truck", "bus", "motorcycle"}}}},
					Then: []model.ActionRef{
						{Action: "alert", Params: map[string]any{"event_type": "traffic_enter", "message": "车辆进入监控区域"}},
					},
				},
			},
			Tags: []string{"preset", "traffic", "counting"},
		},
		{
			ID:              "preset_ppe",
			Name:            "PPE安全装备检测",
			Description:     "安全帽/反光衣合规检测，detect+seg多模型协作，进入区域自动告警截图。需绑定摄像头通道后绘制PPE区域ROI",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: false},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0, 1, 2}, "min_conf": 0.45}},
				{Name: "motion_compensation", Enabled: false},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_mask": true}},
				{Name: "inferencer", Enabled: true, ModelKey: "default", Mode: "frame"},
				{Name: "inferencer", Enabled: true, ModelKey: "seg", Mode: "roi"},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_ppe_enter_zone", Name: "人员进入PPE区域", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{}, ClassValue: "person"},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Then: []model.ActionRef{
						{Action: "snapshot", Params: map[string]any{}},
						{Action: "alert", Params: map[string]any{"event_type": "ppe_enter", "message": "人员进入PPE检测区域"}},
					},
				},
				{
					ID: "rule_ppe_zone_count", Name: "PPE区域人员计数", Enabled: true, ChannelID: "",
					Trigger:   model.RuleTrigger{Event: "in_region", RoiRefs: []string{}, ClassValue: "person"},
					When:      model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Aggregate: &model.AggregateDef{Type: "count", WindowSec: 0},
					Having:    &model.HavingCondition{Operator: ">", Value: 0},
					Then: []model.ActionRef{
						{Action: "count", Params: map[string]any{"key": "ppe_person_count"}},
					},
				},
			},
			Tags: []string{"preset", "ppe", "safety"},
		},
		{
			ID:              "preset_fall",
			Name:            "人员摔倒检测",
			Description:     "detect+pose多模型协作，基于姿态关键点分析检测人员摔倒并自动告警截图。需绑定摄像头通道后绘制监控区域ROI",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.5}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true, Params: map[string]any{"draw_bbox": true, "draw_keypoints": true, "draw_skeleton": true, "keypoint_radius": 5, "keypoint_thresh": 0.4}},
				{Name: "inferencer", Enabled: true, ModelKey: "default", Mode: "frame"},
				{Name: "inferencer", Enabled: true, ModelKey: "pose", Mode: "roi"},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_fall_enter_monitor", Name: "人员进入监控区域", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{}, ClassValue: "person"},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Then: []model.ActionRef{
						{Action: "alert", Params: map[string]any{"event_type": "fall_enter", "message": "人员进入摔倒监控区域"}},
					},
				},
				{
					ID: "rule_fall_dwell_alert", Name: "人员区域徘徊告警", Enabled: true, ChannelID: "",
					Trigger:       model.RuleTrigger{Event: "dwell_time", RoiRefs: []string{}, DwellThreshold: 30, ClassValue: "person"},
					When:          model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					DwellTimeMode: "continuous",
					Then: []model.ActionRef{
						{Action: "snapshot", Params: map[string]any{}},
						{Action: "alert", Params: map[string]any{"event_type": "fall_dwell", "message": "人员在监控区域停留超时，可能摔倒"}},
					},
				},
			},
			Tags: []string{"preset", "fall", "pose"},
		},
		{
			ID:              "preset_intrusion",
			Name:            "区域入侵检测",
			Description:     "人员进入指定区域自动告警截图，支持闯入/徘徊/禁区三种模式。需绑定摄像头通道后绘制区域ROI",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.35}},
				{Name: "motion_compensation", Enabled: true},
				{Name: "overlay", Enabled: true},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_intrusion_enter", Name: "区域入侵告警", Enabled: true, ChannelID: "",
					Trigger: model.RuleTrigger{Event: "enter_region", RoiRefs: []string{}, ClassValue: "person"},
					When:    model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Then: []model.ActionRef{
						{Action: "snapshot", Params: map[string]any{}},
						{Action: "alert", Params: map[string]any{"event_type": "intrusion", "cooldown": 2, "message": "检测到人员闯入禁区"}},
					},
				},
				{
					ID: "rule_intrusion_dwell", Name: "禁区徘徊检测", Enabled: true, ChannelID: "",
					Trigger:       model.RuleTrigger{Event: "dwell_time", RoiRefs: []string{}, DwellThreshold: 10, ClassValue: "person"},
					When:          model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					DwellTimeMode: "continuous",
					Then: []model.ActionRef{
						{Action: "alert", Params: map[string]any{"event_type": "loitering", "cooldown": 3, "message": "检测到人员在禁区内徘徊"}},
					},
				},
				{
					ID: "rule_intrusion_count", Name: "入侵区域人员计数", Enabled: true, ChannelID: "",
					Trigger:   model.RuleTrigger{Event: "in_region", RoiRefs: []string{}, ClassValue: "person"},
					When:      model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Aggregate: &model.AggregateDef{Type: "count", WindowSec: 0},
					Having:    &model.HavingCondition{Operator: ">", Value: 0},
					Then: []model.ActionRef{
						{Action: "count", Params: map[string]any{"key": "intrusion_person_count"}},
					},
				},
			},
			Tags: []string{"preset", "intrusion", "security"},
		},
		{
			ID:              "preset_crowd",
			Name:            "人流密度统计",
			Description:     "区域内人员计数和密度分析，高密度自动告警。需绑定摄像头通道后绘制统计区域ROI",
			Status:          "draft",
			ChannelBindings: []model.ChannelBinding{},
			DefaultPipeline: &model.PipelineDef{Stages: []model.PipelineStageDef{
				{Name: "tracker", Enabled: true},
				{Name: "rule_engine", Enabled: true},
				{Name: "filter", Enabled: true, Params: map[string]any{"classes": []any{0}, "min_conf": 0.3}},
				{Name: "motion_compensation", Enabled: false},
				{Name: "overlay", Enabled: true},
				{Name: "broadcast", Enabled: true},
			}},
			SpatialAssets: []*model.SpatialAsset{},
			Rules: []*model.RuleDef{
				{
					ID: "rule_crowd_region_count", Name: "区域人员计数", Enabled: true, ChannelID: "",
					Trigger:   model.RuleTrigger{Event: "in_region", RoiRefs: []string{}, ClassValue: "person"},
					When:      model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Aggregate: &model.AggregateDef{Type: "count", WindowSec: 0},
					Having:    &model.HavingCondition{Operator: ">", Value: 0},
					Then: []model.ActionRef{
						{Action: "count", Params: map[string]any{"key": "crowd_person_count"}},
					},
				},
				{
					ID: "rule_crowd_high_density", Name: "高密度告警", Enabled: true, ChannelID: "",
					Trigger:   model.RuleTrigger{Event: "in_region", RoiRefs: []string{}, ClassValue: "person"},
					When:      model.RuleCondition{All: []model.RuleCondition{{Fact: "class", Operator: "eq", Value: "person"}}},
					Aggregate: &model.AggregateDef{Type: "count", WindowSec: 30},
					Having:    &model.HavingCondition{Operator: ">=", Value: 10},
					Then: []model.ActionRef{
						{Action: "alert", Params: map[string]any{"event_type": "crowd_high_density", "message": "区域人员密度过高，请注意安全"}},
					},
				},
			},
			Tags: []string{"preset", "crowd", "counting"},
		},
	}
}

func seedDefaultUser(ctx context.Context, s store.Store) error {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	admin := &model.UserRecord{
		ID:                     "user_admin",
		Username:               "admin",
		PasswordHash:           string(hash),
		DisplayName:            "Administrator",
		Role:                   "admin",
		Status:                 "active",
		PasswordChangeRequired: true,
	}
	return s.SaveUser(ctx, admin)
}

func seedDefaultSystemConfigs(ctx context.Context, s store.Store) error {
	categories, err := s.ListSystemConfigCategories(ctx)
	if err != nil {
		return err
	}
	if len(categories) > 0 {
		return nil
	}

	configs := []*model.SystemConfig{
		{ID: "channel_max_channels", Category: "channel", Key: "max_channels", Value: "16", ValueType: "int", Description: "最大通道数（重启生效）", IsPublic: true, SortOrder: 1},
		{ID: "channel_target_fps", Category: "channel", Key: "target_fps", Value: "25", ValueType: "int", Description: "目标分析帧率（重启生效）", IsPublic: true, SortOrder: 2},
		{ID: "channel_source_fps", Category: "channel", Key: "source_fps", Value: "25", ValueType: "int", Description: "视频源帧率（重启生效）", IsPublic: true, SortOrder: 3},
		{ID: "channel_read_width", Category: "channel", Key: "read_width", Value: "640", ValueType: "int", Description: "解码宽度（重启生效）", IsPublic: true, SortOrder: 4},
		{ID: "channel_read_height", Category: "channel", Key: "read_height", Value: "480", ValueType: "int", Description: "解码高度（重启生效）", IsPublic: true, SortOrder: 5},
		{ID: "channel_rtsp_transport", Category: "channel", Key: "rtsp_transport", Value: "tcp", ValueType: "string", Description: "RTSP传输协议 (tcp/udp)（重启生效）", IsPublic: true, SortOrder: 6},
		{ID: "channel_drop_frames", Category: "channel", Key: "drop_frames", Value: "true", ValueType: "bool", Description: "启用丢帧策略（重启生效）", IsPublic: true, SortOrder: 7},
		{ID: "channel_adaptive_drop", Category: "channel", Key: "adaptive_drop", Value: "true", ValueType: "bool", Description: "自适应丢帧（重启生效）", IsPublic: true, SortOrder: 8},
		{ID: "channel_max_retries", Category: "channel", Key: "max_retries", Value: "-1", ValueType: "int", Description: "最大重连次数（-1=无限，0=不重连）", IsPublic: true, SortOrder: 9},
		{ID: "channel_reconnect_base_delay", Category: "channel", Key: "reconnect_base_delay", Value: "2000", ValueType: "int", Description: "重连基础退避延迟（毫秒）", IsPublic: true, SortOrder: 10},
		{ID: "channel_reconnect_max_delay", Category: "channel", Key: "reconnect_max_delay", Value: "60000", ValueType: "int", Description: "重连最大退避延迟（毫秒）", IsPublic: true, SortOrder: 11},
		{ID: "channel_reconnect_slow_probe", Category: "channel", Key: "reconnect_slow_probe", Value: "10", ValueType: "int", Description: "进入慢速探测的重试次数阈值", IsPublic: true, SortOrder: 12},
		{ID: "channel_reconnect_slow_interval", Category: "channel", Key: "reconnect_slow_interval", Value: "300000", ValueType: "int", Description: "慢速探测间隔（毫秒，默认5分钟）", IsPublic: true, SortOrder: 13},
		{ID: "channel_read_frame_timeout", Category: "channel", Key: "read_frame_timeout", Value: "5000", ValueType: "int", Description: "读帧超时（毫秒）", IsPublic: true, SortOrder: 14},
		{ID: "channel_decoder_start_retries", Category: "channel", Key: "decoder_start_retries", Value: "3", ValueType: "int", Description: "解码器启动内部重试次数", IsPublic: true, SortOrder: 15},
		{ID: "channel_decoder_start_delay", Category: "channel", Key: "decoder_start_delay", Value: "500", ValueType: "int", Description: "解码器启动重试间隔（毫秒）", IsPublic: true, SortOrder: 16},
		{ID: "channel_validate_timeout", Category: "channel", Key: "validate_timeout", Value: "5000", ValueType: "int", Description: "首帧验证超时（毫秒）", IsPublic: true, SortOrder: 17},
		{ID: "channel_health_check_interval", Category: "channel", Key: "health_check_interval", Value: "5000", ValueType: "int", Description: "健康检查间隔（毫秒）", IsPublic: true, SortOrder: 18},
		{ID: "channel_health_degraded_sec", Category: "channel", Key: "health_degraded_sec", Value: "10", ValueType: "int", Description: "无帧超过此秒数标记降级", IsPublic: true, SortOrder: 19},
		{ID: "channel_health_disconnected_sec", Category: "channel", Key: "health_disconnected_sec", Value: "60", ValueType: "int", Description: "无帧超过此秒数标记断线", IsPublic: true, SortOrder: 20},

		{ID: "runtime_max_batch", Category: "runtime", Key: "max_batch", Value: "4", ValueType: "int", Description: "推理最大批处理数（重启生效）", IsPublic: true, SortOrder: 1},
		{ID: "runtime_num_workers", Category: "runtime", Key: "num_workers", Value: "4", ValueType: "int", Description: "推理工作线程数（重启生效）", IsPublic: true, SortOrder: 2},
		{ID: "runtime_queue_size", Category: "runtime", Key: "queue_size", Value: "16", ValueType: "int", Description: "推理队列大小（重启生效）", IsPublic: true, SortOrder: 3},
		{ID: "runtime_global_max_fps", Category: "runtime", Key: "global_max_fps", Value: "120", ValueType: "int", Description: "全局最大FPS（重启生效）", IsPublic: true, SortOrder: 4},
		{ID: "runtime_global_drop_ratio", Category: "runtime", Key: "global_drop_ratio", Value: "0.3", ValueType: "float", Description: "全局丢帧比例（重启生效）", IsPublic: true, SortOrder: 5},
		{ID: "runtime_scheduling_strategy", Category: "runtime", Key: "scheduling_strategy", Value: "round_robin", ValueType: "string", Description: "调度策略 (round_robin/weighted)（重启生效）", IsPublic: true, SortOrder: 6},
		{ID: "runtime_adaptive_enabled", Category: "runtime", Key: "adaptive_enabled", Value: "true", ValueType: "bool", Description: "启用自适应批处理（重启生效）", IsPublic: true, SortOrder: 7},
		{ID: "runtime_predict_timeout", Category: "runtime", Key: "predict_timeout", Value: "30000", ValueType: "int", Description: "推理超时（毫秒）", IsPublic: true, SortOrder: 8},

		{ID: "scenario_idle_timeout_ms", Category: "scenario", Key: "idle_timeout_ms", Value: "300000", ValueType: "int", Description: "TaskPipeline 空闲超时（毫秒，5分钟）", IsPublic: true, SortOrder: 1},
		{ID: "scenario_cleanup_interval_ms", Category: "scenario", Key: "cleanup_interval_ms", Value: "60000", ValueType: "int", Description: "清理检查间隔（毫秒，1分钟）", IsPublic: true, SortOrder: 2},
		{ID: "scenario_release_timeout_ms", Category: "scenario", Key: "release_timeout_ms", Value: "10000", ValueType: "int", Description: "TaskPipeline 释放超时（毫秒，10秒）", IsPublic: true, SortOrder: 3},
		{ID: "scenario_track_ttl", Category: "scenario", Key: "track_ttl", Value: "5", ValueType: "int", Description: "OverlayCache 轨迹存活帧数", IsPublic: true, SortOrder: 4},

		{ID: "store_conn_max_lifetime_ms", Category: "store", Key: "conn_max_lifetime_ms", Value: "1800000", ValueType: "int", Description: "数据库连接最大存活时间（毫秒，30分钟）", IsPublic: true, SortOrder: 1},
		{ID: "store_conn_max_idle_time_ms", Category: "store", Key: "conn_max_idle_time_ms", Value: "300000", ValueType: "int", Description: "数据库连接最大空闲时间（毫秒，5分钟）", IsPublic: true, SortOrder: 2},

		{ID: "logging_level", Category: "logging", Key: "level", Value: "info", ValueType: "string", Description: "日志级别 (debug/info/warn/error)（重启生效）", IsPublic: true, SortOrder: 1},
		{ID: "logging_format", Category: "logging", Key: "format", Value: "json", ValueType: "string", Description: "日志格式 (json/text)（重启生效）", IsPublic: true, SortOrder: 2},

		{ID: "webrtc_video_codec", Category: "webrtc", Key: "video_codec", Value: "VP8", ValueType: "string", Description: "视频编码格式 (VP8/H264)（重启生效）", IsPublic: true, SortOrder: 1},
		{ID: "webrtc_bitrate", Category: "webrtc", Key: "bitrate", Value: "2000000", ValueType: "int", Description: "视频码率 (bps)（重启生效）", IsPublic: true, SortOrder: 2},
		{ID: "webrtc_every_n", Category: "webrtc", Key: "every_n", Value: "1", ValueType: "int", Description: "发送帧间隔（重启生效）", IsPublic: true, SortOrder: 3},
		{ID: "webrtc_encoder_restart_consecutive_errors", Category: "webrtc", Key: "encoder_restart_consecutive_errors", Value: "3", ValueType: "int", Description: "编码器连续错误重启阈值（重启生效）", IsPublic: true, SortOrder: 4},
		{ID: "webrtc_encoder_suspend_timeout_count", Category: "webrtc", Key: "encoder_suspend_timeout_count", Value: "10", ValueType: "int", Description: "编码器挂起超时次数阈值（重启生效）", IsPublic: true, SortOrder: 5},
		{ID: "webrtc_encoder_backoff_base_ms", Category: "webrtc", Key: "encoder_backoff_base_ms", Value: "10000", ValueType: "int", Description: "编码器退避基础延迟（毫秒）（重启生效）", IsPublic: true, SortOrder: 6},
		{ID: "webrtc_encoder_retry_min_interval_ms", Category: "webrtc", Key: "encoder_retry_min_interval_ms", Value: "2000", ValueType: "int", Description: "编码器最小重试间隔（毫秒）（重启生效）", IsPublic: true, SortOrder: 7},

		{ID: "tracker_type", Category: "tracker", Key: "type", Value: "bytetrack", ValueType: "string", Description: "跟踪器类型 (bytetrack)（重启生效）", IsPublic: true, SortOrder: 1},
		{ID: "tracker_max_age", Category: "tracker", Key: "max_age", Value: "30", ValueType: "int", Description: "跟踪最大存活帧数（重启生效）", IsPublic: true, SortOrder: 2},
		{ID: "tracker_min_hits", Category: "tracker", Key: "min_hits", Value: "3", ValueType: "int", Description: "确认跟踪最小命中数（重启生效）", IsPublic: true, SortOrder: 3},
		{ID: "tracker_iou_threshold", Category: "tracker", Key: "iou_threshold", Value: "0.3", ValueType: "float", Description: "IoU匹配阈值（重启生效）", IsPublic: true, SortOrder: 4},
		{ID: "tracker_track_thresh", Category: "tracker", Key: "track_thresh", Value: "0.5", ValueType: "float", Description: "跟踪置信度阈值（重启生效）", IsPublic: true, SortOrder: 5},

		{ID: "ls_ml_auth_mode", Category: "labelstudio", Key: "ls_ml_auth_mode", Value: "none", ValueType: "string", Description: "ML Backend 认证模式 (none/basic)", IsPublic: true, SortOrder: 1},
		{ID: "ls_ml_basic_user", Category: "labelstudio", Key: "ls_ml_basic_user", Value: "raven", ValueType: "string", Description: "ML Backend Basic Auth 用户名", IsPublic: true, SortOrder: 2},
		{ID: "ls_ml_basic_pass", Category: "labelstudio", Key: "ls_ml_basic_pass", Value: "raven", ValueType: "string", Description: "ML Backend Basic Auth 密码", IsPublic: false, SortOrder: 3},
		{ID: "ls_tls_verify", Category: "labelstudio", Key: "ls_tls_verify", Value: "true", ValueType: "bool", Description: "是否验证 Label Studio TLS 证书；true=验证（安全默认），false=跳过（自签名证书场景）", IsPublic: true, SortOrder: 4},
		{ID: "labelstudio.ls_ml_backend_url", Category: "labelstudio", Key: "ls_ml_backend_url", Value: "", ValueType: "string", Description: "Label Studio 注册 ML Backend 时使用的本机访问地址（raven-go 对外可访问的 /ls 端点，如 http://192.168.1.10:8080/ls）", IsPublic: true, SortOrder: 5},
		{ID: "labelstudio.export_root_dir", Category: "labelstudio", Key: "export_root_dir", Value: "./exports", ValueType: "string", Description: "Label Studio 导出文件根目录", IsPublic: true, SortOrder: 6},

		// CVAT 配置
		{ID: "cvat.export_root_dir", Category: "cvat", Key: "export_root_dir", Value: "./data/cvat/exports", ValueType: "string", Description: "CVAT 导出文件根目录", IsPublic: true, SortOrder: 1},
	}

	return s.BatchSaveSystemConfigs(ctx, configs)
}

// seedScenePackages 从 scene_packages/ 目录增量同步内置场景包
func seedScenePackages(ctx context.Context, s store.Store, cfg *config.Config) error {
	return SyncScenePackagesFromDir(ctx, s, "")
}

// SyncScenePackagesFromDir 增量同步场景包目录到数据库
// - 新增：目录中有但数据库中没有的场景包 → 导入
// - 更新：checksum 变化的场景包 → 更新
// - 删除：数据库中有 builtin 标记但目录中已不存在的 → 删除
func SyncScenePackagesFromDir(ctx context.Context, s store.Store, overrideDir string) error {
	// 查找 scene_packages 目录
	packagesDir := overrideDir
	if packagesDir == "" {
		packagesDir = ResolveScenePackagesDir()
	}
	if packagesDir == "" {
		return nil
	}

	matches := findManifestsRecursive(packagesDir)
	if len(matches) == 0 {
		return nil
	}

	// 构建磁盘上的场景包映射: pkg_id+version -> manifestInfo
	diskPackages := make(map[string]*diskPackageInfo)
	for _, manifestPath := range matches {
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			logger.Warnw("failed to read manifest", "path", manifestPath, "error", err)
			continue
		}

		var manifest struct {
			PkgID         string `json:"pkg_id"`
			Version       string `json:"version"`
			Name          string `json:"name"`
			SchemaVersion string `json:"schema_version"`
			Description   string `json:"description"`
			Category      string `json:"category"`
			Thumbnail     string `json:"thumbnail"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			logger.Warnw("failed to parse manifest", "path", manifestPath, "error", err)
			continue
		}
		if manifest.PkgID == "" {
			logger.Warnw("manifest missing pkg_id", "path", manifestPath)
			continue
		}

		key := manifest.PkgID + "@" + manifest.Version
		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		diskPackages[key] = &diskPackageInfo{
			Manifest:     manifest,
			Data:         data,
			Checksum:     checksum,
			ManifestPath: manifestPath,
		}
	}

	// 获取数据库中已有的场景包
	existing, err := s.ListScenePackages(ctx)
	if err != nil {
		return err
	}

	// 构建已有场景包映射
	existingMap := make(map[string]*model.ScenePackageRecord)
	for _, pkg := range existing {
		key := pkg.PkgID + "@" + pkg.Version
		existingMap[key] = pkg
	}

	// 1. 新增或更新
	for key, info := range diskPackages {
		existingPkg, exists := existingMap[key]
		if !exists {
			// 新增
			now := time.Now()
			pkgRecord := &model.ScenePackageRecord{
				ID:            fmt.Sprintf("sp_builtin_%s", info.Manifest.PkgID),
				PkgID:         info.Manifest.PkgID,
				Name:          info.Manifest.Name,
				Version:       info.Manifest.Version,
				SchemaVersion: info.Manifest.SchemaVersion,
				Description:   info.Manifest.Description,
				Category:      info.Manifest.Category,
				Thumbnail:     info.Manifest.Thumbnail,
				Author:        "raven-team",
				Tags:          []string{"builtin"},
				Manifest:      json.RawMessage(info.Data),
				Status:        "imported",
				FilePath:      info.ManifestPath,
				Checksum:      info.Checksum,
				IsBuiltin:     true, // m11: 持久化标记内置包
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := s.SaveScenePackage(ctx, pkgRecord); err != nil {
				logger.Warnw("failed to save scene package", "pkgID", pkgRecord.ID, "error", err)
			}
		} else if existingPkg.Checksum != info.Checksum {
			// 更新（manifest 内容变化）
			existingPkg.Name = info.Manifest.Name
			existingPkg.SchemaVersion = info.Manifest.SchemaVersion
			existingPkg.Description = info.Manifest.Description
			existingPkg.Category = info.Manifest.Category
			existingPkg.Thumbnail = info.Manifest.Thumbnail
			existingPkg.Manifest = json.RawMessage(info.Data)
			existingPkg.FilePath = info.ManifestPath
			existingPkg.Checksum = info.Checksum
			existingPkg.IsBuiltin = true // m11: 确保迁移后 is_builtin 字段被正确设置
			existingPkg.UpdatedAt = time.Now()
			if err := s.SaveScenePackage(ctx, existingPkg); err != nil {
				logger.Warnw("failed to update scene package", "pkgID", existingPkg.ID, "error", err)
			}
		}
	}

	// 2. 删除：数据库中有 builtin 标记但磁盘上已不存在的
	for key, pkg := range existingMap {
		if !isBuiltinPackage(pkg) {
			continue // 只处理内置场景包
		}
		if _, exists := diskPackages[key]; !exists {
			if err := s.DeleteScenePackage(ctx, pkg.ID); err != nil {
				logger.Warnw("failed to delete stale scene package", "pkgID", pkg.ID, "error", err)
			}
		}
	}

	return nil
}

type diskPackageInfo struct {
	Manifest struct {
		PkgID         string `json:"pkg_id"`
		Version       string `json:"version"`
		Name          string `json:"name"`
		SchemaVersion string `json:"schema_version"`
		Description   string `json:"description"`
		Category      string `json:"category"`
		Thumbnail     string `json:"thumbnail"`
	}
	Data         []byte
	Checksum     string
	ManifestPath string
}

// isBuiltinPackage 检查是否为内置场景包
// m11: 优先使用持久化的 IsBuiltin 字段；对于迁移前未填充该字段的历史记录，
// 回退到 ID 前缀/tags 检查以保证向后兼容
func isBuiltinPackage(pkg *model.ScenePackageRecord) bool {
	if pkg.IsBuiltin {
		return true
	}
	// 向后兼容：is_builtin 列迁移前创建的包
	if pkg.ID != "" && len(pkg.ID) > 11 && pkg.ID[:11] == "sp_builtin_" {
		return true
	}
	for _, tag := range pkg.Tags {
		if tag == "builtin" {
			return true
		}
	}
	return false
}

// findManifestsRecursive 递归查找 dir 下所有层级的 manifest.json，
// 替代原 filepath.Glob(dir, "*", "manifest.json") 只能匹配一级子目录的限制。
func findManifestsRecursive(dir string) []string {
	var matches []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && d.Name() == "manifest.json" {
			matches = append(matches, path)
		}
		return nil
	})
	return matches
}

// ResolveScenePackagesDir 查找 scene_packages 目录
func ResolveScenePackagesDir() string {
	packagesDir := filepath.Join(".", "scene_packages")
	if len(findManifestsRecursive(packagesDir)) > 0 {
		return packagesDir
	}
	// 尝试相对于可执行文件的路径
	exePath, _ := filepath.Abs(".")
	packagesDir = filepath.Join(exePath, "scene_packages")
	if len(findManifestsRecursive(packagesDir)) > 0 {
		return packagesDir
	}
	return ""
}
