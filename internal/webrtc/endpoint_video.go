package webrtc

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/types"
)

// frameSender 是视频帧发送主循环，从 FrameChannel 或 DisplayBuffer 读取帧，
// 编码后发送到 WebRTC 对等端。支持 DisplayBuffer 同步帧和普通帧两种模式。
func (pc *PeerConnection) frameSender() {
	defer pc.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			pc.log.Errorw("frameSender panic", "error", r)
		}
	}()

	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	var lastFrameID int64 = -1

	var displayOutput <-chan *SyncedFrame
	var displayBuf *FrameDisplayBuffer
	if pc.endpoint != nil {
		if buf := pc.endpoint.GetDisplayBuffer(pc.ChannelID); buf != nil {
			displayBuf = buf
			displayOutput = buf.Subscribe()
		}
	}

	if displayBuf != nil {
		defer displayBuf.Unsubscribe(displayOutput)
	}

	// 等待媒体连接就绪（通过 OnConnectionStateChange 信号唤醒，避免 busy-wait）
	select {
	case <-pc.ctx.Done():
		return
	case <-pc.mediaReadyCh:
		// 媒体连接已就绪
	}

	if displayBuf != nil {
		if latest := displayBuf.GetLatestOutput(); latest != nil && latest.Image != nil {
			videoFrame := &VideoFrame{
				Image:  latest.Image,
				Width:  latest.Image.Bounds().Dx(),
				Height: latest.Image.Bounds().Dy(),
			}
			pc.markFirstVideoInput()
			pc.lastFrameReceivedAt = time.Now()
			pc.encoderTimeoutCount = 0
			pc.encodeFrame(videoFrame)
			lastFrameID = latest.FrameID
			if latest.Metadata != nil {
				pc.sendSyncedMetadata(latest.Metadata)
			}
		}
	} else if pc.endpoint != nil {
		if cachedFrame := pc.endpoint.GetChannelFrame(pc.ChannelID); cachedFrame != nil && cachedFrame.Image != nil {
			frame := &VideoFrame{
				Image:  cachedFrame.Image,
				Width:  cachedFrame.Image.Bounds().Dx(),
				Height: cachedFrame.Image.Bounds().Dy(),
			}
			pc.markFirstVideoInput()
			pc.encodeFrame(frame)
			lastFrameID = cachedFrame.FrameID
		}
	}

	for {
		select {
		case <-pc.ctx.Done():
			return
		case frame, ok := <-pc.FrameChannel:
			if !ok {
				return
			}
			if frame != nil && frame.Image != nil && pc.isMediaReady() {
				pc.markFirstVideoInput()
				pc.lastFrameReceivedAt = time.Now()
				pc.encoderTimeoutCount = 0
				pc.encodeFrame(frame)
			}
		case synced, ok := <-displayOutput:
			if !ok {
				displayOutput = nil
				continue
			}
			if synced.Image == nil {
				continue
			}
			if synced.FrameID <= lastFrameID {
				continue
			}
			lastFrameID = synced.FrameID

			videoFrame := &VideoFrame{
				Image:  synced.Image,
				Width:  synced.Image.Bounds().Dx(),
				Height: synced.Image.Bounds().Dy(),
			}
			if pc.isMediaReady() {
				pc.markFirstVideoInput()
				pc.lastFrameReceivedAt = time.Now()
				pc.encoderTimeoutCount = 0
				pc.encodeFrame(videoFrame)
			}

			if synced.Metadata != nil {
				pc.sendSyncedMetadata(synced.Metadata)
			}
		case <-ticker.C:
			if displayBuf != nil {
				latest := displayBuf.GetLatestOutput()
				if latest != nil && latest.FrameID > lastFrameID && latest.Image != nil {
					lastFrameID = latest.FrameID
					videoFrame := &VideoFrame{
						Image:  latest.Image,
						Width:  latest.Image.Bounds().Dx(),
						Height: latest.Image.Bounds().Dy(),
					}
					if pc.isMediaReady() {
						pc.markFirstVideoInput()
						pc.lastFrameReceivedAt = time.Now()
						pc.encoderTimeoutCount = 0
						pc.encodeFrame(videoFrame)
					}
					if latest.Metadata != nil {
						pc.sendSyncedMetadata(latest.Metadata)
					}
				}
				continue
			}

			if pc.endpoint == nil {
				continue
			}
			cachedFrame := pc.endpoint.GetChannelFrame(pc.ChannelID)
			if cachedFrame == nil || cachedFrame.Image == nil {
				continue
			}
			if cachedFrame.FrameID <= lastFrameID {
				continue
			}
			lastFrameID = cachedFrame.FrameID

			frame := &VideoFrame{
				Image:  cachedFrame.Image,
				Width:  cachedFrame.Image.Bounds().Dx(),
				Height: cachedFrame.Image.Bounds().Dy(),
			}
			if pc.isMediaReady() {
				pc.markFirstVideoInput()
				pc.lastFrameReceivedAt = time.Now()
				pc.encoderTimeoutCount = 0
				pc.encodeFrame(frame)
			}
		}
	}
}

