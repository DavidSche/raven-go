package inference

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DavidSche/raven-onnxruntime/vision/dfine"
	"github.com/DavidSche/raven-onnxruntime/vision/edgecrafter"
	"github.com/DavidSche/raven-onnxruntime/vision/groundedsam2"
	"github.com/DavidSche/raven-onnxruntime/vision/groundingdino"
	"github.com/DavidSche/raven-onnxruntime/vision/ltdetr"
	"github.com/DavidSche/raven-onnxruntime/vision/rfdetr"
	"github.com/DavidSche/raven-onnxruntime/vision/yolo26"
	"github.com/DavidSche/raven-onnxruntime/vision/yolov11"
)

// 跨仓库契约（与 raven-console/src/lib/model-presets.test.ts「预设 ↔ 引擎默认值对照」同源）：
//
//	权威源头 = raven-onnxruntime/vision/*/config.go 的 Default*Config()
//	（引擎默认值为唯一权威；raven-go scanner 按官方导出约定对齐）。
//
// 修改规则：
//   - 改引擎 Default*Config() → 必须同步更新本表（引擎变更会直接导致本测试失败）与
//     raven-console/src/lib/model-presets.ts 及 model-presets.test.ts；
//   - 改 scanner 推导值 → 必须保持与引擎默认值一致（有意偏差见 TestScannerIntentionalDeviations）。
//
// 已钉住的对齐结论：
//   - yolo26 家族 IOU=0.45、InputSize=1280（官方导出 imgsz；静态输入模型如 yolo26x
//     固定 640 由引擎 GetInputShape 自动适配，不改变 scanner 默认值）
//   - yolov11 家族 IOU=0.50、InputSize=640；yolov11-obb 1024；yolo26-obb 1280
//   - rf-detr/ltdetr/edgecrafter 引擎 InputSize=0（自动），scanner 按官方导出约定钉住 640
//   - rf-detr-kp InputSize=576 / NumClasses=90；edgecrafter-pose NumClasses=2

// engDefaults 是引擎 Default*Config 的权威值。engine Config 中不存在的字段
// （hasIOU/hasNCls=false，如 dfine/ltdetr 无 IOUThreshold，groundingdino 无 NumClasses）
// 不参与比较。
type engDefaults struct {
	conf    float32
	iou     float32
	hasIOU  bool
	size    int
	ncls    int
	hasNCls bool
}

