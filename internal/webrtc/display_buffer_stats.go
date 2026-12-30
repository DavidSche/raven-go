package webrtc

import (
	"image"
	"image/draw"
	"sort"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// PushFrame 将视频帧推入缓冲区。
func (b *FrameDisplayBuffer) PushFrame(frameID int64, captureAt time.Time, img image.Image, streamPTS time.Duration) {
	// 图像转换（非 RGBA → RGBA）不依赖缓冲区状态，在锁外完成以减少持锁时间。
	// img 由调用方持有，本次调用内不会有并发写入。
	var rgba *image.RGBA
	if rgbaImg, ok := img.(*image.RGBA); ok {
		rgba = rgbaImg
	} else {
		rgba = image.NewRGBA(img.Bounds())
		draw.Draw(rgba, img.Bounds(), img, image.Point{}, draw.Src)
	}

	if captureAt.IsZero() {
		captureAt = time.Now()
	}

	b.mu.Lock()

	if len(b.entries) >= b.maxBuffer {
		old := b.entries[0]
		b.entries = b.entries[1:]
		delete(b.metaIndex, old.frameID)
	}

	entry := &displayBufferEntry{
		frameID:   frameID,
		img:       rgba,
		enqueueAt: time.Now(),
		captureAt: captureAt,
		streamPTS: streamPTS,
	}

	if meta, ok := b.metaIndex[frameID]; ok {
		entry.meta = meta
	}

	b.entries = append(b.entries, entry)
	b.mu.Unlock()

	b.signalWakeup()
}

// PushMetadata 将检测结果推入缓冲区。
func (b *FrameDisplayBuffer) PushMetadata(result *types.InferenceResult) {
	b.mu.Lock()

	b.metaIndex[result.FrameID] = result
	b.latestMeta.Store(result)
	b.lastMetaTime.Store(time.Now().UnixMilli())

	updated := 0
	for _, entry := range b.entries {
		if entry.frameID == result.FrameID {
			entry.meta = result
			updated++
		}
	}

	if result.FrameID%100 == 0 {
		b.log.Infow("PushMetadata",
			"frameID", result.FrameID,
			"detectionCount", len(result.Detections),
			"entriesUpdated", updated,
			"bufferLen", len(b.entries),
		)
	}

	b.purgeStaleMetaIndex()
	b.mu.Unlock()

	b.signalWakeup()
}

func (b *FrameDisplayBuffer) purgeStaleMetaIndex() {
	if len(b.metaIndex) <= b.maxBuffer {
		return
	}
	var minActiveID int64
	if len(b.entries) > 0 {
		// 有缓冲帧：以最旧缓冲帧为基准，保留其前方 maxBuffer 帧范围内的元数据。
		minActiveID = b.entries[0].frameID
	} else {
		// 无缓冲帧（如仿真模式只推元数据不推帧、或帧解码停滞但推理继续）：
		// 以 metaIndex 最大 frameID 为基准，只保留最新的 maxBuffer 条元数据。
		// 修复前用最小 frameID 计算：cutoff = minID + maxBuffer - maxBuffer = minID，
		// 删除条件 id < cutoff 永不成立，purge 成为空操作，长时间运行内存无界增长。
		var maxID int64 = 0
		for id := range b.metaIndex {
			if id > maxID {
				maxID = id
			}
		}
		minActiveID = maxID + 1
	}
	cutoff := minActiveID - int64(b.maxBuffer)
	if cutoff <= 0 {
		return
	}
	for id := range b.metaIndex {
		if id < cutoff {
			delete(b.metaIndex, id)
		}
	}
}

// recordLagSample 记录一次推理延迟采样（用于 P90 统计）。
func (b *FrameDisplayBuffer) recordLagSample(lagMs float64) {
	if lagMs <= 0 {
		return
	}
	b.lagMu.Lock()
	defer b.lagMu.Unlock()
	b.lagSamples = append(b.lagSamples, lagSample{lagMs: lagMs, at: time.Now()})
	if len(b.lagSamples) > b.lagWindowSize {
		b.lagSamples = b.lagSamples[len(b.lagSamples)-b.lagWindowSize:]
	}
}

// lagP90 计算滑动窗口内的 P90 延迟（毫秒）。
func (b *FrameDisplayBuffer) lagP90() float64 {
	b.lagMu.Lock()
	defer b.lagMu.Unlock()
	if len(b.lagSamples) < 5 {
		return 0
	}
	vals := make([]float64, len(b.lagSamples))
	for i, s := range b.lagSamples {
		vals[i] = s.lagMs
	}
	sort.Float64s(vals)
	idx := int(float64(len(vals)) * 0.90)
	if idx >= len(vals) {
		idx = len(vals) - 1
	}
	return vals[idx]
}

// getAdaptiveDelay 获取自适应显示延迟。
func (b *FrameDisplayBuffer) getAdaptiveDelay() time.Duration {
	b.mu.Lock()
	est := b.latencyEst
	baseDelay := b.displayDelay
	b.mu.Unlock()

	if est != nil {
		if lagMs := est.GetInferenceLagMs(); lagMs > 0 {
			b.recordLagSample(lagMs)
		}
	}

	if p90 := b.lagP90(); p90 > 0 {
		const marginMs = 30.0
		targetMs := p90 + marginMs
		target := time.Duration(targetMs) * time.Millisecond
		if target < b.minDelay {
			target = b.minDelay
		}
		if target > b.maxDelay {
			target = b.maxDelay
		}
		b.mu.Lock()
		old := b.displayDelay
		diff := target - old
		if diff < 0 {
			diff = -diff
		}
		if diff >= 10*time.Millisecond {
			smoothed := old + (target-old)*3/10
			b.displayDelay = smoothed
			baseDelay = smoothed
		}
		b.mu.Unlock()
		return baseDelay
	}

	lastMetaMs := b.lastMetaTime.Load()
	if lastMetaMs > 0 {
		metaAge := time.Since(time.UnixMilli(lastMetaMs))
		if metaAge < 2*time.Second {
			b.mu.Lock()
			if baseDelay < 120*time.Millisecond {
				baseDelay = 120 * time.Millisecond
				b.displayDelay = baseDelay
			}
			b.mu.Unlock()
		}
	}

	return baseDelay
}
