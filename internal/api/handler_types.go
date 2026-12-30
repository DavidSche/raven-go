package api

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/pipeline"
	"github.com/DavidSche/raven-go/internal/store/model"
)

type CreateChannelRequest struct {
	ID       string                 `json:"id"`
	Source   string                 `json:"source"`
	Profile  string                 `json:"profile"`
	Pipeline *config.PipelineConfig `json:"pipeline,omitempty"`
}

type UpdateChannelRequest struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Profile string `json:"profile"`
	Status  string `json:"status"`
	Display string `json:"display"`
}

type ChannelResponse struct {
	ID             string                 `json:"id"`
	Source         string                 `json:"source"`
	Profile        string                 `json:"profile"`
	State          string                 `json:"state"`
	Health         string                 `json:"health"`
	DesiredState   string                 `json:"desired_state"`
	Online         bool                   `json:"online"`
	CreatedAt      string                 `json:"created_at"`
	UpdatedAt      string                 `json:"updated_at"`
	PipelineConfig *config.PipelineConfig `json:"pipeline,omitempty"`
	FlowGraph      json.RawMessage        `json:"flow_graph,omitempty"`
	Snapshots      []ChannelSnapshotInfo  `json:"snapshots,omitempty"`
}

type ChannelSnapshotInfo struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	URL       string `json:"url"`
}

type ModelInfo struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	ModelPath     string  `json:"model_path"`
	NumThreads    int     `json:"num_threads"`
	ConfThreshold float32 `json:"conf_threshold"`
	IOUThreshold  float32 `json:"iou_threshold"`
	MaskThreshold float32 `json:"mask_threshold"`
	InputSize     int     `json:"input_size"`
	NumClasses    int     `json:"num_classes"`
	Classes       []int   `json:"classes"`
	Half          bool    `json:"half"`
	Int8          bool    `json:"int8"` // P2: INT8 量化标记
	Segmentation  bool    `json:"segmentation"`
	Task          string  `json:"task"`
	Description   string  `json:"description"`
	Enabled       bool    `json:"enabled"`
}

type ROIRequest struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Type      string          `json:"type"`
	Points    json.RawMessage `json:"points"`
	ChannelID string          `json:"channel_id"`
}

type SetChannelROIRequest struct {
	ROI      json.RawMessage `json:"roi"`
	Polygons json.RawMessage `json:"polygons"`
}

type SetChannelLinesRequest struct {
	Lines []pipeline.LineData `json:"lines"`
}

type ChannelFlowRequest struct {
	Flow  json.RawMessage `json:"flow"`
	Graph json.RawMessage `json:"graph"`
}

type OfferResponse struct {
	Offer string `json:"offer"`
	SDP   string `json:"sdp"`
	Type  string `json:"type"`
}

type WebRTCOfferResponse struct {
	ChannelID string `json:"channel_id"`
	Offer     string `json:"offer"`
	SDP       string `json:"sdp"`
	Type      string `json:"type"`
	PcID      string `json:"pc_id"`
}

type OfferRequest struct {
	SDP       string `json:"sdp"`
	Type      string `json:"type"`
	ChannelID string `json:"channel_id"`
	PeerID    string `json:"peer_id"`
}

type ICECandidateRequest struct {
	Candidate     string  `json:"candidate"`
	SDPMLineIndex *uint16 `json:"sdpMLineIndex"`
	PeerID        string  `json:"peer_id"`
	SDPMid        string  `json:"sdpMid"`
}

type WebRTCOfferRequest struct {
	ChannelID string `json:"channel_id"`
	SDP       string `json:"sdp"`
	Type      string `json:"type"`
}
type SaveModelRequest struct {
	Key    string             `json:"key"`
	Config config.ModelConfig `json:"config"`
	Enable *bool              `json:"enable"`
}

type ToggleModelRequest struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

type UpdateModelRequest struct {
	ID            string   `json:"id"`
	Type          *string  `json:"type,omitempty"`
	ModelPath     *string  `json:"model_path,omitempty"`
	NumThreads    *int     `json:"num_threads,omitempty"`
	ConfThreshold *float32 `json:"conf_threshold,omitempty"`
	IOUThreshold  *float32 `json:"iou_threshold,omitempty"`
	MaskThreshold *float32 `json:"mask_threshold,omitempty"`
	InputSize     *int     `json:"input_size,omitempty"`
	NumClasses    *int     `json:"num_classes,omitempty"`
	Classes       []int    `json:"classes,omitempty"`
	Half          *bool    `json:"half,omitempty"`
	Int8          *bool    `json:"int8,omitempty"` // P2: INT8 量化标记
	Segmentation  *bool    `json:"segmentation,omitempty"`
	Task          *string  `json:"task,omitempty"`
	Description   *string  `json:"description,omitempty"`
}

