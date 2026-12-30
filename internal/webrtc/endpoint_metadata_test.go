package webrtc

import (
	"encoding/json"
	"image"
	"reflect"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// TestBuildFrameMetadata_CornersNormalized verifies OBB corners are propagated
// from pixel coordinates (types.Detection.Corners) to normalized [0,1] metadata.
func TestBuildFrameMetadata_CornersNormalized(t *testing.T) {
	result := &types.InferenceResult{
		ChannelID:   "ch1",
		FrameID:     1,
		FrameWidth:  640,
		FrameHeight: 480,
		Detections: []*types.Detection{
			{
				TrackID: 1,
				ClassID: 2,
				Score:   0.9,
				Box:     image.Rect(80, 100, 160, 200),
				Corners: []types.Corner{
					{X: 80, Y: 100},
					{X: 160, Y: 105},
					{X: 155, Y: 200},
					{X: 75, Y: 195},
				},
			},
			{
				TrackID: 2,
				ClassID: 3,
				Score:   0.8,
				Box:     image.Rect(0, 0, 32, 48),
				// 无 Corners：非 obb 任务应不产生 JSON 字段
			},
		},
	}
	pc := &PeerConnection{}
	md := pc.buildFrameMetadata(result)

	if len(md.Objects) != 2 {
		t.Fatalf("Objects = %d, want 2", len(md.Objects))
	}

	// OBB 检测：corners 归一化透传
	if len(md.Objects[0].Corners) != 4 {
		t.Fatalf("Objects[0].Corners = %d, want 4", len(md.Objects[0].Corners))
	}
	want := []CornerMetadata{
		{X: 0.125, Y: 0.208}, // 80/640, 100/480
		{X: 0.25, Y: 0.219},  // 160/640, 105/480
		{X: 0.242, Y: 0.417}, // 155/640, 200/480
		{X: 0.117, Y: 0.406}, // 75/640, 195/480
	}
	if !reflect.DeepEqual(md.Objects[0].Corners, want) {
		t.Errorf("Corners = %+v, want %+v", md.Objects[0].Corners, want)
	}

	// 非 obb 检测：Corners 为空
	if len(md.Objects[1].Corners) != 0 {
		t.Errorf("Objects[1].Corners = %+v, want empty", md.Objects[1].Corners)
	}

	// JSON 序列化：非 obb 无 corners 字段（omitempty）
	data, err := json.Marshal(md.Objects[1])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "corners") {
		t.Errorf("non-obb detection should omit corners field, got %s", data)
	}
}

