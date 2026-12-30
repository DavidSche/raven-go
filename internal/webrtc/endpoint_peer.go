package webrtc

import (
	"context"
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/ffmpeg"
	"github.com/DavidSche/raven-go/pkg/types"
)

// PeerConnection 定义单个 WebRTC 对等连接的生命周期和状态。
// 包含视频编码器、数据通道和帧通道的管理。
type PeerConnection struct {
	ID                  string
	ChannelID           string
	Connection          *webrtc.PeerConnection
	VideoTrack          *webrtc.TrackLocalStaticSample
	DataChannel         *webrtc.DataChannel
	FrameChannel        chan *VideoFrame
	MetadataQueue       chan *types.InferenceResult
	LastFrameTime       time.Time
	running             bool
	mu                  sync.Mutex
	ctx                 context.Context
	cancel              context.CancelFunc
	wg                  sync.WaitGroup
	encoder             *ffmpeg.Encoder
	frameWidth          int
	frameHeight         int
	eventHandler        func(*InteractionEvent)
	endpoint            *Endpoint
	log                 *zap.SugaredLogger
	createdAt           time.Time
	connectedAt         time.Time
	firstVideoInputAt   time.Time
	firstSampleOnce     sync.Once
	firstVideoInputOnce sync.Once
	mediaReadyOnce      sync.Once
	mediaReadyCh        chan struct{}
	encodeCount         int64
	encodeTotal         time.Duration
	readCount           int64
	readTotal           time.Duration
	writeTotal          time.Duration
	lastEncodeError     time.Time
	consecutiveErrors   int
	encoderTimeoutCount int
	lastFrameReceivedAt time.Time

	// 编码器退避参数（从配置读取，避免硬编码）
	encoderRestartConsecutiveErrors int           // 连续错误触发重启的阈值，默认 3
	encoderSuspendTimeoutCount      int           // 编码器挂起的超时次数阈值，默认 10
	encoderBackoffBase              time.Duration // 退避基础延迟，默认 10s
	encoderRetryMinInterval         time.Duration // 最小重试间隔，默认 2s
}

// HandleOffer 处理 SDP Offer，返回 Answer。
func (pc *PeerConnection) HandleOffer(offer webrtc.SessionDescription) (webrtc.SessionDescription, error) {
	if err := pc.Connection.SetRemoteDescription(offer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to set remote description: %w", err)
	}

	answer, err := pc.Connection.CreateAnswer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to create answer: %w", err)
	}

	if err := pc.Connection.SetLocalDescription(answer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to set local description: %w", err)
	}

	gatherComplete := webrtc.GatheringCompletePromise(pc.Connection)
	<-gatherComplete

	return *pc.Connection.LocalDescription(), nil
}

// HandleICECandidate 处理 ICE Candidate。
func (pc *PeerConnection) HandleICECandidate(candidate webrtc.ICECandidateInit) error {
	return pc.Connection.AddICECandidate(candidate)
}

// Start 启动视频发送器和编码帧读取器。
func (pc *PeerConnection) Start() {
	pc.mu.Lock()
	if pc.running {
		pc.mu.Unlock()
		return
	}
	pc.running = true
	pc.mu.Unlock()

	pc.log.Infow("starting video sender")
	pc.wg.Add(2)
	go pc.frameSender()
	go pc.encodedFrameReader()
}

// Stop 停止对等连接全部 goroutine。
func (pc *PeerConnection) Stop() {
	pc.mu.Lock()
	if !pc.running {
		pc.mu.Unlock()
		return
	}
	pc.running = false
	pc.mu.Unlock()

	pc.log.Infow("stopping peer connection")

	pc.cancel()

	if pc.encoder != nil {
		if err := pc.encoder.Stop(); err != nil {
			pc.log.Warnw("failed to stop encoder", "error", err)
		}
	}

	if pc.Connection != nil {
		pc.Connection.Close()
	}

	done := make(chan struct{})
	go func() {
		pc.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		pc.log.Infow("all goroutines stopped")
	case <-time.After(2 * time.Second):
		pc.log.Warnw("timeout waiting for goroutines to stop")
	}

	pc.log.Infow("peer connection stopped")
}