func yolo26Defaults(kind string) engDefaults {
	var c yolo26.Config
	switch kind {
	case "det":
		c = yolo26.DefaultDetConfig()
	case "seg":
		c = yolo26.DefaultSegConfig()
	case "pose":
		c = yolo26.DefaultPoseConfig()
	case "obb":
		c = yolo26.DefaultOBBConfig()
	}
	return engDefaults{conf: c.ConfThreshold, iou: c.IOUThreshold, hasIOU: true, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func yolov11Defaults(kind string) engDefaults {
	var c yolov11.Config
	switch kind {
	case "det":
		c = yolov11.DefaultDetConfig()
	case "seg":
		c = yolov11.DefaultSegConfig()
	case "pose":
		c = yolov11.DefaultPoseConfig()
	case "obb":
		c = yolov11.DefaultOBBConfig()
	}
	return engDefaults{conf: c.ConfThreshold, iou: c.IOUThreshold, hasIOU: true, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func rfdetrDefaults(kind string) engDefaults {
	var c rfdetr.Config
	switch kind {
	case "det":
		c = rfdetr.DefaultDetConfig()
	case "seg":
		c = rfdetr.DefaultSegConfig()
	case "kp":
		c = rfdetr.DefaultKpConfig()
	}
	return engDefaults{conf: c.ConfThreshold, iou: c.IOUThreshold, hasIOU: true, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func ltdetrDefaults() engDefaults {
	c := ltdetr.DefaultDetConfig()
	return engDefaults{conf: c.ConfThreshold, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func edgecrafterDefaults(kind string) engDefaults {
	var c edgecrafter.Config
	switch kind {
	case "det":
		c = edgecrafter.DefaultDetConfig()
	case "seg":
		c = edgecrafter.DefaultSegConfig()
	case "pose":
		c = edgecrafter.DefaultPoseConfig()
	}
	return engDefaults{conf: c.ConfThreshold, iou: c.IOUThreshold, hasIOU: true, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func dfineDefaults(kind string) engDefaults {
	var c dfine.Config
	switch kind {
	case "det":
		c = dfine.DefaultDetConfig()
	case "seg":
		c = dfine.DefaultSegConfig()
	}
	return engDefaults{conf: c.ConfThreshold, size: c.InputSize, ncls: c.NumClasses, hasNCls: true}
}

func groundingdinoDefaults() engDefaults {
	c := groundingdino.DefaultConfig()
	return engDefaults{conf: c.ConfThreshold, size: c.InputSize}
}

func groundedsam2Defaults() engDefaults {
	c := groundedsam2.DefaultSegConfig()
	return engDefaults{conf: c.ConfThreshold, size: c.InputSize}
}

type scannerEngineCase struct {
	file string // 代表文件名（官方导出命名约定）
	typ  string // 期望推导出的模型类型
	eng  engDefaults

	// 对齐规则（引擎值之外的钉住约定）：
	//  pinSize  — 引擎 InputSize=0（自动）时 scanner 按官方导出约定钉住的尺寸
	//  autoNCls — scanner NumClasses=0 = 使用引擎默认（工厂 0→引擎默认，防 OBB 越界 panic）
	pinSize  int
	autoNCls bool
}

var scannerEngineCases = []scannerEngineCase{
	// ── YOLO26（引擎 DefaultConfig: Conf 0.45 / IOU 0.45 / InputSize 1280 / NumClasses 80）──
	{file: "/models/yolo26n.onnx", typ: "yolo26", eng: yolo26Defaults("det")},
	{file: "/models/yolo26n-seg.onnx", typ: "yolo26-seg", eng: yolo26Defaults("seg")},
	// DefaultPoseConfig: NumClasses=1（Conf/IOU/InputSize 继承 DefaultConfig）
	{file: "/models/yolo26n-pose.onnx", typ: "yolo26-pose", eng: yolo26Defaults("pose")},
	// DefaultOBBConfig: InputSize 1280 / NumClasses 15（scanner 0 = 使用引擎默认）
	{file: "/models/yolo26n-obb.onnx", typ: "yolo26-obb", eng: yolo26Defaults("obb"), autoNCls: true},

	// ── YOLOv11（引擎 DefaultConfig: Conf 0.45 / IOU 0.50 / InputSize 640 / NumClasses 80）──
	{file: "/models/yolov11n.onnx", typ: "yolov11", eng: yolov11Defaults("det")},
	{file: "/models/yolov11n-seg.onnx", typ: "yolov11-seg", eng: yolov11Defaults("seg")},
	{file: "/models/yolov11n-pose.onnx", typ: "yolov11-pose", eng: yolov11Defaults("pose")},
	// DefaultOBBConfig: InputSize 1024 / NumClasses 15（scanner 0 = 使用引擎默认）
	{file: "/models/yolo11n-obb.onnx", typ: "yolov11-obb", eng: yolov11Defaults("obb"), autoNCls: true},

	// ── RF-DETR（引擎 DefaultConfig: Conf 0.5 / IOU 0.45 / NumClasses 80；InputSize 0=自动）──
	{file: "/models/rf-detr-small.onnx", typ: "rf-detr", eng: rfdetrDefaults("det"), pinSize: 640},
	{file: "/models/rf-detr-seg.onnx", typ: "rf-detr-seg", eng: rfdetrDefaults("seg"), pinSize: 640},
	// DefaultKPConfig: InputSize 576 / NumClasses 90
	{file: "/models/rfdetr-keypoint-preview.onnx", typ: "rf-detr-kp", eng: rfdetrDefaults("kp")},

	// ── LTDETR（引擎 DefaultConfig: Conf 0.5 / NumClasses 80；InputSize 0=自动，无 IOU）──
	{file: "/models/ltdetr.onnx", typ: "ltdetr", eng: ltdetrDefaults(), pinSize: 640},

	// ── EdgeCrafter（引擎 DefaultConfig: Conf 0.5 / IOU 0.45 / NumClasses 80；InputSize 0=自动）──
	{file: "/models/edgecrafter.onnx", typ: "edgecrafter", eng: edgecrafterDefaults("det"), pinSize: 640},
	{file: "/models/edgecrafter-seg.onnx", typ: "edgecrafter-seg", eng: edgecrafterDefaults("seg"), pinSize: 640},
	// DefaultPoseConfig: NumClasses=2
	{file: "/models/edgecrafter-pose.onnx", typ: "edgecrafter-pose", eng: edgecrafterDefaults("pose"), pinSize: 640},

	// ── D-FINE（引擎 DefaultConfig: Conf 0.5 / InputSize 640 / NumClasses 80；无 IOU）──
	{file: "/models/dfine_n_coco.onnx", typ: "dfine", eng: dfineDefaults("det")},
	{file: "/models/dfine-seg.onnx", typ: "dfine-seg", eng: dfineDefaults("seg")},

	// ── GroundingDINO / Grounded-SAM-2（引擎: Conf 0.35 / InputSize 800；无 IOU/NumClasses）──
	{file: "/models/groundingdino.onnx", typ: "groundingdino", eng: groundingdinoDefaults()},
	{file: "/models/groundedsam2.onnx", typ: "grounded-sam2", eng: groundedsam2Defaults()},
}

// TestScannerDerivedConfigMatchesEngineDefaults 是 scanner 推导值 ↔ 引擎 Default*Config
// 的一致性测试：scanner 对官方导出命名文件推导出的配置必须与引擎默认值一致，
// 形成 raven-go(scanner) ↔ raven-onnxruntime(引擎) ↔ raven-console(预设) 三方闭环。
func TestScannerDerivedConfigMatchesEngineDefaults(t *testing.T) {
	for _, c := range scannerEngineCases {
		t.Run(c.typ, func(t *testing.T) {
			sc := inferModelConfigFromPath(c.file)
			if sc.Type != c.typ {
				t.Errorf("%s: Type = %q, want %q", c.file, sc.Type, c.typ)
			}
			if sc.ConfThreshold != c.eng.conf {
				t.Errorf("%s: ConfThreshold = %v, want 引擎 Default*Config %v", c.typ, sc.ConfThreshold, c.eng.conf)
			}
			if c.eng.hasIOU && sc.IOUThreshold != c.eng.iou {
				t.Errorf("%s: IOUThreshold = %v, want 引擎 Default*Config %v", c.typ, sc.IOUThreshold, c.eng.iou)
			}
			wantSize := c.eng.size
			if c.eng.size == 0 && c.pinSize > 0 {
				wantSize = c.pinSize // 引擎 InputSize=0（自动），scanner 钉住官方导出尺寸
			}
			if sc.InputSize != wantSize {
				t.Errorf("%s: InputSize = %d, want %d", c.typ, sc.InputSize, wantSize)
			}
			if c.eng.hasNCls {
				if c.autoNCls {
					if sc.NumClasses != 0 {
						t.Errorf("%s: NumClasses = %d, want 0（使用引擎默认 %d）", c.typ, sc.NumClasses, c.eng.ncls)
					}
				} else if sc.NumClasses != c.eng.ncls {
					t.Errorf("%s: NumClasses = %d, want 引擎 Default*Config %d", c.typ, sc.NumClasses, c.eng.ncls)
				}
			}
		})
	}
}

// scannerIntentionalDeviations 钉住 scanner 有意与引擎默认值不同的类型（真实模型元数据
// 或自定义模型约定），防止这些偏差被无意修改。每项都注释了与引擎/前端预设的关系。
type scannerIntentionalDeviation struct {
	file, typ  string
	conf, iou  float32
	size, ncls int
	reason     string
}

var scannerIntentionalDeviations = []scannerIntentionalDeviation{
	{
		file: "/models/yolo26n-cls.onnx", typ: "yolo26-cls",
		conf: 0, iou: 0, size: 640, ncls: 1000,
		reason: "分类模型输出 ImageNet-1k 1000 类（真实模型元数据），与引擎 DefaultClsConfig（面向自带 80 类模型）有意不同；分类不使用 conf/iou 阈值，InputSize 由引擎按真实输入形状自动适配",
	},
	{
		file: "/models/yolo11n-cls.onnx", typ: "yolov11-cls",
		conf: 0, iou: 0, size: 640, ncls: 1000,
		reason: "同上（yolov11-cls）",
	},
	{
		file: "/models/yolo26n-vehicle.onnx", typ: "yolo26",
		conf: 0.4, iou: 0.45, size: 640, ncls: 8,
		reason: "自定义车辆训练模型（COCO 子集 8 类，conf 0.4），非官方导出约定，无前端预设",
	},
}

func TestScannerIntentionalDeviations(t *testing.T) {
	for _, c := range scannerIntentionalDeviations {
		t.Run(c.typ, func(t *testing.T) {
			sc := inferModelConfigFromPath(c.file)
			if sc.Type != c.typ {
				t.Errorf("%s: Type = %q, want %q", c.file, sc.Type, c.typ)
			}
			if sc.ConfThreshold != c.conf {
				t.Errorf("%s: ConfThreshold = %v, want %v（有意偏差：%s）", c.typ, sc.ConfThreshold, c.conf, c.reason)
			}
			if sc.IOUThreshold != c.iou {
				t.Errorf("%s: IOUThreshold = %v, want %v（有意偏差：%s）", c.typ, sc.IOUThreshold, c.iou, c.reason)
			}
			if sc.InputSize != c.size {
				t.Errorf("%s: InputSize = %d, want %d（有意偏差：%s）", c.typ, sc.InputSize, c.size, c.reason)
			}
			if sc.NumClasses != c.ncls {
				t.Errorf("%s: NumClasses = %d, want %d（有意偏差：%s）", c.typ, sc.NumClasses, c.ncls, c.reason)
			}
		})
	}

	// OBB 引擎默认 NumClasses=15：scanner 推导 0 = 使用引擎默认，工厂（models/yolo26.go、
	// models/yolov11.go）在 cfg.NumClasses>0 时才覆盖，0 直接落到引擎默认 15，
	// 与 raven-console 预设 num_classes=15 一致（三方闭环）。
	if got := yolo26.DefaultOBBConfig().NumClasses; got != 15 {
		t.Errorf("yolo26 DefaultOBBConfig().NumClasses = %d, want 15（与 raven-console 预设一致）", got)
	}
	if got := yolov11.DefaultOBBConfig().NumClasses; got != 15 {
		t.Errorf("yolov11 DefaultOBBConfig().NumClasses = %d, want 15（与 raven-console 预设一致）", got)
	}
}

// TestDefaultConfigForTypeMatchesEngineDefaults 钉住手动注册 API 的默认值入口
// （internal/api RegisterModel 使用 inference.DefaultConfigForType 填充数值默认值）
// 与引擎 Default*Config 一致，避免第三个入口漂移。
func TestDefaultConfigForTypeMatchesEngineDefaults(t *testing.T) {
	for _, c := range scannerEngineCases {
		t.Run(c.typ, func(t *testing.T) {
			def := DefaultConfigForType(c.typ)
			if def.ConfThreshold != c.eng.conf {
				t.Errorf("%s: ConfThreshold = %v, want 引擎 Default*Config %v", c.typ, def.ConfThreshold, c.eng.conf)
			}
			if c.eng.hasIOU && def.IOUThreshold != c.eng.iou {
				t.Errorf("%s: IOUThreshold = %v, want 引擎 Default*Config %v", c.typ, def.IOUThreshold, c.eng.iou)
			}
			if c.typ == "yolo26-seg" || c.typ == "yolov11-seg" {
				if def.MaskThreshold != 0.50 {
					t.Errorf("%s: MaskThreshold = %v, want 引擎 DefaultSegConfig 0.5", c.typ, def.MaskThreshold)
				}
			}
			wantSize := c.eng.size
			if c.eng.size == 0 && c.pinSize > 0 {
				wantSize = c.pinSize
			}
			if def.InputSize != wantSize {
				t.Errorf("%s: InputSize = %d, want %d", c.typ, def.InputSize, wantSize)
			}
			if c.eng.hasNCls {
				if c.autoNCls {
					if def.NumClasses != 0 {
						t.Errorf("%s: NumClasses = %d, want 0（使用引擎默认 %d）", c.typ, def.NumClasses, c.eng.ncls)
					}
				} else if def.NumClasses != c.eng.ncls {
					t.Errorf("%s: NumClasses = %d, want 引擎 Default*Config %d", c.typ, def.NumClasses, c.eng.ncls)
				}
			}
		})
	}
}

// TestScannerRMPFallbackMatchesPathDerived 验证无 manifest 的 RMP 包回退推导
// （inferModelConfigFromRMPDir）与独立 ONNX 文件推导（inferModelConfigFromPath）
// 产出相同的引擎对齐默认值，使 RMP 回退默认值也纳入引擎一致性闭环。
func TestScannerRMPFallbackMatchesPathDerived(t *testing.T) {
	type fc struct{ file, typ string }
	cases := make([]fc, 0, len(scannerEngineCases)+len(scannerIntentionalDeviations))
	for _, c := range scannerEngineCases {
		cases = append(cases, fc{c.file, c.typ})
	}
	for _, d := range scannerIntentionalDeviations {
		cases = append(cases, fc{d.file, d.typ})
	}

	for _, c := range cases {
		t.Run(c.typ, func(t *testing.T) {
			dirName := strings.TrimSuffix(filepath.Base(c.file), filepath.Ext(c.file))
			dir := filepath.Join(t.TempDir(), dirName)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}

			cfg := inferModelConfigFromRMPDir(dir)
			if cfg.Type != c.typ {
				t.Errorf("%s: RMP fallback Type = %q, want %q", c.file, cfg.Type, c.typ)
			}
			if cfg.ModelPath != dir {
				t.Errorf("%s: RMP fallback ModelPath = %q, want 目录 %q", c.typ, cfg.ModelPath, dir)
			}

			// 与 path 推导（引擎对齐、已被 TestScannerDerivedConfigMatchesEngineDefaults 钉住）逐字段一致
			sc := inferModelConfigFromPath(c.file)
			if cfg.ConfThreshold != sc.ConfThreshold || cfg.IOUThreshold != sc.IOUThreshold ||
				cfg.MaskThreshold != sc.MaskThreshold ||
				cfg.InputSize != sc.InputSize || cfg.NumClasses != sc.NumClasses {
				t.Errorf("%s: RMP fallback 与 path 推导不一致 (fallback/path): conf=%v/%v iou=%v/%v mask=%v/%v size=%d/%d ncls=%d/%d",
					c.typ,
					cfg.ConfThreshold, sc.ConfThreshold,
					cfg.IOUThreshold, sc.IOUThreshold,
					cfg.MaskThreshold, sc.MaskThreshold,
					cfg.InputSize, sc.InputSize,
					cfg.NumClasses, sc.NumClasses)
			}
		})
	}
}

// TestScannerRMPFallbackSpecialTypes 钉住 RMP 专属类型（sam3/sam2/da3）无 manifest
// 回退时的约定默认值（与有 manifest 时 applyRMPSpecialTypeDefaults 一致）。
func TestScannerRMPFallbackSpecialTypes(t *testing.T) {
	cases := []struct {
		dir, typ   string
		size, ncls int
	}{
		{"sam3", "sam3", 1008, 0},
		{"sam2", "sam2", 1024, 0},
		{"da3", "depth-anything-v3", 518, 0},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), c.dir)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			cfg := inferModelConfigFromRMPDir(dir)
			if cfg.Type != c.typ {
				t.Errorf("Type = %q, want %q", cfg.Type, c.typ)
			}
			if cfg.InputSize != c.size {
				t.Errorf("%s: InputSize = %d, want %d", c.typ, cfg.InputSize, c.size)
			}
			if cfg.NumClasses != c.ncls {
				t.Errorf("%s: NumClasses = %d, want %d", c.typ, cfg.NumClasses, c.ncls)
			}
		})
	}
}
