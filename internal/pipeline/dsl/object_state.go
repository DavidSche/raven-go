package dsl

import (
	"math"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

type DSLObjectState struct {
	mu sync.RWMutex

	TrackID    int
	ClassID    int
	ClassName  string
	Score      float32
	CenterX    float64
	CenterY    float64
	BBoxWidth  float64
	BBoxHeight float64
	Speed      float64
	KeyPoints  []types.KeyPoint

	PrevCenterX float64
	PrevCenterY float64
	HasPrevPos  bool

	IsNew          bool
	IsDisappearing bool

	LastSeen time.Time

	EnterTime            map[string]time.Time
	DwellTime            map[string]time.Duration
	AccumulatedDwellTime map[string]time.Duration
	DwellTimeMode        string

	IsInside  map[string]bool
	WasInside map[string]bool

	CrossedLines    map[string]bool
	CrossedLineDirs map[string]string

	LastAlertTime map[string]time.Time
	Attributes    map[string]any
}

func NewDSLObjectState(det *types.Detection, frameWidth, frameHeight int) *DSLObjectState {
	centerX := float64(det.Box.Min.X+det.Box.Max.X) / 2.0 / float64(frameWidth)
	centerY := float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0 / float64(frameHeight)
	bboxW := float64(det.Box.Max.X-det.Box.Min.X) / float64(frameWidth)
	bboxH := float64(det.Box.Max.Y-det.Box.Min.Y) / float64(frameHeight)

	s := &DSLObjectState{
		TrackID:    det.TrackID,
		ClassID:    det.ClassID,
		ClassName:  det.ClassName,
		Score:      det.Score,
		CenterX:    centerX,
		CenterY:    centerY,
		BBoxWidth:  bboxW,
		BBoxHeight: bboxH,
		KeyPoints:  det.KeyPoints,
		IsNew:      true,
	}
	if det.Attributes != nil {
		s.Attributes = det.Attributes
	}
	s.ensureMapInitialized()
	return s
}

func (s *DSLObjectState) ensureMapInitialized() {
	if s.EnterTime == nil {
		s.EnterTime = make(map[string]time.Time)
	}
	if s.DwellTime == nil {
		s.DwellTime = make(map[string]time.Duration)
	}
	if s.AccumulatedDwellTime == nil {
		s.AccumulatedDwellTime = make(map[string]time.Duration)
	}
	if s.IsInside == nil {
		s.IsInside = make(map[string]bool)
	}
	if s.WasInside == nil {
		s.WasInside = make(map[string]bool)
	}
	if s.CrossedLines == nil {
		s.CrossedLines = make(map[string]bool)
	}
	if s.CrossedLineDirs == nil {
		s.CrossedLineDirs = make(map[string]string)
	}
	if s.LastAlertTime == nil {
		s.LastAlertTime = make(map[string]time.Time)
	}
	if s.Attributes == nil {
		s.Attributes = make(map[string]any)
	}
}

func (s *DSLObjectState) UpdatePosition(det *types.Detection, frameWidth, frameHeight int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.PrevCenterX = s.CenterX
	s.PrevCenterY = s.CenterY
	s.HasPrevPos = true

	s.CenterX = float64(det.Box.Min.X+det.Box.Max.X) / 2.0 / float64(frameWidth)
	s.CenterY = float64(det.Box.Min.Y+det.Box.Max.Y) / 2.0 / float64(frameHeight)
	s.BBoxWidth = float64(det.Box.Max.X-det.Box.Min.X) / float64(frameWidth)
	s.BBoxHeight = float64(det.Box.Max.Y-det.Box.Min.Y) / float64(frameHeight)
	s.ClassID = det.ClassID
	s.ClassName = det.ClassName
	s.Score = det.Score
	s.KeyPoints = det.KeyPoints
	if det.Attributes != nil {
		for k, v := range det.Attributes {
			s.Attributes[k] = v
		}
	}
}

func (s *DSLObjectState) UpdateRegionState(roiMgr ROIProvider, timestamp time.Time, frameID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureMapInitialized()

	for roiID := range s.WasInside {
		s.WasInside[roiID] = s.IsInside[roiID]
	}
	for roiID := range s.IsInside {
		s.WasInside[roiID] = s.IsInside[roiID]
	}

	for _, roi := range roiMgr.GetAllRegionsAsROIRegion() {
		roiID := roi.GetID()
		wasInside := s.IsInside[roiID]
		nowInside := roiMgr.IsPointInROI(s.CenterX, s.CenterY, roiID)

		s.WasInside[roiID] = wasInside
		s.IsInside[roiID] = nowInside

		if nowInside && !wasInside {
			s.EnterTime[roiID] = timestamp
			if s.DwellTimeMode != "cumulative" {
				// continuous（含缺省）模式：重进从 0 重新计算
				s.DwellTime[roiID] = 0
			}
			// cumulative 模式的历史累计在下方 nowInside 分支统一恢复
			// （dwell = 本次驻留 + prev）。此处不再预写 DwellTime，
			// 否则会被同帧紧随的 nowInside 计算 unconditional 覆盖回 0，
			// 使累计恢复成为死代码。
			// Log enter_region event for intrusion detection debugging
			// M13: 热路径 INFO 日志降级为 Debug，避免高密度场景下每秒数千行日志
			logger.Debugw("enter_region triggered",
				"trackID", s.TrackID,
				"class", s.ClassName,
				"roiID", roiID,
				"centerX", s.CenterX,
				"centerY", s.CenterY,
				"frameID", frameID,
			)
		}

		if nowInside {
			if enterTime, ok := s.EnterTime[roiID]; ok {
				dwell := timestamp.Sub(enterTime)
				// cumulative 模式：DwellTime = 本次驻留 + 历史累计
				if s.DwellTimeMode == "cumulative" {
					dwell += s.AccumulatedDwellTime[roiID]
				}
				s.DwellTime[roiID] = dwell
			}
		}

		if !nowInside && wasInside {
			if s.DwellTimeMode == "cumulative" {
				s.AccumulatedDwellTime[roiID] = s.DwellTime[roiID]
			}
			delete(s.EnterTime, roiID)
			s.DwellTime[roiID] = 0
		}
	}
}

func (s *DSLObjectState) UpdateLineCrossing(roiMgr ROIProvider, timestamp time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureMapInitialized()

	for k := range s.CrossedLines {
		delete(s.CrossedLines, k)
	}
	for k := range s.CrossedLineDirs {
		delete(s.CrossedLineDirs, k)
	}

	if !s.HasPrevPos {
		return
	}

	lines := roiMgr.GetAllLinesAsROILine()
	if len(lines) == 0 {
		return
	}

	for _, line := range lines {
		dir := line.Direction(s.PrevCenterX, s.PrevCenterY, s.CenterX, s.CenterY)
		if dir != "" {
			s.CrossedLines[line.GetID()] = true
			s.CrossedLineDirs[line.GetID()] = dir
		}
	}
}

func (s *DSLObjectState) UpdateSpeed(timestamp time.Time) {
	if !s.HasPrevPos {
		return
	}
	dt := timestamp.Sub(s.LastSeen)
	if dt <= 0 {
		return
	}
	dx := s.CenterX - s.PrevCenterX
	dy := s.CenterY - s.PrevCenterY
	s.Speed = (dx*dx + dy*dy) / dt.Seconds()
}

func (s *DSLObjectState) IsStale(now time.Time, threshold time.Duration) bool {
	if s.LastSeen.IsZero() {
		return true
	}
	return now.Sub(s.LastSeen) > threshold
}

func (s *DSLObjectState) GetIsInside(roiID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.IsInside[roiID]
}

func (s *DSLObjectState) GetWasInside(roiID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.WasInside[roiID]
}

func (s *DSLObjectState) GetCurrentROIIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ids []string
	for roiID, inside := range s.IsInside {
		if inside {
			ids = append(ids, roiID)
		}
	}
	return ids
}

