package scenario

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

// TestCompose_SkipDetectionsVerifiesNoBBoxDrawn 验证 skipDetections=true 时
// 帧上不绘制检测框（bbox/skeleton/label），仅绘制 ROI 和 FPS 等非检测层。
// 这是修复"双框"问题的核心测试：DisplayBuffer 可用时 Compose 不应画检测框。
func TestCompose_SkipDetectionsVerifiesNoBBoxDrawn(t *testing.T) {
	// 创建一个 100x100 的纯黑帧
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))

	// 准备 OverlayFrameCache，包含一个检测
	cache := NewOverlayFrameCache(30)
	cache.Update([]*types.Detection{
		{
			ClassID:   0,
			ClassName: "person",
			Score:     0.9,
			TrackID:   1,
			Box:       image.Rect(10, 10, 50, 50),
		},
	})

	composer := NewAIOverlayComposer("test-ch", DefaultDrawConfig(), nil)

	// 先用 skipDetections=false 画一次，记录有颜色的像素数
	imgWithDets := image.NewRGBA(img.Bounds())
	copy(imgWithDets.Pix, img.Pix)
	composer.Compose(imgWithDets, cache, 0, nil, false)
	colorPixelsWithDets := countNonBlackPixels(imgWithDets)

	// 再用 skipDetections=true 画一次，记录有颜色的像素数
	imgSkipped := image.NewRGBA(img.Bounds())
	copy(imgSkipped.Pix, img.Pix)
	composer.Compose(imgSkipped, cache, 0, nil, true)
	colorPixelsSkipped := countNonBlackPixels(imgSkipped)

	// skipDetections=true 时绘制的像素应显著少于 false 时
	// （只有 ROI 在 nil roiManager 时不画，FPS=0 也不画，所以应该几乎没有颜色像素）
	if colorPixelsSkipped >= colorPixelsWithDets {
		t.Errorf("skipDetections=true should draw fewer pixels than false: skipped=%d, withDets=%d",
			colorPixelsSkipped, colorPixelsWithDets)
	}

	// skipDetections=true 时不应有检测框边缘像素
	// 检测框 [10,10,50,50] 的边缘像素应为非黑色
	if colorPixelsSkipped > 0 {
		// 检查检测框边缘区域是否有颜色（不应有）
		boxEdgePixels := countNonBlackPixelsInRegion(imgSkipped, 8, 8, 52, 52)
		if boxEdgePixels > 0 {
			t.Errorf("skipDetections=true should not draw bbox edges, found %d non-black pixels in bbox region",
				boxEdgePixels)
		}
	}
}

// TestCompose_WithoutDisplayBufferDrawsDetections 验证 skipDetections=false 时
// 正常绘制检测框（模拟无 DisplayBuffer 的场景）。
func TestCompose_WithoutDisplayBufferDrawsDetections(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))

	cache := NewOverlayFrameCache(30)
	cache.Update([]*types.Detection{
		{
			ClassID:   0,
			ClassName: "person",
			Score:     0.9,
			TrackID:   1,
			Box:       image.Rect(10, 10, 50, 50),
		},
	})

	composer := NewAIOverlayComposer("test-ch", DefaultDrawConfig(), nil)

	originalNonBlack := countNonBlackPixels(img)
	composer.Compose(img, cache, 0, nil, false)
	afterNonBlack := countNonBlackPixels(img)

	if afterNonBlack <= originalNonBlack {
		t.Errorf("skipDetections=false should draw detections: before=%d, after=%d",
			originalNonBlack, afterNonBlack)
	}
}

// countNonBlackPixels 统计非黑色像素数量
func countNonBlackPixels(img *image.RGBA) int {
	count := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r > 0 || g > 0 || b > 0 {
				count++
			}
		}
	}
	return count
}

// countNonBlackPixelsInRegion 统计指定区域内的非黑色像素数量
func countNonBlackPixelsInRegion(img *image.RGBA, x0, y0, x1, y1 int) int {
	count := 0
	for y := y0; y < y1 && y < img.Bounds().Dy(); y++ {
		for x := x0; x < x1 && x < img.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r > 0 || g > 0 || b > 0 {
				count++
			}
		}
	}
	return count
}
