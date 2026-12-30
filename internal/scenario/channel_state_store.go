package scenario

import (
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

type ChannelDetection struct {
	Class      string    `json:"class"`
	Count      int       `json:"count"`
	Confidence float64   `json:"confidence"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ChannelState struct {
	ChannelID  string             `json:"channel_id"`
	Detections []ChannelDetection `json:"detections"`
	FrameID    int64              `json:"frame_id"`
	FPS        float64            `json:"fps"`
	UpdatedAt  time.Time          `json:"updated_at"`
}

type ChannelStateStore struct {
	mu     sync.RWMutex
	states map[string]*ChannelState
	ttl    time.Duration
	logCh  chan string
}

func NewChannelStateStore() *ChannelStateStore {
	s := &ChannelStateStore{
		states: make(map[string]*ChannelState),
		ttl:    30 * time.Second,
		logCh:  make(chan string, 64),
	}
	go s.cleanupLoop()
	return s
}

func (s *ChannelStateStore) UpdateFromInferenceResult(channelID string, result *types.InferenceResult) {
	detectionMap := make(map[string]*ChannelDetection)
	for _, det := range result.Detections {
		cls := det.ClassName
		if existing, ok := detectionMap[cls]; ok {
			existing.Count++
			if float64(det.Score) > existing.Confidence {
				existing.Confidence = float64(det.Score)
			}
		} else {
			detectionMap[cls] = &ChannelDetection{
				Class:      cls,
				Count:      1,
				Confidence: float64(det.Score),
				UpdatedAt:  time.Now(),
			}
		}
	}

	detections := make([]ChannelDetection, 0, len(detectionMap))
	for _, d := range detectionMap {
		detections = append(detections, *d)
	}

	state := &ChannelState{
		ChannelID:  channelID,
		Detections: detections,
		FrameID:    result.FrameID,
		FPS:        result.FPS,
		UpdatedAt:  time.Now(),
	}

	s.mu.Lock()
	s.states[channelID] = state
	s.mu.Unlock()
}

func (s *ChannelStateStore) GetChannelState(channelID string) *ChannelState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	state, ok := s.states[channelID]
	if !ok {
		return nil
	}
	if time.Since(state.UpdatedAt) > s.ttl {
		return nil
	}
	return state
}

func (s *ChannelStateStore) GetMultiChannelStates(channelIDs []string) map[string]*ChannelState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make(map[string]*ChannelState, len(channelIDs))
	for _, id := range channelIDs {
		if state, ok := s.states[id]; ok && time.Since(state.UpdatedAt) <= s.ttl {
			result[id] = state
		}
	}
	return result
}

func (s *ChannelStateStore) GetAllStates() map[string]*ChannelState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make(map[string]*ChannelState, len(s.states))
	for id, state := range s.states {
		if time.Since(state.UpdatedAt) <= s.ttl {
			result[id] = state
		}
	}
	return result
}

func (s *ChannelStateStore) RemoveChannel(channelID string) {
	s.mu.Lock()
	delete(s.states, channelID)
	s.mu.Unlock()
}

func (s *ChannelStateStore) HasDetection(channelID string, class string) bool {
	state := s.GetChannelState(channelID)
	if state == nil {
		return false
	}
	for _, d := range state.Detections {
		if d.Class == class {
			return true
		}
	}
	return false
}

func (s *ChannelStateStore) GetDetectionCount(channelID string, class string) int {
	state := s.GetChannelState(channelID)
	if state == nil {
		return 0
	}
	for _, d := range state.Detections {
		if d.Class == class {
			return d.Count
		}
	}
	return 0
}

func (s *ChannelStateStore) cleanupLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for id, state := range s.states {
			if now.Sub(state.UpdatedAt) > s.ttl {
				delete(s.states, id)
			}
		}
		s.mu.Unlock()
	}
}