func (s *DSLObjectState) GetDwellTime(roiID string) time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.DwellTime[roiID]
}

func (s *DSLObjectState) GetMaxDwellTime() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var maxDwell float64
	for roiID, inside := range s.IsInside {
		if inside {
			if d := s.DwellTime[roiID].Seconds(); d > maxDwell {
				maxDwell = d
			}
		}
	}
	return maxDwell
}

func (s *DSLObjectState) GetCrossedLines(lineID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CrossedLines[lineID]
}

func (s *DSLObjectState) GetCrossedLineDir(lineID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CrossedLineDirs[lineID]
}

func (s *DSLObjectState) GetAllCrossedLineDirs() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make(map[string]string, len(s.CrossedLineDirs))
	for k, v := range s.CrossedLineDirs {
		result[k] = v
	}
	return result
}

func (s *DSLObjectState) SetLastAlertTime(eventType string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastAlertTime[eventType] = t
}

func (s *DSLObjectState) GetLastAlertTime(eventType string) (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.LastAlertTime[eventType]
	return t, ok
}

func (s *DSLObjectState) SetAttribute(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMapInitialized()
	s.Attributes[key] = value
}

// GetAttribute 返回指定 key 的属性值，避免整表拷贝。
// M12: 热路径上替代 CopyAttributes 后单 key 访问的场景。
func (s *DSLObjectState) GetAttribute(key string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.Attributes == nil {
		return nil, false
	}
	v, ok := s.Attributes[key]
	return v, ok
}