// sendSyncedMetadata 通过 DataChannel 发送同步元数据。
func (pc *PeerConnection) sendSyncedMetadata(result *types.InferenceResult) {
	pc.mu.Lock()
	dataChannel := pc.DataChannel
	isOpen := dataChannel != nil && dataChannel.ReadyState() == webrtc.DataChannelStateOpen
	pc.mu.Unlock()

	if !isOpen {
		return
	}

	metadata := pc.buildFrameMetadata(result)
	data, err := json.Marshal(metadata)
	if err != nil {
		return
	}

	_ = dataChannel.SendText(string(data))
}

// encodeFrame 编码一帧视频，处理编码器生命周期和退避逻辑。
func (pc *PeerConnection) encodeFrame(frame *VideoFrame) {
	if pc.encoder == nil {
		return
	}

	bounds := frame.Image.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	needsRestart := false
	if pc.encoder.IsRunning() {
		if pc.frameWidth != width || pc.frameHeight != height {
			pc.log.Infow("resolution changed, restarting encoder",
				"oldResolution", fmt.Sprintf("%dx%d", pc.frameWidth, pc.frameHeight),
				"newResolution", fmt.Sprintf("%dx%d", width, height),
			)
			if err := pc.encoder.Stop(); err != nil {
				pc.log.Warnw("failed to stop encoder", "error", err)
			}
			needsRestart = true
		} else if pc.consecutiveErrors >= pc.encoderRestartConsecutiveErrors {
			pc.log.Warnw("encoder has consecutive errors, forcing restart",
				"consecutiveErrors", pc.consecutiveErrors,
			)
			if err := pc.encoder.Stop(); err != nil {
				pc.log.Warnw("failed to stop encoder", "error", err)
			}
			needsRestart = true
		}
	} else {
		needsRestart = true
	}

	if needsRestart {
		if pc.encoderTimeoutCount >= pc.encoderSuspendTimeoutCount {
			pc.log.Debugw("encoder suspended due to consecutive timeouts, waiting for upstream recovery",
				"timeoutCount", pc.encoderTimeoutCount,
			)
			if pc.endpoint != nil && pc.endpoint.notifier != nil {
				pc.endpoint.notifier.EncoderSuspended(pc.ChannelID, fmt.Sprintf("编码器因连续超时挂起 (超时次数: %d)", pc.encoderTimeoutCount), map[string]any{"timeoutCount": pc.encoderTimeoutCount, "channelID": pc.ChannelID})
			}
			return
		}
		if pc.encoderTimeoutCount >= pc.encoderRestartConsecutiveErrors {
			backoff := time.Duration(pc.encoderTimeoutCount) * pc.encoderBackoffBase
			if !pc.lastEncodeError.IsZero() && time.Since(pc.lastEncodeError) < backoff {
				return
			}
			pc.log.Warnw("encoder restarting after consecutive timeouts, using backoff",
				"timeoutCount", pc.encoderTimeoutCount,
				"backoff", backoff,
			)
		} else if !pc.lastEncodeError.IsZero() && time.Since(pc.lastEncodeError) < pc.encoderRetryMinInterval {
			return
		}
		pc.encoder.SetResolution(width, height)
		if err := pc.encoder.Start(); err != nil {
			pc.log.Warnw("failed to start encoder", "error", err)
			pc.lastEncodeError = time.Now()
			if pc.endpoint != nil && pc.endpoint.notifier != nil {
				pc.endpoint.notifier.EncoderRestart(pc.ChannelID, fmt.Sprintf("编码器启动失败: %v", err), map[string]any{"error": err.Error(), "channelID": pc.ChannelID})
			}
			return
		}
		pc.frameWidth = width
		pc.frameHeight = height
		pc.consecutiveErrors = 0
		pc.log.Infow("encoder started", "resolution", fmt.Sprintf("%dx%d", width, height))
	}

	rgbData := ffmpeg.ImageToRGB(frame.Image)
	startedAt := time.Now()
	if _, err := pc.encoder.EncodeFrame(rgbData); err != nil {
		pc.consecutiveErrors++
		pc.lastEncodeError = time.Now()
		if pc.consecutiveErrors >= pc.encoderRestartConsecutiveErrors {
			pc.log.Warnw("encoder pipe broken, stopping for restart",
				"consecutiveErrors", pc.consecutiveErrors,
				"error", err,
			)
			if err := pc.encoder.Stop(); err != nil {
				pc.log.Warnw("failed to stop encoder", "error", err)
			}
			if pc.endpoint != nil && pc.endpoint.notifier != nil {
				pc.endpoint.notifier.EncoderRestart(pc.ChannelID, fmt.Sprintf("编码器管道断裂，连续错误 %d 次", pc.consecutiveErrors), map[string]any{"consecutiveErrors": pc.consecutiveErrors, "error": err.Error(), "channelID": pc.ChannelID})
			}
		} else {
			pc.log.Warnw("failed to encode frame", "error", err, "consecutiveErrors", pc.consecutiveErrors)
		}
		return
	}
	pc.consecutiveErrors = 0
	pc.recordEncodeTiming(time.Since(startedAt))
}

