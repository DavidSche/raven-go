package pipeline

import (
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
)

func TestNormalizedByteTrackerConfig_FillsInvalidValues(t *testing.T) {
	normalized := normalizedByteTrackerConfig(config.TrackerConfig{
		Type:        "bytetrack",
		FrameRate:   0,
		TrackBuffer: 0,
		TrackThresh: 0,
		HighThresh:  0,
		MatchThresh: 0,
	})

	if normalized.FrameRate != 30 {
		t.Errorf("FrameRate = %d, want 30", normalized.FrameRate)
	}
	if normalized.TrackBuffer != 30 {
		t.Errorf("TrackBuffer = %d, want 30", normalized.TrackBuffer)
	}
	if normalized.TrackThresh != 0.5 {
		t.Errorf("TrackThresh = %f, want 0.5", normalized.TrackThresh)
	}
	if normalized.HighThresh != 0.6 {
		t.Errorf("HighThresh = %f, want 0.6", normalized.HighThresh)
	}
	if normalized.MatchThresh != 0.8 {
		t.Errorf("MatchThresh = %f, want 0.8", normalized.MatchThresh)
	}
	if normalized.MinConsecutiveFrames != 3 {
		t.Errorf("MinConsecutiveFrames = %d, want 3", normalized.MinConsecutiveFrames)
	}
}

func TestNormalizedByteTrackerConfig_PreservesValidValues(t *testing.T) {
	normalized := normalizedByteTrackerConfig(config.TrackerConfig{
		Type:        "bytetrack",
		FrameRate:   25,
		TrackBuffer: 45,
		TrackThresh: 0.4,
		HighThresh:  0.7,
		MatchThresh: 0.9,
	})

	if normalized.FrameRate != 25 || normalized.TrackBuffer != 45 {
		t.Fatalf("tracker timing = %+v, want FrameRate=25 TrackBuffer=45", normalized)
	}
	if normalized.TrackThresh != 0.4 || normalized.HighThresh != 0.7 || normalized.MatchThresh != 0.9 {
		t.Fatalf("tracker thresholds = %+v, want 0.4/0.7/0.9", normalized)
	}
}

func TestNewChannelPipeline_AppliesPipelineRuntimeConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Pipeline.OverlayMaxAgeMs = 1234
	cfg.Pipeline.PanicBreakerThreshold = 2
	resolved := config.ResolveChannelProfile(&cfg.Channel, &cfg.Outputs, cfg.Pipeline, nil)

	pipeline := NewChannelPipeline("channel-runtime", cfg, resolved)
	if got := pipeline.getOverlayMaxAge(); got != 1234*time.Millisecond {
		t.Fatalf("overlay max age = %v, want %v", got, 1234*time.Millisecond)
	}
	if pipeline.IsDisabled() {
		t.Fatal("pipeline disabled before panic threshold")
	}
	pipeline.recordPanic("stage", 1)
	if pipeline.IsDisabled() {
		t.Fatal("pipeline disabled before configured panic threshold")
	}
	pipeline.recordPanic("stage", 2)
	if !pipeline.IsDisabled() {
		t.Fatal("pipeline not disabled at configured panic threshold")
	}
}

func TestNewChannelPipeline_UsesSafeRuntimeDefaults(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Pipeline.OverlayMaxAgeMs = 0
	cfg.Pipeline.PanicBreakerThreshold = 0
	resolved := config.ResolveChannelProfile(&cfg.Channel, &cfg.Outputs, cfg.Pipeline, nil)

	pipeline := NewChannelPipeline("channel-default", cfg, resolved)
	if got := pipeline.getOverlayMaxAge(); got != defaultOverlayMaxAge {
		t.Fatalf("overlay max age = %v, want %v", got, defaultOverlayMaxAge)
	}
	for i := 0; i < int(defaultPanicBreakerThreshold)-1; i++ {
		pipeline.recordPanic("stage", i)
		if pipeline.IsDisabled() {
			t.Fatalf("pipeline disabled after %d panics, threshold = %d", i+1, defaultPanicBreakerThreshold)
		}
	}
	pipeline.recordPanic("stage", int(defaultPanicBreakerThreshold))
	if !pipeline.IsDisabled() {
		t.Fatalf("pipeline not disabled after %d panics", defaultPanicBreakerThreshold)
	}
}