func (s *DSLObjectState) CopyAttributes() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	attrs := make(map[string]any, len(s.Attributes))
	for k, v := range s.Attributes {
		attrs[k] = v
	}
	return attrs
}

func (s *DSLObjectState) GetKeyPoints() []types.KeyPoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.KeyPoints
}

func (s *DSLObjectState) SetLastSeen(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastSeen = t
}

func (s *DSLObjectState) SetDisappearing(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.IsDisappearing = v
}

func (s *DSLObjectState) GetKeypointHeightRatio() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	kps := s.KeyPoints
	if len(kps) < 17 {
		return 0
	}
	leftShoulder := kps[5]
	rightShoulder := kps[6]
	leftHip := kps[11]
	rightHip := kps[12]
	leftAnkle := kps[15]
	rightAnkle := kps[16]
	shoulderY := float64(leftShoulder.Y+rightShoulder.Y) / 2.0
	hipY := float64(leftHip.Y+rightHip.Y) / 2.0
	ankleY := float64(leftAnkle.Y+rightAnkle.Y) / 2.0
	torsoHeight := hipY - shoulderY
	if torsoHeight <= 0 {
		return 0
	}
	fullHeight := ankleY - shoulderY
	if fullHeight <= 0 {
		return 0
	}
	return torsoHeight / fullHeight
}

func (s *DSLObjectState) GetBodyAngle() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	kps := s.KeyPoints
	if len(kps) < 17 {
		return 0
	}
	leftShoulder := kps[5]
	rightShoulder := kps[6]
	leftHip := kps[11]
	rightHip := kps[12]
	shoulderCX := float64(leftShoulder.X+rightShoulder.X) / 2.0
	shoulderCY := float64(leftShoulder.Y+rightShoulder.Y) / 2.0
	hipCX := float64(leftHip.X+rightHip.X) / 2.0
	hipCY := float64(leftHip.Y+rightHip.Y) / 2.0
	dx := hipCX - shoulderCX
	dy := hipCY - shoulderCY
	if dy == 0 && dx == 0 {
		return 0
	}
	angle := math.Atan2(math.Abs(dx), math.Abs(dy)) * 180.0 / math.Pi
	return angle
}

func (s *DSLObjectState) GetHasPrevPos() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.HasPrevPos
}

func (s *DSLObjectState) GetPrevCenterX() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.PrevCenterX
}

func (s *DSLObjectState) GetPrevCenterY() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.PrevCenterY
}

func (s *DSLObjectState) GetCenterX() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CenterX
}

func (s *DSLObjectState) GetCenterY() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CenterY
}
