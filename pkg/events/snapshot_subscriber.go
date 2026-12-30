package events

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
)

type SnapshotConfig struct {
	SavePath    string
	Format      string
	Quality     int
	MinPriority EventPriority
}

type SnapshotSubscriber struct {
	cfg            SnapshotConfig
	log            *zap.SugaredLogger
	subscriptionID uint64
}

func NewSnapshotSubscriber(cfg SnapshotConfig) *SnapshotSubscriber {
	if cfg.SavePath == "" {
		cfg.SavePath = "./snapshots"
	}
	if cfg.Format == "" {
		cfg.Format = "jpeg"
	}
	if cfg.Quality <= 0 {
		cfg.Quality = 85
	}
	return &SnapshotSubscriber{
		cfg: cfg,
		log: logger.With(zap.String("component", "snapshot_subscriber")),
	}
}

func (s *SnapshotSubscriber) Register(bus EventBus) {
	s.subscriptionID = bus.SubscribeWithFilter(func(event *Event) {
		if event.Attributes != nil {
			if actionType, ok := event.Attributes["action_type"]; ok && actionType == "snapshot" {
				s.Handle(event)
			}
		}
	}, PriorityFilter(s.cfg.MinPriority))
}

func (s *SnapshotSubscriber) Unregister(bus EventBus) {
	if s.subscriptionID > 0 {
		bus.Unsubscribe(s.subscriptionID)
		s.subscriptionID = 0
	}
}

type SnapshotRecord struct {
	EventType  string         `json:"event_type"`
	ChannelID  string         `json:"channel_id"`
	TrackID    int            `json:"track_id"`
	Timestamp  time.Time      `json:"timestamp"`
	Detection  *DetectionInfo `json:"detection,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

type DetectionInfo struct {
	ClassID    int     `json:"class_id"`
	ClassName  string  `json:"class_name"`
	Confidence float32 `json:"confidence"`
	TrackID    int     `json:"track_id"`
}

func (s *SnapshotSubscriber) Handle(event *Event) {
	dir := s.cfg.SavePath
	if event.Attributes != nil {
		if p, ok := event.Attributes["save_path"]; ok {
			if pStr, ok := p.(string); ok && pStr != "" {
				dir = pStr
			}
		}
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		s.log.Errorw("create snapshot dir failed", "error", err, "path", dir)
		return
	}

	record := SnapshotRecord{
		EventType:  string(event.Type),
		ChannelID:  event.ChannelID,
		TrackID:    event.TrackID,
		Timestamp:  event.Timestamp,
		Attributes: event.Attributes,
	}

	if event.Detection != nil {
		record.Detection = &DetectionInfo{
			ClassID:    event.Detection.ClassID,
			ClassName:  event.Detection.ClassName,
			Confidence: event.Detection.Score,
			TrackID:    event.Detection.TrackID,
		}
	}

	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		s.log.Errorw("marshal snapshot record failed", "error", err)
		return
	}

	filename := fmt.Sprintf("%s_%s_%d.json",
		event.ChannelID,
		event.Timestamp.Format("20060102_150405"),
		event.TrackID,
	)
	filePath := filepath.Join(dir, filename)

	if err := os.WriteFile(filePath, data, 0644); err != nil {
		s.log.Errorw("write snapshot record failed", "error", err, "path", filePath)
		return
	}

	s.log.Infow("snapshot record saved",
		"path", filePath,
		"channel", event.ChannelID,
		"eventType", event.Type,
		"trackID", event.TrackID,
	)
}
