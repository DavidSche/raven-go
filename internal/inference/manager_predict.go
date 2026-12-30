package inference

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/pkg/scheduler"
	"github.com/DavidSche/raven-go/pkg/types"
)

func (m *Manager) SubmitTask(channelID string, frameID int64, img image.Image) error {
	return m.SubmitTaskWithModel(channelID, frameID, img, "", "", time.Time{}, 0)
}

func (m *Manager) SubmitTaskWithCaptureTime(channelID string, frameID int64, img image.Image, captureTime time.Time) error {
	return m.SubmitTaskWithModel(channelID, frameID, img, "", "", captureTime, 0)
}

func (m *Manager) SubmitTaskWithModel(channelID string, frameID int64, img image.Image, modelKey string, taskType string, captureTime time.Time, streamPTS time.Duration) error {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	task := &types.InferenceTask{
		ChannelID:   channelID,
		FrameID:     frameID,
		ModelKey:    modelKey,
		TaskType:    taskType,
		Image:       img,
		Timestamp:   time.Now(),
		CaptureTime: captureTime,
		StreamPTS:   streamPTS,
	}

	if m.scheduler != nil {
		m.scheduler.Push(&scheduler.ScheduledTask{
			InferenceTask: task,
			ModelKey:      modelKey,
		})
		return nil
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("model %s not found", modelKey)
	}

	worker := pool.Next()
	return worker.Submit(task)
}

func (m *Manager) SubmitROITask(channelID string, frameID int64, img image.Image, modelKey string, taskType string, captureTime time.Time, streamPTS time.Duration, roiOffset image.Point, roiTrackID int) error {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	task := &types.InferenceTask{
		ChannelID:   channelID,
		FrameID:     frameID,
		ModelKey:    modelKey,
		TaskType:    taskType,
		Image:       img,
		Timestamp:   time.Now(),
		CaptureTime: captureTime,
		StreamPTS:   streamPTS,
		ROIOffset:   roiOffset,
		IsROI:       true,
		ROITrackID:  roiTrackID,
	}

	if m.scheduler != nil {
		m.scheduler.Push(&scheduler.ScheduledTask{
			InferenceTask: task,
			ModelKey:      modelKey,
		})
		return nil
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("model %s not found", modelKey)
	}

	worker := pool.Next()
	return worker.Submit(task)
}

func (m *Manager) RegisterChannelCallback(channelID string, callback func(*types.InferenceResult)) {
	m.RegisterChannelCallbackWithModel(channelID, callback, "")
}

func (m *Manager) RegisterChannelCallbackWithModel(channelID string, callback func(*types.InferenceResult), modelKey string) {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if exists {
		pool.RegisterCallback(channelID, callback)
	}
}

func (m *Manager) RegisterChannelCallbackWithID(channelID string, callbackID string, callback func(*types.InferenceResult), modelKey string) {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if exists {
		pool.RegisterCallbackWithID(channelID, callbackID, callback)
	}
}

func (m *Manager) UnregisterChannelCallback(channelID string) {
	m.UnregisterChannelCallbackWithModel(channelID, "")
}

func (m *Manager) UnregisterChannelCallbackWithModel(channelID string, modelKey string) {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if exists {
		pool.UnregisterCallback(channelID)
	}
}

func (m *Manager) UnregisterChannelCallbackByID(channelID string, callbackID string, modelKey string) {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if exists {
		pool.UnregisterCallbackByID(channelID, callbackID)
	}
}

func (m *Manager) GetResultQueue() <-chan *types.InferenceResult {
	m.mu.RLock()
	pool := m.workerPools[m.defaultModel]
	m.mu.RUnlock()

	if pool != nil && len(pool.workers) > 0 {
		return pool.workers[0].GetResultQueue()
	}
	return nil
}

func (m *Manager) Detect(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error) {
	if modelKey == "" {
		modelKey = m.defaultModel
	}

	m.mu.RLock()
	pool, exists := m.workerPools[modelKey]
	m.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("model %s not found", modelKey)
	}

	return pool.DirectPredict(img)
}

func (m *Manager) GetModelConfig(modelKey string) (*config.ModelConfig, error) {
	// 在 m.mu.RLock 下读取 config.AI.Models：RegisterModel/UnregisterModel/
	// RegisterDepthEngine 会在 m.mu.Lock 下并发写该 map，无锁读取会触发
	// "concurrent map read and map write" fatal（与 GetLoadMetrics 同类问题）。
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.config.AI.GetModelConfig(modelKey)
}

func (m *Manager) ListModels() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.config.AI.ListModels()
}

func (m *Manager) dispatchBatches() {
	defer m.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			m.log.Errorw("dispatchBatches panic", "error", r)
			if m.notifier != nil {
				m.notifier.InferenceEngineError(fmt.Sprintf("dispatchBatches panic: %v", r), map[string]any{"panic": fmt.Sprintf("%v", r)})
			}
		}
	}()

	for {
		select {
		case <-m.ctx.Done():
			return
		case batch, ok := <-m.batchBuilder.Output():
			if !ok {
				return
			}

			for _, stask := range batch.Tasks {
				m.mu.RLock()
				pool, exists := m.workerPools[stask.ModelKey]
				m.mu.RUnlock()

				if !exists {
					m.log.Warnw("model not found for scheduled task",
						"channelID", stask.ChannelID,
						"frameID", stask.FrameID,
						"modelKey", stask.ModelKey,
					)
					continue
				}

				stask.InferenceTask.ModelKey = stask.ModelKey

				worker := pool.Next()
				if err := worker.Submit(stask.InferenceTask); err != nil {
					m.log.Warnw("worker queue full after scheduler dispatch",
						"channelID", stask.ChannelID,
						"frameID", stask.FrameID,
						"modelKey", stask.ModelKey,
						"error", err,
					)
				}
			}
		}
	}
}
