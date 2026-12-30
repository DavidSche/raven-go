package pipeline

import (
	"github.com/DavidSche/raven-go/internal/config"
	pkgtracker "github.com/DavidSche/raven-go/pkg/tracker"
)

func normalizedByteTrackerConfig(tracker config.TrackerConfig) pkgtracker.Config {
	normalized := pkgtracker.DefaultConfig()
	normalized.Algorithm = "bytetrack"
	normalized.MinConsecutiveFrames = 3

	if tracker.FrameRate > 0 {
		normalized.FrameRate = tracker.FrameRate
	}
	if tracker.TrackBuffer > 0 {
		normalized.TrackBuffer = tracker.TrackBuffer
	}
	if tracker.TrackThresh > 0 {
		normalized.TrackThresh = tracker.TrackThresh
	}
	if tracker.HighThresh > 0 {
		normalized.HighThresh = tracker.HighThresh
	}
	if tracker.MatchThresh > 0 {
		normalized.MatchThresh = tracker.MatchThresh
	}
	return normalized
}
