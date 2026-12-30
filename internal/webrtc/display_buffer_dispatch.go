package webrtc

import (
	"image"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// dispatchLoop 帧分发主循环
//
// 核心处理流程：
// 1. 等待唤醒信号或超时
// 2. 调用 dispatch 处理就绪的帧
// 3. 循环直到上下文取消
//
// 退出时刷新所有剩余帧
func (b *FrameDisplayBuffer) dispatchLoop() {
	defer b.wg.Done()

	idleTimeout := time.NewTimer(b.getAdaptiveDelay())
	defer idleTimeout.Stop()

	for {
		select {
		case <-b.ctx.Done():
			b.flushAllSafely()
			return
		case <-b.wakeup:
			delay := b.getAdaptiveDelay()
			if !idleTimeout.Stop() {
				select {
				case <-idleTimeout.C:
				default:
				}
			}
			idleTimeout.Reset(delay)
			b.dispatchSafely()
		case <-idleTimeout.C:
			delay := b.getAdaptiveDelay()
			idleTimeout.Reset(delay)
			b.dispatchSafely()
		}
	}
}

func (b *FrameDisplayBuffer) dispatchSafely() {
	defer func() {
		if recovered := recover(); recovered != nil {
			b.log.Errorw("dispatch panic recovered", "error", recovered)
		}
	}()
	b.dispatch()
}

func (b *FrameDisplayBuffer) flushAllSafely() {
	defer func() {
		if recovered := recover(); recovered != nil {
			b.log.Errorw("flush panic recovered", "error", recovered)
		}
	}()
	b.flushAll()
}

// dispatchWorkItem 分发工作项，关联帧条目和检测元数据。
type dispatchWorkItem struct {
	entry *displayBufferEntry
	meta  *types.InferenceResult
}

// dispatch 分发就绪的帧
//
// 三段决策：
// 1. exact:     meta.FrameID == entry.frameID → 画实线确认框
// 2. predicted: 超时但 predictor 可外推    → 画虚线预测框
// 3. empty:     无可信结果                 → 裸帧输出
func (b *FrameDisplayBuffer) dispatch() {
	b.mu.Lock()

	now := time.Now()
	delay := b.displayDelay
	lastMetaMs := b.lastMetaTime.Load()
	lastMetaAge := time.Duration(0)
	if lastMetaMs > 0 {
		lastMetaAge = time.Since(time.UnixMilli(lastMetaMs))
	}
	inferenceActive := lastMetaMs > 0 && lastMetaAge <= b.inferenceGraceWindow()
	bufferPressure := len(b.entries) >= b.maxBuffer*3/4

	b.dispatchCount++
	if b.dispatchCount%300 == 0 {
		b.log.Infow("dispatch stats",
			"entries", len(b.entries),
			"delay", delay,
			"inferenceActive", inferenceActive,
			"bufferPressure", bufferPressure,
			"lastMetaAge", lastMetaAge,
		)
	}

	predictor := b.predictor
	readyItems := make([]dispatchWorkItem, 0, len(b.entries))
	remaining := make([]*displayBufferEntry, 0, len(b.entries))

	for i := 0; i < len(b.entries); i++ {
		entry := b.entries[i]
		elapsed := now.Sub(entry.enqueueAt)

		if elapsed < delay {
			remaining = append(remaining, b.entries[i:]...)
			break
		}

		meta := b.metaIndex[entry.frameID]
		if meta == nil && entry.meta != nil {
			meta = entry.meta
		}

		if meta == nil && inferenceActive && elapsed < delay+b.metaWaitTimeout && !bufferPressure {
			remaining = append(remaining, entry)
			remaining = append(remaining, b.entries[i+1:]...)
			break
		}

		delete(b.metaIndex, entry.frameID)
		readyItems = append(readyItems, dispatchWorkItem{
			entry: entry,
			meta:  meta,
		})
	}

	b.entries = remaining
	latestMeta := b.latestMeta.Load()
	holdWindow := b.holdOverlayWindow()
	b.mu.Unlock()

	for _, item := range readyItems {
		outputImg := image.Image(item.entry.img)
		meta := item.meta

		if meta != nil && len(meta.Detections) > 0 && meta.FrameID == item.entry.frameID {
			outputImg = b.drawOverlayWithConfig(item.entry.img, meta.Detections, false, meta.DrawConfig)
		} else if predictor != nil && inferenceActive {
			predicted := predictor.PredictByPTS(item.entry.streamPTS, item.entry.img.Bounds())
			if len(predicted) == 0 {
				predicted = predictor.Predict(item.entry.captureAt, item.entry.img.Bounds())
			}
			if len(predicted) > 0 {
				outputImg = b.drawOverlay(item.entry.img, predicted, true)
			} else if latestMeta != nil && len(latestMeta.Detections) > 0 && lastMetaAge <= holdWindow {
				outputImg = b.drawHeldOverlayWithConfig(item.entry.img, latestMeta.Detections, latestMeta.DrawConfig)
			}
		} else if latestMeta != nil && len(latestMeta.Detections) > 0 && lastMetaAge <= holdWindow {
			outputImg = b.drawHeldOverlayWithConfig(item.entry.img, latestMeta.Detections, latestMeta.DrawConfig)
		}

		synced := &SyncedFrame{
			FrameID:   item.entry.frameID,
			Image:     outputImg,
			Metadata:  meta,
			CaptureAt: item.entry.captureAt,
			DisplayAt: now,
			StreamPTS: item.entry.streamPTS,
		}

		select {
		case b.output <- synced:
		default:
		}

		b.latestOutput.Store(synced)

		b.subMu.RLock()
		for _, ch := range b.subscribers {
		drain:
			for {
				select {
				case <-ch:
				default:
					break drain
				}
			}
			select {
			case ch <- synced:
			default:
			}
		}
		b.subMu.RUnlock()
	}
}

// flushAll 刷新所有剩余帧
func (b *FrameDisplayBuffer) flushAll() {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, entry := range b.entries {
		var meta *types.InferenceResult
		if m, ok := b.metaIndex[entry.frameID]; ok {
			meta = m
		} else if entry.meta != nil && entry.meta.FrameID == entry.frameID {
			meta = entry.meta
		}

		var outputImg image.Image = entry.img
		if meta != nil && len(meta.Detections) > 0 && meta.FrameID == entry.frameID {
			outputImg = b.drawOverlay(entry.img, meta.Detections, false)
		}

		synced := &SyncedFrame{
			FrameID:   entry.frameID,
			Image:     outputImg,
			Metadata:  meta,
			CaptureAt: entry.captureAt,
			DisplayAt: time.Now(),
		}

		select {
		case b.output <- synced:
		default:
		}
	}

	b.entries = b.entries[:0]
	b.metaIndex = make(map[int64]*types.InferenceResult)
}
