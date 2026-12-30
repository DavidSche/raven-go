package channel

import (
	"context"
	"fmt"
	"image"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type ProbeResult struct {
	Online    bool        `json:"online"`
	Width     int         `json:"width,omitempty"`
	Height    int         `json:"height,omitempty"`
	Frame     image.Image `json:"-"`
	Error     string      `json:"error,omitempty"`
	LatencyMs int64       `json:"latency_ms,omitempty"`
}

func ProbeStream(source string, timeout time.Duration, rtspTransport string, probeSize int, analyzeDuration int, maxDelay int) *ProbeResult {
	log := logger.With(
		zap.String("component", "stream_prober"),
		zap.String("source", utils.SanitizeURL(source)),
	)

	result := &ProbeResult{}

	if !ffmpeg.CheckFFmpegAvailable() {
		result.Error = "ffmpeg not available"
		return result
	}

	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	effectiveAnalyzeDuration := analyzeDuration
	effectiveProbeSize := probeSize
	if ffmpeg.IsLocalFile(source) {
		if effectiveAnalyzeDuration <= 0 {
			effectiveAnalyzeDuration = 5000000
		}
		if effectiveProbeSize <= 0 {
			effectiveProbeSize = 32768
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cfg := &ffmpeg.DecoderConfig{
		Width:           640,
		Height:          480,
		FPS:             5,
		RTSPTransport:   rtspTransport,
		ProbeSize:       effectiveProbeSize,
		AnalyzeDuration: effectiveAnalyzeDuration,
		MaxDelay:        maxDelay,
	}

	decoder := ffmpeg.NewDecoder(source, cfg)
	if err := decoder.Start(); err != nil {
		log.Warnw("probe: decoder start failed", "error", err)
		result.Error = fmt.Sprintf("failed to connect: %v", err)
		return result
	}
	defer func() { _ = decoder.Stop() }()

	type frameResult struct {
		data []byte
		img  image.Image
		err  error
	}
	ch := make(chan frameResult, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("panic recovered in goroutine", "error", r)
			}
		}()
		data, img, err := decoder.ReadFrame()
		ch <- frameResult{data: data, img: img, err: err}
	}()

	startedAt := time.Now()
	select {
	case res := <-ch:
		if res.err != nil {
			stderr := decoder.GetStderr()
			log.Warnw("probe: read frame failed", "error", res.err, "ffmpegStderr", stderr)
			result.Error = fmt.Sprintf("failed to read frame: %v", res.err)
			return result
		}
		result.Online = true
		result.Frame = res.img
		result.Width, result.Height = decoder.GetDimensions()
		result.LatencyMs = time.Since(startedAt).Milliseconds()
		log.Infow("probe: stream online", "resolution", fmt.Sprintf("%dx%d", result.Width, result.Height), "latencyMs", result.LatencyMs)
		return result
	case <-ctx.Done():
		log.Warnw("probe: timed out")
		result.Error = "connection timed out"
		return result
	}
}
