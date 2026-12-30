package api

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/scenario"
)

// checkPassed 报告名为 name 的校验项是否通过。
func checkPassed(t *testing.T, checks []gin.H, name string) bool {
	t.Helper()
	for _, c := range checks {
		if c["name"] == name {
			return c["passed"].(bool)
		}
	}
	t.Fatalf("check %q not found in results", name)
	return false
}

func TestValidateVideoDeclaration_LayoutEnum(t *testing.T) {
	cases := []struct {
		layout string
		pass   bool
	}{
		{"single", true}, {"focus", true}, {"pip", true},
		{"split", true}, {"bev", true}, {"dashboard", true},
		{"", true}, // 缺省合法
		{"unknown", false},
	}
	for _, tc := range cases {
		ui := &scenario.UIDeclaration{
			Video: &scenario.VideoDeclaration{Layout: tc.layout},
		}
		checks := validateUIDeclaration(ui)
		got := checkPassed(t, checks, "video.layout")
		if got != tc.pass {
			t.Errorf("layout=%q passed=%v want %v", tc.layout, got, tc.pass)
		}
	}
}

func TestValidateVideoDeclaration_OverlayModeEnum(t *testing.T) {
	cases := []struct {
		mode string
		pass bool
	}{
		{"server", true}, {"client", true}, {"mixed", true},
		{"", true}, // 缺省合法
		{"client-only", false},
	}
	for _, tc := range cases {
		ui := &scenario.UIDeclaration{
			Video: &scenario.VideoDeclaration{OverlayMode: tc.mode},
		}
		checks := validateUIDeclaration(ui)
		got := checkPassed(t, checks, "video.overlay_mode")
		if got != tc.pass {
			t.Errorf("overlay_mode=%q passed=%v want %v", tc.mode, got, tc.pass)
		}
	}
}

func TestValidateVideoDeclaration_LayerTypes(t *testing.T) {
	ui := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Layers: []scenario.UIOverlay{
				{ID: "bbox", Type: "bbox", DataKey: "detections"},
				{ID: "heat", Type: "heatmap", DataKey: "heatmap"},
				{ID: "bad", Type: "unknown_type", DataKey: "x"},
			},
		},
	}
	checks := validateUIDeclaration(ui)
	// 基础类型 bbox 与扩展类型 heatmap 应通过；未知类型应失败
	if !checkPassed(t, checks, "video.layer_type:bbox (id=bbox)") {
		t.Error("bbox layer should pass")
	}
	if !checkPassed(t, checks, "video.layer_type:heatmap (id=heat)") {
		t.Error("heatmap layer should pass")
	}
	if checkPassed(t, checks, "video.layer_type:unknown_type (id=bad)") {
		t.Error("unknown layer type should fail")
	}
}

func TestValidateVideoDeclaration_PipConfig(t *testing.T) {
	// data_key 必填、position 枚举、scale 范围
	ui := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			PiP: &scenario.VideoPip{
				DataKey:  "depth",
				Position: "br",
				Scale:    0.22,
			},
		},
	}
	if !checkPassed(t, validateUIDeclaration(ui), "video.pip") {
		t.Error("valid pip should pass")
	}

	uiBad := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			PiP: &scenario.VideoPip{
				DataKey:  "",       // 缺 data_key
				Position: "middle", // 非法位置
				Scale:    1.5,      // 越界
			},
		},
	}
	if checkPassed(t, validateUIDeclaration(uiBad), "video.pip") {
		t.Error("invalid pip should fail")
	}
}

func TestValidateVideoDeclaration_SplitConfig(t *testing.T) {
	ui := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Split: &scenario.VideoSplit{Mode: "lr", Second: "detections"},
		},
	}
	if !checkPassed(t, validateUIDeclaration(ui), "video.split") {
		t.Error("valid split should pass")
	}

	uiBad := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Split: &scenario.VideoSplit{Mode: "diagonal", Second: ""}, // 非法 mode + 缺 second
		},
	}
	if checkPassed(t, validateUIDeclaration(uiBad), "video.split") {
		t.Error("invalid split should fail")
	}
}

func TestValidateVideoDeclaration_DecorKind(t *testing.T) {
	ui := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Decor: []scenario.VideoDecor{
				{ID: "hud", Kind: "hud", DataKey: "collision_warning"},
				{ID: "bad", Kind: "invalid_kind"},
			},
		},
	}
	checks := validateUIDeclaration(ui)
	if !checkPassed(t, checks, "video.decor_kind:hud (id=hud)") {
		t.Error("hud decor should pass")
	}
	if checkPassed(t, checks, "video.decor_kind:invalid_kind (id=bad)") {
		t.Error("invalid decor kind should fail")
	}
}

func TestValidateVideoDeclaration_FocusConfig(t *testing.T) {
	// focus 正常（readout 非空）应通过
	ui := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Focus: &scenario.VideoFocus{Readout: []string{"collision_warning", "distance"}},
		},
	}
	if !checkPassed(t, validateUIDeclaration(ui), "video.focus") {
		t.Error("valid focus should pass")
	}

	// focus.readout 含空字符串应失败
	uiBad := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Focus: &scenario.VideoFocus{Readout: []string{"", "distance"}},
		},
	}
	if checkPassed(t, validateUIDeclaration(uiBad), "video.focus") {
		t.Error("focus with empty readout entry should fail")
	}

	// focus 为空对象应通过（无强制字段）
	uiEmpty := &scenario.UIDeclaration{
		Video: &scenario.VideoDeclaration{
			Focus: &scenario.VideoFocus{},
		},
	}
	if !checkPassed(t, validateUIDeclaration(uiEmpty), "video.focus") {
		t.Error("empty focus should pass")
	}
}

func TestValidateUIDeclaration_NilVideoNoRegression(t *testing.T) {
	// 无 video 字段时不应产生任何 video.* 校验项（零回归）
	ui := &scenario.UIDeclaration{
		Overlays: []scenario.UIOverlay{
			{ID: "bbox", Type: "bbox", DataKey: "detections"},
		},
	}
	checks := validateUIDeclaration(ui)
	for _, c := range checks {
		name := c["name"].(string)
		if len(name) >= 5 && name[:5] == "video" {
			t.Errorf("no video.* checks expected when Video is nil, got %q", name)
		}
	}
	// 基础 overlay 校验仍工作
	if !checkPassed(t, checks, "overlay_type:bbox (id=bbox)") {
		t.Error("base bbox overlay should still pass")
	}
}
