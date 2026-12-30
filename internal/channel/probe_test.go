package channel

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
)

// sharedTestVideoPath is populated once by TestMain.
// All local-file ProbeStream tests share the same generated video to avoid
// spawning ffmpeg four times. Cleanup is handled by TestMain.
var (
	sharedTestVideoPath string
	probeTestTempDir    string
)

// TestMain handles one-time setup and teardown for ProbeStream integration tests.
// If ffmpeg is unavailable, no test video is generated; each test skips individually.
func TestMain(m *testing.M) {
	if ffmpeg.CheckFFmpegAvailable() {
		dir, err := os.MkdirTemp("", "raven-probe-*")
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to create temp dir for test video: %v\n", err)
			os.Exit(1)
		}
		probeTestTempDir = dir

		// Generate the shared test video once
		outPath := filepath.Join(dir, "test_probe.mp4")
		if err := generateTestVideoFile(outPath); err != nil {
			fmt.Fprintf(os.Stderr, "failed to generate test video: %v\n", err)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		sharedTestVideoPath = outPath
	}

	code := m.Run()

	// Clean up shared resources
	if probeTestTempDir != "" {
		os.RemoveAll(probeTestTempDir)
	}
	os.Exit(code)
}

// skipIfNoFFmpeg skips the test if ffmpeg binary is not available in PATH.
func skipIfNoFFmpeg(t *testing.T) {
	t.Helper()
	if !ffmpeg.CheckFFmpegAvailable() {
		t.Skip("ffmpeg binary not available in PATH, skipping ProbeStream integration test")
	}
}

// ensureTestVideo returns the path to the shared test video.
// The video is generated once by TestMain; this function guarantees a non-empty path.
func ensureTestVideo(t *testing.T) string {
	t.Helper()
	if sharedTestVideoPath == "" {
		t.Fatal("ensureTestVideo called but test video was not generated (ffmpeg unavailable?)")
	}
	return sharedTestVideoPath
}

// generateTestVideoFile creates a short synthetic test video at outPath.
func generateTestVideoFile(outPath string) error {
	// Generate a 5-second test video using ffmpeg's built-in testsrc2 source.
	// MPEG4 in MP4 container is the most reliable format for decode-roundtrip
	// — H.264 may fail to decode with the decoder's default -analyzeduration value.
	cmd := exec.Command("ffmpeg",
		"-f", "lavfi",
		"-i", "testsrc2=duration=5:size=640x480:rate=10",
		"-c:v", "mpeg4",
		"-q:v", "2",
		"-y",
		outPath,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v\noutput: %s", err, string(output))
	}

	// Verify the file was created and has non-zero size
	info, err := os.Stat(outPath)
	if err != nil {
		return fmt.Errorf("stat: %w", err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("generated test video is empty")
	}
	return nil
}

// ---------------------------------------------------------------------------
// ProbeStream — integration tests
// ---------------------------------------------------------------------------

func TestProbeStream_WithLocalFile(t *testing.T) {
	skipIfNoFFmpeg(t)
	videoPath := ensureTestVideo(t)

	result := ProbeStream(videoPath, 15*time.Second, "tcp", 32768, 0, 0)

	if !result.Online {
		t.Errorf("ProbeStream returned Online=false for local file, error=%q", result.Error)
	}
	if result.Width != 640 {
		t.Errorf("Width = %d, want 640", result.Width)
	}
	if result.Height != 480 {
		t.Errorf("Height = %d, want 480", result.Height)
	}
	if result.Error != "" {
		t.Errorf("unexpected error: %s", result.Error)
	}
	if result.LatencyMs <= 0 {
		t.Errorf("LatencyMs = %d, want > 0", result.LatencyMs)
	}
	if result.Frame == nil {
		t.Error("Frame is nil, expected a decoded frame")
	}
}

func TestProbeStream_WithLocalFile_CustomTimeout(t *testing.T) {
	skipIfNoFFmpeg(t)
	videoPath := ensureTestVideo(t)

	// Very short timeout — should still work for a local file
	result := ProbeStream(videoPath, 5*time.Second, "tcp", 32768, 0, 0)

	if !result.Online {
		t.Errorf("ProbeStream with 5s timeout returned Online=false, error=%q", result.Error)
	}
	if result.Width != 640 || result.Height != 480 {
		t.Errorf("resolution = %dx%d, want 640x480", result.Width, result.Height)
	}
}

func TestProbeStream_WithLocalFile_ZeroTimeout(t *testing.T) {
	skipIfNoFFmpeg(t)
	videoPath := ensureTestVideo(t)

	// timeout <= 0 should fall back to 10s default
	result := ProbeStream(videoPath, 0, "tcp", 32768, 0, 0)

	if !result.Online {
		t.Errorf("ProbeStream with zero timeout returned Online=false, error=%q", result.Error)
	}
	if result.LatencyMs <= 0 {
		t.Errorf("LatencyMs = %d, want > 0", result.LatencyMs)
	}
}

func TestProbeStream_WithLocalFile_CustomProbeAndAnalyze(t *testing.T) {
	skipIfNoFFmpeg(t)
	videoPath := ensureTestVideo(t)

	// Local file path: ProbeStream overrides analyzeDuration to 5,000,000 and probeSize to 32,768
	// when they are ≤ 0 and source is a local file. Here we explicitly pass non-zero values.
	result := ProbeStream(videoPath, 10*time.Second, "tcp", 50000, 5000000, 0)

	if !result.Online {
		t.Errorf("ProbeStream with custom probe params returned Online=false, error=%q", result.Error)
	}
	if result.Width != 640 || result.Height != 480 {
		t.Errorf("resolution = %dx%d, want 640x480", result.Width, result.Height)
	}
}

func TestProbeStream_NonExistentPath(t *testing.T) {
	skipIfNoFFmpeg(t)

	// Pointing to a non-existent local file. ffmpeg will start but fail to open the file.
	result := ProbeStream("/nonexistent/path/video.mp4", 5*time.Second, "tcp", 32768, 0, 0)

	if result.Online {
		t.Error("ProbeStream for non-existent file returned Online=true")
	}
	if result.Error == "" {
		t.Error("expected non-empty error for non-existent file")
	}
	if result.Frame != nil {
		t.Error("Frame should be nil for failed probe")
	}
}

func TestProbeStream_TimeoutExceeded(t *testing.T) {
	skipIfNoFFmpeg(t)

	// Use an unreachable RTSP address (RFC 5737 TEST-NET-1, reserved for documentation)
	// to trigger timeout. ffmpeg will attempt to connect and eventually time out.
	result := ProbeStream("rtsp://192.0.2.1:554/stream", 2*time.Second, "tcp", 32768, 0, 0)

	if result.Online {
		t.Error("ProbeStream for unreachable RTSP returned Online=true")
	}
	if result.Error == "" {
		t.Error("expected non-empty error for unreachable RTSP source")
	}
	if result.Frame != nil {
		t.Error("Frame should be nil for failed probe")
	}
}
