package tracker

import (
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// Track 轨迹接口 — 只暴露只读信息
// 不同算法的 Tracklet 实现此接口，私有字段不暴露
type Track interface {
	ID() int
	ClassID() int
	Box() BoundingBox
	State() TrackState
	Age() int
	Hits() int
	ConsecutiveHits() int
	TimeSinceUpdate() int
	LastPTS() time.Duration
}

// BaseTrack 提供所有算法共享的公共字段和默认实现
// 算法特定的 Tracklet 内嵌 BaseTrack，再添加私有字段
type BaseTrack struct {
	trackID      int
	classID      int
	box          BoundingBox
	state        TrackState
	frameID      int
	startFrameID int
	trackletLen  int // consecutive hits
	age          int
	lastPTS      time.Duration
	lastSeenTime time.Time // 绝对时间戳，用于预测框 LastSeen
	score        float32
	keyPoints    []types.KeyPoint
	lastDetBox   BoundingBox
}

// 接口实现

func (t *BaseTrack) ID() int                 { return t.trackID }
func (t *BaseTrack) ClassID() int            { return t.classID }
func (t *BaseTrack) Box() BoundingBox        { return t.box }
func (t *BaseTrack) State() TrackState       { return t.state }
func (t *BaseTrack) Age() int                { return t.age }
func (t *BaseTrack) Hits() int               { return t.trackletLen }
func (t *BaseTrack) ConsecutiveHits() int    { return t.trackletLen }
func (t *BaseTrack) TimeSinceUpdate() int    { return t.age }
func (t *BaseTrack) LastPTS() time.Duration  { return t.lastPTS }
func (t *BaseTrack) LastSeenTime() time.Time { return t.lastSeenTime }
func (t *BaseTrack) Score() float32          { return t.score }

// SetState 设置轨迹状态
func (t *BaseTrack) SetState(s TrackState) { t.state = s }

// MarkLost 标记为丢失
func (t *BaseTrack) MarkLost() { t.state = TrackLost }

// MarkRemoved 标记为已移除
func (t *BaseTrack) MarkRemoved() { t.state = TrackRemoved }

// TrackInfo 调试信息 — 用于 TrackerSnapshot
type TrackInfo struct {
	ID              int
	ClassID         int
	Box             BoundingBox
	State           TrackState
	Age             int
	Hits            int
	ConsecutiveHits int
	TimeSinceUpdate int
	LastPTS         time.Duration
	LastSeen        time.Time
	Score           float32
	VX              float64
	VY              float64
}

// ToTrackInfo 从 Track 接口提取调试信息
func ToTrackInfo(t Track) TrackInfo {
	return TrackInfo{
		ID:              t.ID(),
		ClassID:         t.ClassID(),
		Box:             t.Box(),
		State:           t.State(),
		Age:             t.Age(),
		Hits:            t.Hits(),
		ConsecutiveHits: t.ConsecutiveHits(),
		TimeSinceUpdate: t.TimeSinceUpdate(),
		LastPTS:         t.LastPTS(),
	}
}
