package engine

import (
	"hash/fnv"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

const timelineShardCount = 16

type timelineShard struct {
	mu        sync.RWMutex
	timelines map[string]*FrameTimeline
}

// FrameTimelineStore is a sharded store of per-channel FrameTimelines.
// It implements core.FrameTimelineStorer.
type FrameTimelineStore struct {
	shards   [timelineShardCount]timelineShard
	capacity int
	maxAge   time.Duration
}

// NewFrameTimelineStore creates a FrameTimelineStore with the given capacity and max age.
func NewFrameTimelineStore(capacity int, maxAge time.Duration) *FrameTimelineStore {
	if capacity <= 0 {
		capacity = 300
	}
	if maxAge <= 0 {
		maxAge = 5 * time.Second
	}

	s := &FrameTimelineStore{
		capacity: capacity,
		maxAge:   maxAge,
	}
	for i := range s.shards {
		s.shards[i] = timelineShard{
			timelines: make(map[string]*FrameTimeline),
		}
	}
	return s
}

func (s *FrameTimelineStore) getShard(channelID string) *timelineShard {
	h := fnv.New32a()
	h.Write([]byte(channelID))
	return &s.shards[h.Sum32()%timelineShardCount]
}

func (s *FrameTimelineStore) GetOrCreate(channelID string) *FrameTimeline {
	shard := s.getShard(channelID)
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if tl, ok := shard.timelines[channelID]; ok {
		return tl
	}
	tl := NewFrameTimeline(s.capacity, s.maxAge)
	shard.timelines[channelID] = tl
	return tl
}

func (s *FrameTimelineStore) UpdateModelResult(channelID string, result *types.InferenceResult) {
	tl := s.GetOrCreate(channelID)
	tl.UpdateModelResult(result)
}

func (s *FrameTimelineStore) Query(channelID string, q TemporalQuery) *TemporalResult {
	tl := s.GetOrCreate(channelID)
	return tl.Query(q)
}

func (s *FrameTimelineStore) LatestResult(channelID string, modelKey string) *ModelResult {
	tl := s.GetOrCreate(channelID)
	return tl.LatestResult(modelKey)
}

func (s *FrameTimelineStore) LatestDetectDetections(channelID string) []*types.Detection {
	tl := s.GetOrCreate(channelID)
	return tl.LatestDetectDetections()
}

func (s *FrameTimelineStore) RemoveChannel(channelID string) {
	shard := s.getShard(channelID)
	shard.mu.Lock()
	delete(shard.timelines, channelID)
	shard.mu.Unlock()
}

func (s *FrameTimelineStore) Cleanup() {
	now := time.Now()
	for i := range s.shards {
		shard := &s.shards[i]
		shard.mu.RLock()
		for id, tl := range shard.timelines {
			slot := tl.LatestSlot()
			if slot == nil || now.Sub(slot.UpdatedAt) > s.maxAge*2 {
				shard.mu.RUnlock()
				shard.mu.Lock()
				delete(shard.timelines, id)
				shard.mu.Unlock()
				shard.mu.RLock()
			}
		}
		shard.mu.RUnlock()
	}
}

// QueryTemporal implements core.FrameTimelineStorer.
func (s *FrameTimelineStore) QueryTemporal(channelID string, centerPTS time.Duration, window time.Duration) any {
	tr := s.Query(channelID, TemporalQuery{CenterPTS: centerPTS, Window: window})
	if tr == nil {
		return nil
	}
	return tr
}

// LatestModelResult implements core.FrameTimelineStorer.
func (s *FrameTimelineStore) LatestModelResult(channelID string, modelKey string) any {
	return s.LatestResult(channelID, modelKey)
}