// RegisterModelRequest raven-trainer 训练完成后注册 ONNX 模型到推理平台的请求体。
//
// 契约对应 raven-trainer.integration.raven_go.register_model_to_platform()：
//   - model_key:  模型唯一键（作为 ModelRecord.ID）
//   - model_name: 模型显示名（写入 description）
//   - model_path: ONNX 模型文件绝对路径
//   - task:       任务类型 detect/segment/pose/obb/classify/depth
//   - project:    训练项目名（写入 description 后缀）
//   - quantization: {half: bool, int8: bool}
//   - metrics:    训练指标（mAP/loss 等，写入 description）
type RegisterModelRequest struct {
	ModelKey     string             `json:"model_key" binding:"required"`
	ModelName    string             `json:"model_name"`
	ModelPath    string             `json:"model_path" binding:"required"`
	Task         string             `json:"task"`
	Project      string             `json:"project"`
	Quantization map[string]bool    `json:"quantization,omitempty"`
	Metrics      map[string]float64 `json:"metrics,omitempty"`
}

type CreateSubscriberRequest struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Enabled    *bool          `json:"enabled"`
	Config     map[string]any `json:"config"`
	EventTypes []string       `json:"event_types"`
	Channels   []string       `json:"channels"`
}

type SaveAIConfigRequest struct {
	// 启用 CUDA GPU 加速推理（与 use_coreml 运行时互斥，后写者生效）
	UseCUDA *bool `json:"use_cuda"`
	// 启用 CoreML 加速推理（macOS GPU/ANE；与 use_cuda 运行时互斥，后写者生效）
	UseCoreML *bool `json:"use_coreml"`
	// ONNX Runtime 动态库路径（空串表示不修改）
	OnnxLibPath string `json:"onnx_lib_path"`
	// 模型目录（nil 表示不修改）
	ModelsDir *string `json:"models_dir"`
	// 模型自动同步开关
	AutoSync *bool `json:"auto_sync"`
}

// AIConfigData GET /api/v1/ai-config 响应 data 体：AI 全局配置回传。
type AIConfigData struct {
	// 启用 CUDA GPU 加速推理（与 use_coreml 运行时互斥，后写者生效）
	UseCUDA bool `json:"use_cuda"`
	// 启用 CoreML 加速推理（macOS GPU/ANE；与 use_cuda 运行时互斥，后写者生效）
	UseCoreML bool `json:"use_coreml"`
	// ONNX Runtime 动态库路径
	OnnxLibPath string `json:"onnx_lib_path"`
	// 模型注册目录
	ModelsDir string `json:"models_dir"`
	// 模型自动同步开关（空库缺省 true）
	AutoSync bool `json:"auto_sync"`
}

// AIConfigSaveResult POST /api/v1/ai-config 响应 data 体：保存后回读配置 + 重启标记。
type AIConfigSaveResult struct {
	AIConfigData
	// 本次请求有字段变更，需重启服务生效
	RestartRequired bool `json:"restart_required"`
}

type SaveProfileRequest struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	ModelKey    string             `json:"model_key"`
	TargetFPS   *int               `json:"target_fps"`
	Version     int                `json:"version"`
	Pipeline    *model.PipelineDef `json:"pipeline"`
	// PipelineDAG Manifest v2.0 canonical DAG（原始 JSON，后端 Validate + 派生线性 pipeline）
	PipelineDAG *json.RawMessage `json:"pipeline_dag"`
	DSLRules    []any            `json:"dsl_rules"`
	Graph       string           `json:"graph"`
}

func convertROIPolygonsToAssets(polygons []pipeline.ROIPolygonData) []pipeline.SpatialAssetDef {
	assets := make([]pipeline.SpatialAssetDef, 0, len(polygons))
	for _, p := range polygons {
		asset := pipeline.SpatialAssetDef{
			Name:   p.Name,
			Type:   p.Type,
			Points: convertPoints(p.Points),
		}
		assets = append(assets, asset)
	}
	return assets
}

func convertPoints(points [][]float64) []pipeline.SpatialAssetPoint {
	result := make([]pipeline.SpatialAssetPoint, len(points))
	for i, pt := range points {
		if len(pt) >= 2 {
			result[i] = pipeline.SpatialAssetPoint{X: pt[0], Y: pt[1]}
		}
	}
	return result
}

// generatePeerID 生成 WebRTC peer ID
func generatePeerID() string {
	return uuid.New().String()
}