// IsRunning 返回对等连接是否正在运行。
func (pc *PeerConnection) IsRunning() bool {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	return pc.running
}

// isMediaReady 检查媒体连接是否就绪。
func (pc *PeerConnection) isMediaReady() bool {
	if pc == nil || pc.Connection == nil {
		return false
	}
	return pc.Connection.ConnectionState() == webrtc.PeerConnectionStateConnected
}

// markFirstVideoInput 标记首次收到视频输入。
func (pc *PeerConnection) markFirstVideoInput() {
	pc.firstVideoInputOnce.Do(func() {
		pc.firstVideoInputAt = time.Now()
		pc.log.Infow("first webrtc video input received",
			"elapsedSincePeerCreate", time.Since(pc.createdAt).String(),
		)
	})
}

// recordEncodeTiming 记录编码耗时（每 120 帧输出统计日志）。
func (pc *PeerConnection) recordEncodeTiming(elapsed time.Duration) {
	pc.encodeCount++
	pc.encodeTotal += elapsed
	if pc.encodeCount%120 != 0 {
		return
	}
	pc.log.Infow("webrtc encode timings",
		"frames", pc.encodeCount,
		"avgEncode", (pc.encodeTotal / time.Duration(pc.encodeCount)).String(),
	)
}

// recordEncodedReadTiming 记录编码帧读取/写入耗时（每 120 帧输出统计日志）。
func (pc *PeerConnection) recordEncodedReadTiming(readElapsed, writeElapsed time.Duration) {
	pc.firstSampleOnce.Do(func() {
		fields := []any{
			"elapsedSincePeerCreate", time.Since(pc.createdAt).String(),
		}
		if !pc.connectedAt.IsZero() {
			fields = append(fields, "elapsedSinceConnected", time.Since(pc.connectedAt).String())
		}
		if !pc.firstVideoInputAt.IsZero() {
			fields = append(fields, "elapsedSinceFirstVideoInput", time.Since(pc.firstVideoInputAt).String())
		}
		pc.log.Infow("first webrtc sample written", fields...)
	})

	pc.readCount++
	pc.readTotal += readElapsed
	pc.writeTotal += writeElapsed
	if pc.readCount%120 != 0 {
		return
	}
	pc.log.Infow("webrtc sender timings",
		"frames", pc.readCount,
		"avgReadEncoded", (pc.readTotal / time.Duration(pc.readCount)).String(),
		"avgWriteSample", (pc.writeTotal / time.Duration(pc.readCount)).String(),
	)
}

// SendFrame 将视频帧压入 FrameChannel（可阻塞丢弃旧帧）。
func (pc *PeerConnection) SendFrame(img image.Image) error {
	if img == nil {
		return fmt.Errorf("image is nil")
	}

	bounds := img.Bounds()
	frame := &VideoFrame{
		Image:  img,
		Width:  bounds.Dx(),
		Height: bounds.Dy(),
	}

	select {
	case pc.FrameChannel <- frame:
		return nil
	default:
		select {
		case <-pc.FrameChannel:
			pc.FrameChannel <- frame
			return nil
		default:
			return fmt.Errorf("frame channel is full")
		}
	}
}

// SendMetadata 将推理结果压入 MetadataQueue（可阻塞丢弃旧元数据）。
func (pc *PeerConnection) SendMetadata(result *types.InferenceResult) error {
	select {
	case pc.MetadataQueue <- result:
		return nil
	default:
		select {
		case <-pc.MetadataQueue:
			pc.MetadataQueue <- result
			return nil
		default:
			return fmt.Errorf("metadata queue is full")
		}
	}
}
