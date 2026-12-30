package utils

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// newTestImage 创建指定大小的 RGBA 测试图像
func newTestImage(w, h int) *image.RGBA {
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

// pixelAt 获取图像指定坐标的 RGBA 值
func pixelAt(img draw.Image, x, y int) color.RGBA {
	return img.At(x, y).(color.RGBA)
}

// TestDrawRectangle draws a rectangle and verifies the border pixels are set.
func TestDrawRectangle(t *testing.T) {
	img := newTestImage(100, 100)
	rect := image.Rect(10, 10, 50, 50)
	c := color.RGBA{R: 255, G: 0, B: 0, A: 255}

	drawRectangle(img, rect, c, 2)

	// Top-left corner should be red
	if p := pixelAt(img, 10, 10); p.R != 255 || p.G != 0 {
		t.Errorf("expected red at (10,10), got %+v", p)
	}
	// Inside the rectangle should be black (default BGRA zero value)
	if p := pixelAt(img, 20, 20); p.R != 0 || p.G != 0 {
		t.Errorf("expected black at (20,20), got %+v", p)
	}
	// Far outside should be black
	if p := pixelAt(img, 80, 80); p.R != 0 || p.G != 0 {
		t.Errorf("expected black at (80,80), got %+v", p)
	}
	// Bottom side should be red at y=50
	if p := pixelAt(img, 30, 50); p.R != 255 || p.G != 0 {
		t.Errorf("expected red at (30,50), got %+v", p)
	}
	// Right side should be red at x=50
	if p := pixelAt(img, 50, 30); p.R != 255 || p.G != 0 {
		t.Errorf("expected red at (50,30), got %+v", p)
	}
}

// TestDrawRectangle_Thickness draws with thickness=1 and verifies.
func TestDrawRectangle_Thickness(t *testing.T) {
	img := newTestImage(50, 50)
	rect := image.Rect(5, 5, 15, 15)
	c := color.RGBA{R: 0, G: 255, B: 0, A: 255}

	drawRectangle(img, rect, c, 1)

	// Top edge
	if p := pixelAt(img, 10, 5); p.R != 0 || p.G != 255 {
		t.Errorf("expected green at (10,5), got %+v", p)
	}
	// Just inside should NOT be green
	if p := pixelAt(img, 10, 6); p.G != 0 {
		t.Errorf("expected black at (10,6), got %+v", p)
	}
}

// TestDrawDashedRectangle verifies dashed rectangle has gaps.
func TestDrawDashedRectangle(t *testing.T) {
	img := newTestImage(100, 100)
	rect := image.Rect(10, 10, 50, 50)
	c := color.RGBA{R: 0, G: 0, B: 255, A: 255}

	drawDashedRectangle(img, rect, c, 1)

	// Some pixels on top edge should be blue (dashLen=6, dashGap=4)
	// Pixel at x=10 (offset 0, within dashLen=6)
	if p := pixelAt(img, 10, 10); p.B != 255 {
		t.Errorf("expected blue at (10,10), got %+v", p)
	}
	// Pixel at x=16 (offset 6 = dashLen, within dashGap=4) should NOT be blue
	if p := pixelAt(img, 16, 10); p.B == 255 {
		t.Error("expected gap at (16,10), but pixel is blue")
	}
}

// TestDrawDashedRectangle_Thickness2 verifies thickness > 1 works.
func TestDrawDashedRectangle_Thickness2(t *testing.T) {
	img := newTestImage(60, 60)
	rect := image.Rect(5, 5, 20, 20)
	c := color.RGBA{R: 0, G: 0, B: 255, A: 255}

	drawDashedRectangle(img, rect, c, 2)

	// y=5 and y=6 should both be blue (thickness=2)
	if p := pixelAt(img, 6, 5); p.B != 255 {
		t.Errorf("expected blue at (6,5), got %+v", p)
	}
	if p := pixelAt(img, 6, 6); p.B != 255 {
		t.Errorf("expected blue at (6,6), got %+v", p)
	}
}

// TestDrawLine_Bresenham verifies Bresenham line drawing.
func TestDrawLine_Bresenham(t *testing.T) {
	img := newTestImage(50, 50)
	c := color.RGBA{R: 255, G: 255, B: 0, A: 255}

	drawLine(img, image.Pt(5, 5), image.Pt(20, 20), c)

	// Diagonal pixels should be yellow
	if p := pixelAt(img, 5, 5); p.R != 255 || p.G != 255 {
		t.Errorf("expected yellow at (5,5), got %+v", p)
	}
	if p := pixelAt(img, 12, 12); p.R != 255 || p.G != 255 {
		t.Errorf("expected yellow at (12,12), got %+v", p)
	}
	if p := pixelAt(img, 20, 20); p.R != 255 || p.G != 255 {
		t.Errorf("expected yellow at (20,20), got %+v", p)
	}
}

// TestDrawLine_Horizontal verifies horizontal line.
func TestDrawLine_Horizontal(t *testing.T) {
	img := newTestImage(50, 50)
	c := color.RGBA{R: 255, G: 0, B: 0, A: 255}

	drawLine(img, image.Pt(3, 10), image.Pt(30, 10), c)

	for x := 3; x <= 30; x++ {
		if p := pixelAt(img, x, 10); p.R != 255 {
			t.Errorf("expected red at (%d,10), got %+v", x, p)
			break
		}
	}
}

// TestDrawLine_Vertical verifies vertical line.
func TestDrawLine_Vertical(t *testing.T) {
	img := newTestImage(50, 50)
	c := color.RGBA{R: 0, G: 255, B: 0, A: 255}

	drawLine(img, image.Pt(10, 5), image.Pt(10, 40), c)

	for y := 5; y <= 40; y++ {
		if p := pixelAt(img, 10, y); p.G != 255 {
			t.Errorf("expected green at (10,%d), got %+v", y, p)
			break
		}
	}
}

// TestDrawROI_Triangle draws ROI with 3 points.
func TestDrawROI_Triangle(t *testing.T) {
	img := newTestImage(100, 100)
	points := []image.Point{
		{X: 10, Y: 10},
		{X: 50, Y: 10},
		{X: 30, Y: 50},
	}
	c := color.RGBA{R: 255, G: 0, B: 0, A: 255}

	DrawROI(img, points, c)

	// Each edge should be drawn
	if p := pixelAt(img, 10, 10); p.R != 255 {
		t.Error("expected vertex (10,10) to be drawn")
	}
	if p := pixelAt(img, 50, 10); p.R != 255 {
		t.Error("expected vertex (50,10) to be drawn")
	}
	if p := pixelAt(img, 30, 50); p.R != 255 {
		t.Error("expected vertex (30,50) to be drawn")
	}
}

// TestDrawROI_LessThan3Points does nothing for < 3 points.
func TestDrawROI_LessThan3Points(t *testing.T) {
	img := newTestImage(50, 50)
	c := color.RGBA{R: 255, G: 0, B: 0, A: 255}

	DrawROI(img, []image.Point{{X: 0, Y: 0}, {X: 10, Y: 10}}, c)
	// Should not panic, should not draw anything
	if p := pixelAt(img, 5, 5); p.R != 0 {
		t.Error("expected no drawing for <3 points")
	}
}

// TestDrawText writes text and verifies pixels changed.
func TestDrawText(t *testing.T) {
	img := newTestImage(200, 50)
	c := color.RGBA{R: 255, G: 255, B: 255, A: 255}

	DrawText(img, "Hello", image.Pt(10, 20), c)

	// The text should have colored some pixels around (10,20)
	// basicfont.Face7x13 renders at 7x13 pixels
	pixelChanged := false
	for y := 10; y < 30; y++ {
		for x := 8; x < 60; x++ {
			if p := pixelAt(img, x, y); p.R != 0 || p.G != 0 || p.B != 0 {
				pixelChanged = true
				break
			}
		}
	}
	if !pixelChanged {
		t.Error("expected text to render some non-black pixels")
	}
}

// TestDrawFPS verifies FPS text is drawn.
func TestDrawFPS(t *testing.T) {
	img := newTestImage(200, 60)

	DrawFPS(img, 30.5)

	// Should draw "FPS: 30.5" near top-left
	pixelChanged := false
	for x := 0; x < 100; x++ {
		if p := pixelAt(img, x, 30); p.R != 0 || p.G != 0 {
			pixelChanged = true
			break
		}
	}
	if !pixelChanged {
		t.Error("expected FPS text to render non-black pixels at y=30")
	}
}

// TestDrawTimestamp verifies timestamp text is drawn at bottom-left.
func TestDrawTimestamp(t *testing.T) {
	img := newTestImage(300, 100)

	DrawTimestamp(img, "2026-07-17 12:00:00")

	// Should draw near bottom-left (10, bounds.Dy()-10 = 90)
	pixelChanged := false
	for x := 0; x < 150; x++ {
		if p := pixelAt(img, x, 90); p.R != 0 || p.G != 0 || p.B != 0 {
			pixelChanged = true
			break
		}
	}
	if !pixelChanged {
		t.Error("expected timestamp text to render non-black pixels at y=90")
	}
}

// TestDrawMask applies a semi-transparent mask over the image.
func TestDrawMask(t *testing.T) {
	img := newTestImage(50, 50)
	// Fill image with white background
	for y := 0; y < 50; y++ {
		for x := 0; x < 50; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255}) // all white
		}
	}

	// Create a mask with a 10x10 white square at (5,5)
	mask := image.NewGray(image.Rect(0, 0, 20, 20))
	for y := 5; y < 15; y++ {
		for x := 5; x < 15; x++ {
			mask.Pix[y*mask.Stride+x] = 255
		}
	}

	// Apply green mask at alpha=0.5
	maskColor := color.RGBA{R: 0, G: 255, B: 0, A: 255}
	DrawMask(img, mask, 0.5, maskColor)

	// At (10,10) which is within the mask area, original was white (255,255,255)
	// blended at 0.5: R = 255*0.5 + 0*0.5 = 127, G = 255*0.5 + 255*0.5 = 255
	p := pixelAt(img, 10, 10)
	if p.R != 127 || p.G != 255 {
		t.Errorf("expected (127,255,?) at (10,10), got %+v", p)
	}

	// At (40,40) which is outside mask, should still be white
	p = pixelAt(img, 40, 40)
	if p.R != 255 || p.G != 255 {
		t.Errorf("expected white at (40,40), got %+v", p)
	}
}

// TestDrawMask_NilMask does nothing.
func TestDrawMask_NilMask(t *testing.T) {
	img := newTestImage(10, 10)
	DrawMask(img, nil, 0.5, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	// Should not panic
}

// TestDrawTrackTrail draws a trail of points.
func TestDrawTrackTrail(t *testing.T) {
	img := newTestImage(100, 100)
	history := []image.Point{
		{X: 10, Y: 10},
		{X: 20, Y: 20},
		{X: 30, Y: 30},
	}
	c := color.RGBA{R: 255, G: 165, B: 0, A: 255}

	DrawTrackTrail(img, history, c)

	// The diagonal line segments should be drawn
	if p := pixelAt(img, 15, 15); p.R != 255 || p.G != 165 {
		t.Errorf("expected orange at (15,15), got %+v", p)
	}
	if p := pixelAt(img, 25, 25); p.R != 255 || p.G != 165 {
		t.Errorf("expected orange at (25,25), got %+v", p)
	}
}

// TestDrawTrackTrail_SinglePoint does nothing.
func TestDrawTrackTrail_SinglePoint(t *testing.T) {
	img := newTestImage(20, 20)
	DrawTrackTrail(img, []image.Point{{X: 5, Y: 5}}, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	// Should not panic
}