// encodedFrameReader 读取编码后的帧并写入 WebRTC track。
func (pc *PeerConnection) encodedFrameReader() {
	defer pc.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			pc.log.Errorw("encodedFrameReader panic", "error", r)
		}
	}()

	// 用于等待编码器就绪的定时器，避免 tight busy-wait
	readyCheck := time.NewTicker(10 * time.Millisecond)
	defer readyCheck.Stop()

	for {
		select {
		case <-pc.ctx.Done():
			return
		default:
		}

		if !pc.isMediaReady() || pc.encoder == nil || !pc.encoder.IsRunning() {
			// 等待就绪，同时响应 ctx 取消
			select {
			case <-pc.ctx.Done():
				return
			case <-readyCheck.C:
			}
			continue
		}

		readStartedAt := time.Now()
		encodedData, err := pc.encoder.ReadEncoded()
		readElapsed := time.Since(readStartedAt)
		if err != nil {
			if pc.encoder.IsRunning() {
				pc.log.Debugw("failed to read encoded frame, stopping encoder for restart", "error", err)
				if err := pc.encoder.Stop(); err != nil {
					pc.log.Warnw("failed to stop encoder", "error", err)
				}
			}
			pc.encoderTimeoutCount++
			pc.lastEncodeError = time.Now()
			if pc.encoderTimeoutCount%5 == 0 {
				pc.log.Warnw("encoder consecutive timeout count",
					"timeoutCount", pc.encoderTimeoutCount,
				)
			}
			// 退避等待 + 可取消：等待 50ms 或 ctx 取消
			select {
			case <-pc.ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
			continue
		}

		if len(encodedData) == 0 {
			continue
		}

		pc.encoderTimeoutCount = 0

		sample := media.Sample{
			Data:     encodedData,
			Duration: time.Since(pc.LastFrameTime),
		}
		pc.LastFrameTime = time.Now()

		writeStartedAt := time.Now()
		if err := pc.VideoTrack.WriteSample(sample); err != nil {
			pc.log.Warnw("failed to write sample", "error", err)
		}
		pc.recordEncodedReadTiming(readElapsed, time.Since(writeStartedAt))
	}
}
