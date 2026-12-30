package channel

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
)

func TestCopyDecoderFrameOwnsPixels(t *testing.T) {
	source := &ffmpeg.RGBImage{
		Pix:    []byte{1, 2, 3, 4, 5, 6},
		Stride: 6,
		Rect:   image.Rect(0, 0, 2, 1),
	}

	ownedImage, ownedData := copyDecoderFrame(source)
	if ownedImage == nil || len(ownedData) != len(source.Pix) {
		t.Fatalf("copyDecoderFrame returned image=%T data=%d", ownedImage, len(ownedData))
	}
	if &ownedData[0] == &source.Pix[0] {
		t.Fatal("copyDecoderFrame reused the decoder buffer")
	}

	source.Pix[0] = 99
	if ownedData[0] != 1 {
		t.Fatalf("owned pixels changed after decoder buffer mutation: got %d, want 1", ownedData[0])
	}
}

func TestSetFrameCaptureResolution(t *testing.T) {
	r := &VideoReader{captureWidth: 1024, captureHeight: 768}
	frame := &Frame{Width: 256, Height: 256}
	r.setFrameCaptureResolution(frame)
	if frame.CaptureWidth != 1024 || frame.CaptureHeight != 768 {
		t.Fatalf("capture resolution = %dx%d, want 1024x768", frame.CaptureWidth, frame.CaptureHeight)
	}
}

func TestNewVideoReaderWithConfigCaptureResolutionFallback(t *testing.T) {
	r, err := NewVideoReaderWithConfig("capture-fallback", "rtsp://test/stream", make(chan *Frame, 1), &VideoReaderConfig{
		Width:         256,
		Height:        256,
		CaptureWidth:  1024,
		CaptureHeight: 768,
	})
	if err != nil {
		t.Fatalf("NewVideoReaderWithConfig() error = %v", err)
	}
	if r.captureWidth != 1024 || r.captureHeight != 768 {
		t.Fatalf("configured capture resolution = %dx%d, want 1024x768", r.captureWidth, r.captureHeight)
	}

	r, err = NewVideoReaderWithConfig("capture-default", "rtsp://test/stream", make(chan *Frame, 1), &VideoReaderConfig{
		Width:  640,
		Height: 480,
	})
	if err != nil {
		t.Fatalf("NewVideoReaderWithConfig() error = %v", err)
	}
	if r.captureWidth != 640 || r.captureHeight != 480 {
		t.Fatalf("default capture resolution = %dx%d, want 640x480", r.captureWidth, r.captureHeight)
	}
	if r.probeSize != 32768 {
		t.Fatalf("default probe size = %d, want 32768", r.probeSize)
	}
}
