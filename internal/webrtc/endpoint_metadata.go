package webrtc

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
)

// CornerMetadata OBB 旋转框顶点（归一化坐标，与 x1y1x2y2 同约定 ∈ [0,1]）。
type CornerMetadata struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// DetectionMetadata WebRTC 检测元数据结构。
type DetectionMetadata struct {
	X1          float64          `json:"x1"`
	Y1          float64          `json:"y1"`
	X2          float64          `json:"x2"`
	Y2          float64          `json:"y2"`
	Conf        float64          `json:"conf"`
	Cls         int              `json:"cls"`
	ClsName     string           `json:"clsName"`
	ID          int              `json:"id"`
	IsLive      bool             `json:"isLive"`
	Mask        any              `json:"mask"`
	ScenarioIDs []string         `json:"scenarioIds,omitempty"`
	Corners     []CornerMetadata `json:"corners,omitempty"` // OBB 旋转框四顶点（仅 obb 任务非空）
}

// EventObject 事件对象元数据。
type EventObject struct {
	ID   int       `json:"id"`
	Cls  int       `json:"cls"`
	BBox []float64 `json:"bbox"`
}

// EventMetadata 事件元数据结构。
type EventMetadata struct {
	EventID     string         `json:"eventId"`
	Type        string         `json:"type"`
	ChannelID   string         `json:"channelId"`
	Timestamp   float64        `json:"timestamp"`
	PolygonID   string         `json:"polygonId"`
	PolygonName string         `json:"polygonName"`
	Priority    string         `json:"priority,omitempty"`
	Object      EventObject    `json:"object"`
	Extra       map[string]any `json:"extra"`
	ScenarioID  string         `json:"scenarioId,omitempty"`
}

// ScenarioInfo 场景元数据结构。
type ScenarioInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StageDataSnapshot 帧级结构化数据快照（按 DataKey 索引）。
// 仅携带 manifest.ui.video 声明的 data_key，避免全量下传。
// values 的 key = stage_data_keys.go 常量字符串值，value = 对应结构（见方案 5.3 per-key 结构对照表）。
type StageDataSnapshot struct {
	FrameID int64          `json:"frameId"`
	Values  map[string]any `json:"values"`
}

// FrameMetadata 帧级元数据（发送到前端）。
type FrameMetadata struct {
	Version         string              `json:"version"`
	ChannelID       string              `json:"channelId"`
	FrameID         int64               `json:"frameId"`
	Ts              float64             `json:"ts"`
	ServerTs        float64             `json:"serverTs"`
	StreamPTS       float64             `json:"streamPts"`
	FPS             float64             `json:"fps"`
	DetectTime      float64             `json:"detectTime"`
	Objects         []DetectionMetadata `json:"objects"`
	Events          []EventMetadata     `json:"events"`
	ActiveScenarios []ScenarioInfo      `json:"activeScenarios"`
	// StageData v2.1：结构化数据下行通道（client/mixed overlay 数据来源）。
	// omitempty：无 ui.video 声明时不产生任何带宽与解析成本，保证无回归。
	StageData *StageDataSnapshot `json:"stageData,omitempty"`
}

// stageDataBudgetBytes 单条 FrameMetadata 序列化后的软上限（DataChannel / SCTP）。
const stageDataBudgetBytes = 16 * 1024

// metadataSender 从 MetadataQueue 读取推理结果并通过 DataChannel 发送元数据。
func (pc *PeerConnection) metadataSender() {
	defer pc.wg.Done()

	for {
		select {
		case <-pc.ctx.Done():
			return
		case result, ok := <-pc.MetadataQueue:
			if !ok {
				return
			}
			metadata := pc.buildFrameMetadata(result)
			// v2.1：含 StageData 时按 16KB 预算裁剪；不含时等价于直接 Marshal。
			data, err := enforceStageDataBudget(&metadata)
			if err != nil {
				continue
			}

			pc.mu.Lock()
			if pc.DataChannel != nil && pc.DataChannel.ReadyState() == webrtc.DataChannelStateOpen {
				_ = pc.DataChannel.SendText(string(data))
			}
			pc.mu.Unlock()
		}
	}
}

