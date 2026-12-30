package webrtc

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type PipelineBridge struct {
	endpoint        *Endpoint
	broadcastEveryN int
	frameCounts     sync.Map
}

func NewPipelineBridge(endpoint *Endpoint, everyN int) *PipelineBridge {
	if everyN <= 0 {
		everyN = 1
	}
	return &PipelineBridge{
		endpoint:        endpoint,
		broadcastEveryN: everyN,
	}
}

func (b *PipelineBridge) getFrameCount(channelID string) *int64 {
	if v, ok := b.frameCounts.Load(channelID); ok {
		return v.(*int64)
	}
	val := new(int64)
	actual, _ := b.frameCounts.LoadOrStore(channelID, val)
	return actual.(*int64)
}

// RemoveChannel 清理该通道的帧计数，防止 frameCounts 随动态 channelID 无界增长。
// 应在通道停止/移除时调用（如 ChannelRuntime.Stop）。sync.Map.Delete 幂等，可重复调用。
func (b *PipelineBridge) RemoveChannel(channelID string) {
	b.frameCounts.Delete(channelID)
}

func (b *PipelineBridge) PushResult(channelID string, result *types.InferenceResult, detections []*types.Detection, drawConfig map[string]any, lagMs float64) {
	displayBuf := b.endpoint.GetDisplayBuffer(channelID)
	if displayBuf != nil {
		displayBuf.PushMetadata(cloneResultForDisplay(result, detections, drawConfig))

		if lagMs > 0 {
			lagDuration := time.Duration(lagMs) * time.Millisecond
			suggestedDelay := lagDuration + 30*time.Millisecond
			if suggestedDelay > 300*time.Millisecond {
				suggestedDelay = 300 * time.Millisecond
			}
			if suggestedDelay >= 30*time.Millisecond {
				displayBuf.SetDisplayDelay(suggestedDelay)
			}
		}
		return
	}

	connections := b.endpoint.GetPeerConnectionsByChannel(channelID)
	if len(connections) == 0 {
		return
	}

	frameCount := atomic.AddInt64(b.getFrameCount(channelID), 1)
	if frameCount%int64(b.broadcastEveryN) != 0 {
		return
	}

	for _, pc := range connections {
		if pc.IsRunning() {
			if err := pc.SendMetadata(cloneResultForDisplay(result, detections, drawConfig)); err != nil {
				// 降频日志：每 100 帧记录一次发送失败，避免日志洪泛
				if result.FrameID%100 == 0 {
					logger.Warnw("pipeline bridge: send metadata to peer failed",
						"channelID", channelID, "pc", pc.ID, "error", err)
				}
			}
		}
	}
}
