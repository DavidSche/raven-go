package simulation

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
)

// VideoFrameResult 单帧预测结果
type VideoFrameResult struct {
	FrameIndex  int            `json:"frame_index"`
	TimestampMs int64          `json:"timestamp_ms"`
	Result      *PredictResult `json:"result"`
}

// PredictVideoResult 视频预测完整结果
type PredictVideoResult struct {
	Frames      []VideoFrameResult `json:"frames"`
	TotalFrames int                `json:"total_frames"`
	VideoWidth  int                `json:"video_width"`
	VideoHeight int                `json:"video_height"`
	DurationMs  int64              `json:"duration_ms"`
}

// videoTempDir 视频处理临时文件目录
var videoTempDir = "data/tmp/video"

// ensureVideoTempDir 确保临时目录存在
func ensureVideoTempDir() error {
	absDir, _ := filepath.Abs(videoTempDir)
	return os.MkdirAll(absDir, 0755)
}

// CleanupVideoTemp 清理视频处理临时文件
func (s *Service) CleanupVideoTemp() (int, error) {
	absDir, _ := filepath.Abs(videoTempDir)
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to read temp dir: %w", err)
	}

	count := 0
	for _, entry := range entries {
		path := filepath.Join(absDir, entry.Name())
		if err := os.Remove(path); err == nil {
			count++
		} else {
			s.log.Warnw("failed to remove temp file", "path", path, "error", err)
		}
	}
	s.log.Infow("video temp cleanup complete", "removed", count)
	return count, nil
}

// PredictVideo 处理视频文件，提取帧并进行推理。
//
// ctx: 上层取消信号，循环中检查 ctx.Done() 提前退出
// videoData: 视频文件原始字节
// modelKey: 模型 key
// override: 配置覆盖
// frameIntervalSec: 帧采样间隔（秒），默认为 2
func (s *Service) PredictVideo(ctx context.Context, videoData []byte, modelKey string, override SimulationConfig, frameIntervalSec float64) (*PredictVideoResult, error) {
	if frameIntervalSec <= 0 {
		frameIntervalSec = 2
	}

	// 确保临时目录存在
	if err := ensureVideoTempDir(); err != nil {
		return nil, fmt.Errorf("failed to create temp dir: %w", err)
	}

	// 将视频写入临时文件
	tmpFile, err := os.CreateTemp(videoTempDir, "raven-video-*.mp4")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(videoData); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("failed to write temp file: %w", err)
	}
	tmpFile.Close()

	// 创建解码器
	decoderCfg := ffmpeg.DefaultDecoderConfig()
	decoderCfg.LoopLocalFile = false

	// FFmpeg 解码器要求 file:/// URL 协议前缀
	sourceURL := "file:///" + filepath.ToSlash(tmpPath)
	if !filepath.IsAbs(tmpPath) {
		absPath, _ := filepath.Abs(tmpPath)
		sourceURL = "file:///" + filepath.ToSlash(absPath)
	}
	decoder := ffmpeg.NewDecoder(sourceURL, decoderCfg)
	if err := decoder.Start(); err != nil {
		return nil, fmt.Errorf("failed to start ffmpeg decoder: %w", err)
	}
	defer func() { _ = decoder.Stop() }()

	width, height := decoder.GetDimensions()
	fps := decoder.GetFPS()

	frameInterval := int(frameIntervalSec * fps)
	if frameInterval < 1 {
		frameInterval = 1
	}

	var results []VideoFrameResult
	frameIndex := 0
	nextCaptureFrame := 0

	for {
		select {
		case <-ctx.Done():
			s.log.Infow("video prediction cancelled", "frame", frameIndex)
			goto done
		default:
		}

		_, img, err := decoder.ReadFrame()
		if err != nil {
			if err != io.EOF {
				s.log.Warnw("video decode error", "frame", frameIndex, "error", err)
			}
			break
		}

		if frameIndex >= nextCaptureFrame {
			result, err := s.Predict(img, modelKey, override)
			if err != nil {
				s.log.Warnw("video frame predict failed",
					"frame", frameIndex,
					"error", err,
				)
			} else {
				timestampMs := int64(float64(frameIndex) / fps * 1000)
				results = append(results, VideoFrameResult{
					FrameIndex:  frameIndex,
					TimestampMs: timestampMs,
					Result:      result,
				})
			}
			nextCaptureFrame = frameIndex + frameInterval
		}
		frameIndex++
	}

done:
	durationMs := int64(0)
	if frameIndex > 0 {
		durationMs = int64(float64(frameIndex) / fps * 1000)
	}

	s.log.Infow("video prediction complete",
		"totalFrames", frameIndex,
		"resultsCount", len(results),
		"fps", fps,
		"durationMs", durationMs,
	)

	return &PredictVideoResult{
		Frames:      results,
		TotalFrames: len(results),
		VideoWidth:  width,
		VideoHeight: height,
		DurationMs:  durationMs,
	}, nil
}