// buildFrameMetadata 将推理结果转换为帧元数据（供 DataChannel 发送）。
func (pc *PeerConnection) buildFrameMetadata(result *types.InferenceResult) FrameMetadata {
	objects := make([]DetectionMetadata, 0, len(result.Detections))
	frameW := float64(result.FrameWidth)
	frameH := float64(result.FrameHeight)
	if frameW == 0 {
		frameW = 640
	}
	if frameH == 0 {
		frameH = 480
	}

	for i, det := range result.Detections {
		trackID := det.TrackID
		if trackID == 0 {
			trackID = i + 1
		}

		x1 := float64(det.Box.Min.X) / frameW
		y1 := float64(det.Box.Min.Y) / frameH
		x2 := float64(det.Box.Max.X) / frameW
		y2 := float64(det.Box.Max.Y) / frameH

		meta := DetectionMetadata{
			X1:          roundFloat(x1, 3),
			Y1:          roundFloat(y1, 3),
			X2:          roundFloat(x2, 3),
			Y2:          roundFloat(y2, 3),
			Conf:        roundFloat(float64(det.Score), 2),
			Cls:         det.ClassID,
			ClsName:     det.ClassName,
			ID:          trackID,
			IsLive:      det.IsLive,
			Mask:        nil,
			ScenarioIDs: det.ScenarioIDs,
		}
		// OBB 旋转框顶点归一化透传（与 x1y1x2y2 同约定 ∈ [0,1]；非 obb 任务 Corners 为空不产生 JSON 字段）
		if len(det.Corners) > 0 {
			cs := make([]CornerMetadata, len(det.Corners))
			for j, c := range det.Corners {
				cs[j] = CornerMetadata{
					X: roundFloat(float64(c.X)/frameW, 3),
					Y: roundFloat(float64(c.Y)/frameH, 3),
				}
			}
			meta.Corners = cs
		}
		objects = append(objects, meta)
	}

	events := make([]EventMetadata, 0, len(result.Events))
	for _, e := range result.Events {
		frameW := float64(result.FrameWidth)
		frameH := float64(result.FrameHeight)
		if frameW == 0 {
			frameW = 640
		}
		if frameH == 0 {
			frameH = 480
		}

		evt := EventMetadata{
			// M19: 使用 strconv 替代 fmt.Sprintf，避免反射开销
			EventID:     e.EventType + "_" + result.ChannelID + "_" + strconv.FormatInt(time.Now().UnixNano()/1e6, 10),
			Type:        e.EventType,
			ChannelID:   result.ChannelID,
			Timestamp:   float64(e.Timestamp.UnixNano()) / 1e9,
			PolygonID:   "",
			PolygonName: "",
			Priority:    e.Priority,
			Extra:       e.Attributes,
			ScenarioID:  e.ScenarioID,
		}

		if e.ROI != nil {
			evt.PolygonID = e.ROI.ID
			evt.PolygonName = e.ROI.Name
		} else {
			// M19: 降级为 Debugw，避免每事件都走 Infow 热路径
			logger.Debugw("buildFrameMetadata: event ROI is nil, PolygonID will be empty",
				"eventType", e.EventType,
				"channelID", result.ChannelID,
			)
		}

		if e.Detection != nil {
			x1 := float64(e.Detection.Box.Min.X) / frameW
			y1 := float64(e.Detection.Box.Min.Y) / frameH
			x2 := float64(e.Detection.Box.Max.X) / frameW
			y2 := float64(e.Detection.Box.Max.Y) / frameH
			evt.Object = EventObject{
				ID:   e.Detection.TrackID,
				Cls:  e.Detection.ClassID,
				BBox: []float64{roundFloat(x1, 3), roundFloat(y1, 3), roundFloat(x2, 3), roundFloat(y2, 3)},
			}
			// M19: 使用 strconv 替代 fmt.Sprintf
			evt.EventID = e.EventType + "_" + result.ChannelID + "_" + strconv.Itoa(e.Detection.TrackID) + "_" + strconv.FormatInt(time.Now().UnixNano()/1e6, 10)
		}

		events = append(events, evt)
	}

	activeScenarios := make([]ScenarioInfo, 0, len(result.ActiveScenarios))
	for _, s := range result.ActiveScenarios {
		activeScenarios = append(activeScenarios, ScenarioInfo{
			ID:   s.ID,
			Name: s.Name,
		})
	}

	// v2.1：结构化数据下行快照。仅当 Pipeline 执行器填充了 result.StageData 时携带。
	// 带宽预算由 enforceStageDataBudget 在发送前裁剪（见 metadataSender）。
	var stageData *StageDataSnapshot
	if len(result.StageData) > 0 {
		values := make(map[string]any, len(result.StageData))
		for k, v := range result.StageData {
			values[k] = v
		}
		stageData = &StageDataSnapshot{
			FrameID: result.FrameID,
			Values:  values,
		}
	}

	return FrameMetadata{
		Version:         "1.0",
		ChannelID:       result.ChannelID,
		FrameID:         result.FrameID,
		Ts:              float64(result.Timestamp.UnixNano()) / 1e9,
		ServerTs:        float64(time.Now().UnixNano()) / 1e9,
		StreamPTS:       float64(result.StreamPTS.Microseconds()) / 1e6,
		FPS:             roundFloat(result.FPS, 2),
		DetectTime:      roundFloat(float64(result.ProcessTime.Microseconds())/1000.0, 2),
		Objects:         objects,
		Events:          events,
		ActiveScenarios: activeScenarios,
		StageData:       stageData,
	}
}