// TestBuildFrameMetadata_CornersRoundTrip 验证归一化/像素坐标换算的往返一致性：
// 引擎像素 corners → buildFrameMetadata 归一化（3 位小数）→ 前端按 canvas 尺寸反算像素。
// 该测试模拟前端反算（× frameW/H），断言与原始像素坐标的误差不超过 3 位小数舍入上界
// （0.0005 × frameW，即 1920 宽 ≈ 0.96px、640 宽 ≈ 0.32px），从而证明 WebRTC 下行 overlay
// 与后端 snapshot 快照（直接按像素画 corners）在相同帧上位置一致。
func TestBuildFrameMetadata_CornersRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		w, h int
	}{
		{name: "640x480", w: 640, h: 480},
		{name: "1920x1080", w: 1920, h: 1080},
		{name: "1280x720", w: 1280, h: 720},
	}
	// 一个明显旋转的 OBB（非轴对齐）
	pixelCorners := []types.Corner{
		{X: 100, Y: 120},
		{X: 480, Y: 132},
		{X: 468, Y: 400},
		{X: 88, Y: 388},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := &types.InferenceResult{
				ChannelID:   "ch1",
				FrameID:     1,
				FrameWidth:  tc.w,
				FrameHeight: tc.h,
				Detections: []*types.Detection{
					{
						TrackID: 1,
						ClassID: 2,
						Score:   0.9,
						Box:     image.Rect(88, 120, 480, 400),
						Corners: pixelCorners,
					},
				},
			}
			pc := &PeerConnection{}
			md := pc.buildFrameMetadata(result)

			got := md.Objects[0].Corners
			if len(got) != len(pixelCorners) {
				t.Fatalf("Corners = %d, want %d", len(got), len(pixelCorners))
			}

			// 3 位小数舍入的最大误差 = 0.0005 × 帧宽（归一化坐标空间），
			// 反算回像素后放大到 0.0005 × frameW 像素。
			maxErrX := 0.0005*float64(tc.w) + 1e-9
			maxErrY := 0.0005*float64(tc.h) + 1e-9

			for i, c := range got {
				// 前端反算：round(c.X,3) * canvasW，其中 canvasW = 视频原生像素宽
				//（video-player.tsx 用 video.videoWidth 设置 canvas 尺寸，与 frameW 一致）
				rx := c.X * float64(tc.w)
				ry := c.Y * float64(tc.h)
				if dx := absFloat(rx - float64(pixelCorners[i].X)); dx > maxErrX {
					t.Errorf("corner[%d] X round-trip: recovered %.2f, original %d, err %.3fpx > %.3fpx",
						i, rx, pixelCorners[i].X, dx, maxErrX)
				}
				if dy := absFloat(ry - float64(pixelCorners[i].Y)); dy > maxErrY {
					t.Errorf("corner[%d] Y round-trip: recovered %.2f, original %d, err %.3fpx > %.3fpx",
						i, ry, pixelCorners[i].Y, dy, maxErrY)
				}
			}
		})
	}
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// TestBuildFrameMetadata_NoStageData verifies that without StageData the
// FrameMetadata omits the stageData field entirely (zero-regression).
func TestBuildFrameMetadata_NoStageDataOmitted(t *testing.T) {
	md := FrameMetadata{
		Version:   "1.0",
		ChannelID: "ch1",
		FrameID:   1,
	}
	data, err := json.Marshal(md)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "stageData") {
		t.Errorf("stageData should be omitted when nil, got %s", data)
	}
}

// TestEnforceStageDataBudget_UnderBudget verifies no trimming when within budget.
func TestEnforceStageDataBudget_UnderBudget(t *testing.T) {
	md := FrameMetadata{
		ChannelID: "ch1",
		FrameID:   1,
		StageData: &StageDataSnapshot{
			FrameID: 1,
			Values: map[string]any{
				"speed": 5.2,
				"count": 3,
			},
		},
	}
	data, err := enforceStageDataBudget(&md)
	if err != nil {
		t.Fatalf("enforce: %v", err)
	}
	if !strings.Contains(string(data), "speed") {
		t.Errorf("speed key should be retained within budget, got %s", data)
	}
	if md.StageData == nil || len(md.StageData.Values) != 2 {
		t.Errorf("both keys should be retained, got %d", len(md.StageData.Values))
	}
}

// TestEnforceStageDataBudget_OverBudget verifies trimming drops largest keys first
// and ultimately drops StageData entirely if still over budget.
func TestEnforceStageDataBudget_OverBudget(t *testing.T) {
	// 构造一个远超 16KB 的 StageData：一个大 key + 一个小 key
	big := strings.Repeat("x", 20*1024) // 20KB value
	md := FrameMetadata{
		ChannelID: "ch1",
		FrameID:   1,
		StageData: &StageDataSnapshot{
			FrameID: 1,
			Values: map[string]any{
				"big":   big,
				"small": 1,
			},
		},
	}
	data, err := enforceStageDataBudget(&md)
	if err != nil {
		t.Fatalf("enforce: %v", err)
	}
	if len(data) > stageDataBudgetBytes {
		t.Errorf("final data %d bytes exceeds budget %d", len(data), stageDataBudgetBytes)
	}
	// big 应被剔除；small 应保留（除非整体仍超限）
	if md.StageData != nil {
		if _, ok := md.StageData.Values["big"]; ok {
			t.Error("big key should have been dropped")
		}
	}
}

// TestEnforceStageDataBudget_NilStageData verifies nil StageData is a no-op.
func TestEnforceStageDataBudget_NilStageData(t *testing.T) {
	md := FrameMetadata{
		ChannelID: "ch1",
		FrameID:   1,
	}
	data, err := enforceStageDataBudget(&md)
	if err != nil {
		t.Fatalf("enforce: %v", err)
	}
	if strings.Contains(string(data), "stageData") {
		t.Errorf("stageData should be omitted, got %s", data)
	}
}