// PipelineVideoFrameResult 单帧 pipeline 结果
type PipelineVideoFrameResult struct {
	FrameIndex  int                       `json:"frame_index"`
	TimestampMs int64                     `json:"timestamp_ms"`
	Result      *SimulationPipelineResult `json:"result"`
}

// PipelinePredictVideoResult 视频 pipeline 仿真的完整结果
type PipelinePredictVideoResult struct {
	Frames      []PipelineVideoFrameResult `json:"frames"`
	TotalFrames int                        `json:"total_frames"`
	VideoWidth  int                        `json:"video_width"`
	VideoHeight int                        `json:"video_height"`
	DurationMs  int64                      `json:"duration_ms"`
}

// PipelinePredictVideo 处理视频文件，提取帧并执行 pipeline 仿真推理。
//
// 与 PredictVideo 的区别：
//   - 使用 PipelineExecutor.ExecuteMulti 保持 Tracker 和 RuleEngine 跨帧状态
//   - 先收集采样帧，再一次性 ExecuteMulti（确保连续 TrackID）
func (s *Service) PipelinePredictVideo(ctx context.Context, videoData []byte, cfg SimulationPipelineConfig, frameIntervalSec float64) (*PipelinePredictVideoResult, error) {
	if frameIntervalSec <= 0 {
		frameIntervalSec = 2
	}

	if err := ensureVideoTempDir(); err != nil {
		return nil, fmt.Errorf("failed to create temp dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(videoTempDir, "raven-video-*.mp4")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(videoData); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("failed to write temp file: %w", err)
	}
	tmpFile.Close()

	decoderCfg := ffmpeg.DefaultDecoderConfig()
	decoderCfg.LoopLocalFile = false

	sourceURL := "file:///" + filepath.ToSlash(tmpPath)
	if !filepath.IsAbs(tmpPath) {
		absPath, _ := filepath.Abs(tmpPath)
		sourceURL = "file:///" + filepath.ToSlash(absPath)
	}
	decoder := ffmpeg.NewDecoder(sourceURL, decoderCfg)
	if err := decoder.Start(); err != nil {
		return nil, fmt.Errorf("failed to start ffmpeg decoder: %w", err)
	}
	defer func() { _ = decoder.Stop() }()

	width, height := decoder.GetDimensions()
	fps := decoder.GetFPS()

	frameInterval := int(frameIntervalSec * fps)
	if frameInterval < 1 {
		frameInterval = 1
	}

	// 收集采样帧
	var frameInputs []FrameInput
	var frameMetas []struct {
		frameIndex  int
		timestampMs int64
	}
	frameIndex := 0
	nextCaptureFrame := 0

	for {
		select {
		case <-ctx.Done():
			goto collectDone
		default:
		}

		_, img, err := decoder.ReadFrame()
		if err != nil {
			if err != io.EOF {
				s.log.Warnw("video decode error", "frame", frameIndex, "error", err)
			}
			break
		}

		if frameIndex >= nextCaptureFrame {
			frameInputs = append(frameInputs, FrameInput{Image: img, Width: width, Height: height})
			frameMetas = append(frameMetas, struct {
				frameIndex  int
				timestampMs int64
			}{
				frameIndex:  frameIndex,
				timestampMs: int64(float64(frameIndex) / fps * 1000),
			})
			nextCaptureFrame = frameIndex + frameInterval

			// 限制最大帧数防止内存溢出
			if len(frameInputs) >= 300 {
				break
			}
		}
		frameIndex++
	}

collectDone:
	if len(frameInputs) == 0 {
		return &PipelinePredictVideoResult{
			VideoWidth:  width,
			VideoHeight: height,
		}, nil
	}

	// 一次性执行多帧 pipeline（保持 Tracker/RuleEngine 跨帧状态）
	multiResult, err := s.pipelineExec.ExecuteMulti(ctx, frameInputs, cfg)
	if err != nil {
		return nil, fmt.Errorf("pipeline execute multi failed: %w", err)
	}

	// 转换结果
	pipelineFrames := make([]PipelineVideoFrameResult, len(multiResult.Results))
	for i, r := range multiResult.Results {
		pipelineFrames[i] = PipelineVideoFrameResult{
			FrameIndex:  frameMetas[i].frameIndex,
			TimestampMs: frameMetas[i].timestampMs,
			Result:      r,
		}
	}

	durationMs := int64(0)
	if frameIndex > 0 {
		durationMs = int64(float64(frameIndex) / fps * 1000)
	}

	s.log.Infow("pipeline video prediction complete",
		"totalFrames", frameIndex,
		"resultsCount", len(pipelineFrames),
		"fps", fps,
		"durationMs", durationMs,
	)

	return &PipelinePredictVideoResult{
		Frames:      pipelineFrames,
		TotalFrames: len(pipelineFrames),
		VideoWidth:  width,
		VideoHeight: height,
		DurationMs:  durationMs,
	}, nil
}