// enforceStageDataBudget 裁剪 FrameMetadata.StageData 以满足 16KB 带宽预算。
// 策略：序列化整条 metadata；若超限且存在 StageData，按 value 序列化体积降序逐个剔除 key，
// 直至达标或 StageData 清空；清空后仍超限则置 nil（降级为无 stageData，前端按缺数隐藏 overlay）。
// 返回最终可发送的字节切片。日志降级为 Debugw 避免热路径噪音。
func enforceStageDataBudget(metadata *FrameMetadata) ([]byte, error) {
	data, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	if len(data) <= stageDataBudgetBytes || metadata.StageData == nil {
		return data, nil
	}

	// 按 value 体积降序排列 key
	type kv struct {
		key string
		sz  int
	}
	items := make([]kv, 0, len(metadata.StageData.Values))
	for k, v := range metadata.StageData.Values {
		s, e := json.Marshal(v)
		if e == nil {
			items = append(items, kv{k, len(s)})
		}
	}
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].sz > items[j-1].sz; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}

	dropped := 0
	for _, it := range items {
		if len(data) <= stageDataBudgetBytes {
			break
		}
		delete(metadata.StageData.Values, it.key)
		dropped++
		data, err = json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
	}

	// 仍超限：整体丢弃 StageData
	if len(data) > stageDataBudgetBytes {
		metadata.StageData = nil
		data, err = json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
		logger.Debugw("stage_data budget exceeded, dropped stageData entirely",
			"channelID", metadata.ChannelID,
			"frameId", metadata.FrameID,
			"droppedKeys", dropped,
			"finalBytes", len(data),
		)
	} else if dropped > 0 {
		logger.Debugw("stage_data budget trimmed",
			"channelID", metadata.ChannelID,
			"frameId", metadata.FrameID,
			"droppedKeys", dropped,
			"finalBytes", len(data),
		)
	}
	return data, nil
}

// roundFloat 将浮点数四舍五入到指定精度。
func roundFloat(val float64, precision int) float64 {
	multiplier := 1.0
	for i := 0; i < precision; i++ {
		multiplier *= 10
	}
	return float64(int(val*multiplier+0.5)) / multiplier
}
