package scenario

import (
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type CachedOverlayResult struct {
	Result   *types.Detection
	LastSeen int64
	Active   bool
}

type OverlayFrameCache struct {
	latest     map[int]*CachedOverlayResult
	mu         sync.RWMutex
	trackTTL   int
	frameCount int64
	log        *zap.SugaredLogger
}

func NewOverlayFrameCache(trackTTL int) *OverlayFrameCache {
	if trackTTL <= 0 {
		trackTTL = 30
	}
	return &OverlayFrameCache{
		latest:   make(map[int]*CachedOverlayResult),
		trackTTL: trackTTL,
		log: logger.With(
			zap.String("component", "overlay_frame_cache"),
		),
	}
}

func (c *OverlayFrameCache) Update(detections []*types.Detection) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frameCount++

	activeTracks := make(map[int]struct{}, len(detections))
	for _, det := range detections {
		if det.TrackID == 0 {
			continue
		}
		activeTracks[det.TrackID] = struct{}{}
		if existing, ok := c.latest[det.TrackID]; ok {
			// Copy-on-Write: replace the pointer with a cloned Detection
			// so the rendering thread never sees a partially-updated object.
			existing.Result = types.CloneDetection(det)
			existing.LastSeen = c.frameCount
			existing.Active = true
		} else {
			// Copy-on-Write: store a cloned copy, not the original pointer
			c.latest[det.TrackID] = &CachedOverlayResult{
				Result:   types.CloneDetection(det),
				LastSeen: c.frameCount,
				Active:   true,
			}
		}
	}

	for id, cached := range c.latest {
		if _, isActive := activeTracks[id]; !isActive {
			cached.Active = false
		}
	}

	c.evictStale()
}

func (c *OverlayFrameCache) evictStale() {
	for id, cached := range c.latest {
		if c.frameCount-cached.LastSeen > int64(c.trackTTL) {
			delete(c.latest, id)
		}
	}
}

func (c *OverlayFrameCache) GetAll() []*types.Detection {
	c.mu.RLock()
	defer c.mu.RUnlock()
	results := make([]*types.Detection, 0, len(c.latest))
	for _, cached := range c.latest {
		if !cached.Active {
			continue
		}
		results = append(results, cached.Result)
	}
	return results
}

func (c *OverlayFrameCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.latest = make(map[int]*CachedOverlayResult)
	c.frameCount = 0
}

func (c *OverlayFrameCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.latest)
}
