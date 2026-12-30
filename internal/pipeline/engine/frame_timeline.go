package engine

import (
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ModelResult holds inference results for a specific model.
type ModelResult struct {
	ModelKey    string
	FrameID     int64
	Detections  []*types.Detection
	ProcessTime time.Duration
	StreamPTS   time.Duration
}

// FrameSlot holds per-frame data within a timeline.
type FrameSlot struct {
	StreamPTS    time.Duration
	WallTime     time.Time
	FrameID      int64
	DetectResult *ModelResult
	SegResult    *ModelResult
	OCRResult    *ModelResult
	PoseResult   *ModelResult
	UpdatedAt    time.Time
}

// TemporalQuery specifies a time-range query against a timeline.
type TemporalQuery struct {
	CenterPTS time.Duration
	Window    time.Duration
}

// TemporalResult holds the aggregated results of a temporal query.
type TemporalResult struct {
	DetectResult *ModelResult
	SegResult    *ModelResult
	OCRResult    *ModelResult
	PoseResult   *ModelResult
}

// FrameTimeline is a ring-buffer of frame slots indexed by stream PTS.
type FrameTimeline struct {
	mu       sync.RWMutex
	slots    []*FrameSlot
	capacity int
	head     int
	count    int
	maxAge   time.Duration
}

// NewFrameTimeline creates a FrameTimeline with the given capacity and max age.
func NewFrameTimeline(capacity int, maxAge time.Duration) *FrameTimeline {
	if capacity <= 0 {
		capacity = 300
	}
	if maxAge <= 0 {
		maxAge = 5 * time.Second
	}
	return &FrameTimeline{
		slots:    make([]*FrameSlot, capacity),
		capacity: capacity,
		maxAge:   maxAge,
	}
}

func (ft *FrameTimeline) UpdateModelResult(result *types.InferenceResult) {
	ft.mu.Lock()
	defer ft.mu.Unlock()

	pts := result.StreamPTS
	slot := ft.findOrCreateSlot(pts, result.FrameID)
	if slot == nil {
		return
	}

	mr := &ModelResult{
		ModelKey:    result.ModelKey,
		FrameID:     result.FrameID,
		Detections:  types.CloneDetections(result.Detections),
		ProcessTime: result.ProcessTime,
		StreamPTS:   result.StreamPTS,
	}

	switch classifyModelKey(result.ModelKey) {
	case modelCategoryDetect:
		slot.DetectResult = mr
	case modelCategorySeg:
		slot.SegResult = mr
	case modelCategoryOCR:
		slot.OCRResult = mr
	case modelCategoryPose:
		slot.PoseResult = mr
	}
	slot.UpdatedAt = time.Now()
}

func (ft *FrameTimeline) findOrCreateSlot(pts time.Duration, frameID int64) *FrameSlot {
	for i := 0; i < ft.count; i++ {
		idx := (ft.head - ft.count + i + ft.capacity) % ft.capacity
		if ft.slots[idx] != nil && ft.slots[idx].StreamPTS == pts {
			return ft.slots[idx]
		}
	}

	idx := ft.head
	ft.head = (ft.head + 1) % ft.capacity
	if ft.count < ft.capacity {
		ft.count++
	}

	ft.slots[idx] = &FrameSlot{
		StreamPTS: pts,
		WallTime:  time.Now(),
		FrameID:   frameID,
	}
	return ft.slots[idx]
}

func (ft *FrameTimeline) Query(q TemporalQuery) *TemporalResult {
	ft.mu.RLock()
	defer ft.mu.RUnlock()

	result := &TemporalResult{}
	halfWindow := q.Window / 2
	minPTS := q.CenterPTS - halfWindow
	maxPTS := q.CenterPTS + halfWindow

	for i := 0; i < ft.count; i++ {
		idx := (ft.head - ft.count + i + ft.capacity) % ft.capacity
		slot := ft.slots[idx]
		if slot == nil {
			continue
		}
		if slot.StreamPTS < minPTS || slot.StreamPTS > maxPTS {
			continue
		}
		if time.Since(slot.UpdatedAt) > ft.maxAge {
			continue
		}

		if result.DetectResult == nil && slot.DetectResult != nil {
			result.DetectResult = slot.DetectResult
		}
		if result.SegResult == nil && slot.SegResult != nil {
			result.SegResult = slot.SegResult
		}
		if result.OCRResult == nil && slot.OCRResult != nil {
			result.OCRResult = slot.OCRResult
		}
		if result.PoseResult == nil && slot.PoseResult != nil {
			result.PoseResult = slot.PoseResult
		}
	}

	return result
}

func (ft *FrameTimeline) LatestResult(modelKey string) *ModelResult {
	ft.mu.RLock()
	defer ft.mu.RUnlock()

	for i := 0; i < ft.count; i++ {
		idx := (ft.head - 1 - i + ft.capacity) % ft.capacity
		slot := ft.slots[idx]
		if slot == nil {
			continue
		}
		if time.Since(slot.UpdatedAt) > ft.maxAge {
			continue
		}

		var mr *ModelResult
		switch classifyModelKey(modelKey) {
		case modelCategoryDetect:
			mr = slot.DetectResult
		case modelCategorySeg:
			mr = slot.SegResult
		case modelCategoryOCR:
			mr = slot.OCRResult
		case modelCategoryPose:
			mr = slot.PoseResult
		}

		if mr != nil {
			return mr
		}
	}
	return nil
}

func (ft *FrameTimeline) LatestDetectDetections() []*types.Detection {
	mr := ft.LatestResult("detect")
	if mr == nil {
		return nil
	}
	return mr.Detections
}

func (ft *FrameTimeline) LatestSlot() *FrameSlot {
	ft.mu.RLock()
	defer ft.mu.RUnlock()

	for i := 0; i < ft.count; i++ {
		idx := (ft.head - 1 - i + ft.capacity) % ft.capacity
		slot := ft.slots[idx]
		if slot == nil {
			continue
		}
		if time.Since(slot.UpdatedAt) <= ft.maxAge {
			return slot
		}
	}
	return nil
}

func (ft *FrameTimeline) SlotCount() int {
	ft.mu.RLock()
	defer ft.mu.RUnlock()
	return ft.count
}

// ─── Model Key Classification ────────────────────────────────────────────

type modelCategory int

const (
	modelCategoryDetect modelCategory = iota
	modelCategorySeg
	modelCategoryOCR
	modelCategoryPose
	modelCategoryUnknown
)

func classifyModelKey(key string) modelCategory {
	switch key {
	case "detect", "detection", "yolo", "yolov5", "yolov8", "yolov11":
		return modelCategoryDetect
	case "seg", "segmentation", "sam", "yolov5-seg", "yolov8-seg":
		return modelCategorySeg
	case "ocr", "paddleocr", "crnn":
		return modelCategoryOCR
	case "pose", "yolov8-pose", "yolov11-pose", "rtmpose":
		return modelCategoryPose
	default:
		return modelCategoryUnknown
	}
}
