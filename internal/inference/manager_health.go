package inference

import (
	"github.com/DavidSche/raven-go/pkg/scheduler"
)

func (m *Manager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

func (m *Manager) GetLoadMetrics() scheduler.LoadMetrics {
	lm := scheduler.LoadMetrics{}

	if m.scheduler != nil {
		lm.SchedulerQueueDepth = m.scheduler.TotalQueueDepth() + m.scheduler.OutputQueueDepth()
		lm.ProcessingLatency = m.scheduler.AvgProcessingLatency()
		lm.ActiveChannels = m.scheduler.ChannelCount()
	}

	lm.MaxChannels = m.config.Channel.MaxChannels

	if m.batchBuilder != nil {
		lm.BatchQueueDepth = m.batchBuilder.OutputDepth()
	}

	// 在 m.mu.RLock 下迭代 workerPools：RegisterModel/UnregisterModel 会在
	// m.mu.Lock 下并发写该 map，无锁迭代会触发 "concurrent map iteration and
	// map write" fatal。GetLoadMetrics 经 LoadController 逐帧调用，必须加锁。
	totalWorkerQueue := 0
	m.mu.RLock()
	for _, pool := range m.workerPools {
		totalWorkerQueue += pool.TotalQueueDepth()
	}
	m.mu.RUnlock()
	lm.WorkerQueueDepth = totalWorkerQueue

	lm.TotalBacklog = lm.SchedulerQueueDepth + lm.WorkerQueueDepth

	return lm
}

func (m *Manager) GetScheduler() *scheduler.Scheduler {
	return m.scheduler
}

func (m *Manager) GetLoadController() *scheduler.LoadController {
	return m.loadCtrl
}

func (m *Manager) GetAdaptiveController() *scheduler.AdaptiveController {
	return m.adaptiveCtrl
}

func (m *Manager) GetRecommendedFPS(channelID string, baseFPS float64) float64 {
	if m.loadCtrl != nil {
		return m.loadCtrl.GetRecommendedFPS(channelID, baseFPS)
	}
	return baseFPS
}

func (m *Manager) RegisterSchedulerChannel(channelID string) {
	if m.scheduler != nil {
		m.scheduler.RegisterChannel(channelID)
	}
	if m.adaptiveCtrl != nil {
		baseWeight := 1
		if w, ok := m.config.Runtime.Scheduling.Weights[channelID]; ok {
			baseWeight = w
		}
		m.adaptiveCtrl.RegisterChannel(channelID, baseWeight)
	}
}

func (m *Manager) UnregisterSchedulerChannel(channelID string) {
	if m.scheduler != nil {
		m.scheduler.UnregisterChannel(channelID)
	}
	if m.adaptiveCtrl != nil {
		m.adaptiveCtrl.UnregisterChannel(channelID)
	}
	if m.loadCtrl != nil {
		m.loadCtrl.RemoveChannel(channelID)
	}
}
