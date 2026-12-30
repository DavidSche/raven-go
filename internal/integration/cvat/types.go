package cvat

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// AnnotateStatus — 标注任务状态
type AnnotateStatus string

const (
	AnnotateStatusPending    AnnotateStatus = "pending"
	AnnotateStatusRunning    AnnotateStatus = "running"
	AnnotateStatusCancelling AnnotateStatus = "cancelling"
	AnnotateStatusCancelled  AnnotateStatus = "cancelled"
	AnnotateStatusCompleted  AnnotateStatus = "completed"
	AnnotateStatusFailed     AnnotateStatus = "failed"
)

// CleanupPolicy — 增量标注策略
type CleanupPolicy string

const (
	CleanupAppend      CleanupPolicy = "append"       // 追加：不删除任何已有标注
	CleanupReplaceAuto CleanupPolicy = "replace_auto" // 删除旧 AI 标注，保留人工标注，写入新 AI 标注（默认）
	CleanupReplaceAll  CleanupPolicy = "replace_all"  // 删除所有已有标注，写入新 AI 标注
)

// AnnotateRequest — 标注请求
type AnnotateRequest struct {
	ProjectID  int  `json:"project_id"`
	TaskID     int  `json:"task_id"`
	JobID      *int `json:"job_id,omitempty"`
	StartFrame *int `json:"start_frame,omitempty"`
	StopFrame  *int `json:"stop_frame,omitempty"`

	Threshold      float64       `json:"threshold,omitempty"`         // 置信度阈值（默认 0.5）
	Cleanup        CleanupPolicy `json:"cleanup,omitempty"`           // 增量策略（默认 replace_auto）
	ModelKey       string        `json:"model_key,omitempty"`         // 推理模型标识
	ConvMaskToPoly bool          `json:"conv_mask_to_poly,omitempty"` // 分割掩码转多边形
}

// AnnotateHandle — 标注任务句柄
type AnnotateHandle struct {
	ID        string         `json:"id"`
	Status    AnnotateStatus `json:"status"`
	Progress  int            `json:"progress"` // 已处理帧数
	Total     int            `json:"total"`    // 总帧数
	JobID     *int           `json:"job_id,omitempty"`
	TaskID    int            `json:"task_id"`
	StartedAt time.Time      `json:"started_at"`
	EndedAt   *time.Time     `json:"ended_at,omitempty"`
	Error     string         `json:"error,omitempty"`

	cancel context.CancelFunc
	done   chan struct{} // 终态通知 channel（供 runAnnotateTask 替代轮询，M15）
	mu     sync.Mutex
	once   sync.Once // 确保 done channel 只关闭一次
}

func (h *AnnotateHandle) setStatus(s AnnotateStatus) {
	h.mu.Lock()
	h.Status = s
	if s == AnnotateStatusCompleted || s == AnnotateStatusCancelled || s == AnnotateStatusFailed {
		now := time.Now()
		h.EndedAt = &now
		h.mu.Unlock()
		// 通知等待方（runAnnotateTask）任务已完成，替代轮询
		h.once.Do(func() {
			close(h.done)
		})
		return
	}
	h.mu.Unlock()
}

func (h *AnnotateHandle) getStatus() AnnotateStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Status
}

func (h *AnnotateHandle) addProgress(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Progress += n
}

// MarshalJSON 加锁快照序列化（规范 §17）：句柄导出字段（Status/Progress/EndedAt
// 等）由 runAnnotateJob/Task goroutine 并发写，而 gin 响应渲染与 BoltStore 持久化
// 直接 marshal 句柄指针——默认反射序列化无锁读，-race 实测报写读竞争。
// 注意：不能 alias 浅拷贝整体结构体——拷贝含 mu/once/done 会复制锁与 Once 内部
// 状态（与 once.Do 的原子 CAS 构成新竞争）；必须逐字段提取导出字段。
// 新增导出字段时须同步维护 annotateHandleJSON（注释锚点：字段清单）。
func (h *AnnotateHandle) MarshalJSON() ([]byte, error) {
	h.mu.Lock()
	snap := annotateHandleJSON{
		ID:        h.ID,
		Status:    h.Status,
		Progress:  h.Progress,
		Total:     h.Total,
		JobID:     h.JobID,
		TaskID:    h.TaskID,
		StartedAt: h.StartedAt,
		EndedAt:   h.EndedAt,
		Error:     h.Error,
	}
	h.mu.Unlock()
	return json.Marshal(snap)
}

// annotateHandleJSON — AnnotateHandle 的序列化快照（仅导出字段，无锁/Once 拷贝）
type annotateHandleJSON struct {
	ID        string         `json:"id"`
	Status    AnnotateStatus `json:"status"`
	Progress  int            `json:"progress"`
	Total     int            `json:"total"`
	JobID     *int           `json:"job_id,omitempty"`
	TaskID    int            `json:"task_id"`
	StartedAt time.Time      `json:"started_at"`
	EndedAt   *time.Time     `json:"ended_at,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// AnnotateCheckpoint — 标注检查点（持久化，支持断点续传）
type AnnotateCheckpoint struct {
	HandleID           string         `json:"handle_id"`
	JobID              int            `json:"job_id"`
	TaskID             int            `json:"task_id"`
	StartFrame         int            `json:"start_frame"`
	StopFrame          int            `json:"stop_frame"`
	LastCompletedFrame int            `json:"last_completed_frame"`
	TotalFrames        int            `json:"total_frames"`
	Status             AnnotateStatus `json:"status"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// AnnotateFilter — 标注任务查询过滤
type AnnotateFilter struct {
	Status AnnotateStatus `json:"status,omitempty"`
	TaskID int            `json:"task_id,omitempty"`
	JobID  int            `json:"job_id,omitempty"`
}

// ============================================================
// CVAT REST API 数据模型
// ============================================================

// ShapeType — CVAT 标注形状类型
type ShapeType string

const (
	ShapeTypeRectangle ShapeType = "rectangle"
	ShapeTypePolygon   ShapeType = "polygon"
	ShapeTypePolyline  ShapeType = "polyline"
	ShapeTypePoints    ShapeType = "points"
	ShapeTypeEllipse   ShapeType = "ellipse"
	ShapeTypeCuboid    ShapeType = "cuboid"
	ShapeTypeMask      ShapeType = "mask"
	ShapeTypeSkeleton  ShapeType = "skeleton"
)

// LabeledShape — CVAT 标注形状
type LabeledShape struct {
	Type       ShapeType         `json:"type"`
	LabelID    int               `json:"label_id"`
	Frame      int               `json:"frame"`
	Points     []float64         `json:"points"` // [x1,y1,x2,y2,...] 像素坐标
	Occluded   bool              `json:"occluded"`
	Group      int               `json:"group"`
	Source     string            `json:"source"` // "auto" | "manual"
	Attributes []AttrVal         `json:"attributes,omitempty"`
	ZOrder     int               `json:"z_order"`
	RLE        *RLEMask          `json:"rle,omitempty"`      // mask 类型的 RLE 编码数据
	Elements   []SubLabeledShape `json:"elements,omitempty"` // skeleton 类型的子形状
}

// RLEMask — CVAT mask 类型的 RLE 编码
type RLEMask struct {
	Left   int   `json:"left"`
	Top    int   `json:"top"`
	Right  int   `json:"right"`
	Bottom int   `json:"bottom"`
	Data   []int `json:"rle"` // RLE 编码：交替的背景和前景像素计数
}

// SubLabeledShape — skeleton 类型的子形状（关键点）
type SubLabeledShape struct {
	Type       ShapeType `json:"type"`
	LabelID    int       `json:"label_id"`
	Frame      int       `json:"frame"`
	Points     []float64 `json:"points"`
	Occluded   bool      `json:"occluded"`
	Group      int       `json:"group"`
	Source     string    `json:"source"`
	Outside    bool      `json:"outside,omitempty"`
	ZOrder     int       `json:"z_order"`
	Attributes []AttrVal `json:"attributes,omitempty"`
}

// AttrVal — 标注属性值
type AttrVal struct {
	SpecID int    `json:"spec_id"`
	Value  string `json:"value"`
}

// LabeledData — CVAT 标注数据（GET/PATCH 请求体）
type LabeledData struct {
	Shapes  []LabeledShape `json:"shapes"`
	Tags    []LabeledTag   `json:"tags,omitempty"`
	Tracks  []LabeledTrack `json:"tracks,omitempty"`
	Version int            `json:"version"`
}

// LabeledTag — CVAT 标签标注
type LabeledTag struct {
	LabelID    int       `json:"label_id"`
	Frame      int       `json:"frame"`
	Group      int       `json:"group"`
	Source     string    `json:"source"`
	Attributes []AttrVal `json:"attributes,omitempty"`
}

// LabeledTrack — CVAT 跟踪标注
type LabeledTrack struct {
	LabelID    int          `json:"label_id"`
	Group      int          `json:"group"`
	Source     string       `json:"source"`
	Shapes     []TrackShape `json:"shapes"`
	Attributes []AttrVal    `json:"attributes,omitempty"`
}

// TrackShape — 跟踪中的帧形状
type TrackShape struct {
	Type     ShapeType `json:"type"`
	Frame    int       `json:"frame"`
	Points   []float64 `json:"points"`
	Occluded bool      `json:"occluded"`
	Outside  bool      `json:"outside"`
	ZOrder   int       `json:"z_order"`
}

// ============================================================
// CVAT 资源模型
// ============================================================

// Project — CVAT 项目
type Project struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Labels      any    `json:"labels"` // CVAT v2.68 返回 LabelsSummary{url:...}，不直接包含标签列表
	CreatedDate string `json:"created_date"`
	UpdatedDate string `json:"updated_date"`
}

// Task — CVAT 任务
type Task struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	ProjectID   int     `json:"project_id"`
	Size        int     `json:"size"` // 总帧数
	StartFrame  int     `json:"start_frame"`
	StopFrame   int     `json:"stop_frame"`
	Labels      any     `json:"labels"` // CVAT v2.68 返回 LabelsSummary{url:...}，不直接包含标签列表
	Jobs        JobList `json:"jobs"`
	CreatedDate string  `json:"created_date"`
	UpdatedDate string  `json:"updated_date"`
}

// JobList — Job 列表（分页）
type JobList struct {
	Count   int   `json:"count"`
	Results []Job `json:"results"`
}

// ProjectList — Project 列表（分页）
type ProjectList struct {
	Count   int       `json:"count"`
	Results []Project `json:"results"`
}

// TaskList — Task 列表（分页）
type TaskList struct {
	Count   int    `json:"count"`
	Results []Task `json:"results"`
}

// Job — CVAT Job
type Job struct {
	ID         int `json:"id"`
	TaskID     int `json:"task_id"`
	StartFrame int `json:"start_frame"`
	StopFrame  int `json:"stop_frame"`
}

// Label — CVAT 标签定义
type Label struct {
	ID         int              `json:"id"`
	Name       string           `json:"name"`
	Color      string           `json:"color"`
	Type       json.RawMessage  `json:"type,omitempty"` // CVAT v2.68 中可能是 string 或 null
	SVG        string           `json:"svg,omitempty"`
	Sublabels  []Label          `json:"sublabels,omitempty"`
	Attributes []LabelAttribute `json:"attributes,omitempty"`
	HasParent  bool             `json:"has_parent,omitempty"`
	ParentID   *int             `json:"parent_id,omitempty"`
	ProjectID  int              `json:"project_id"`
	TaskID     *int             `json:"task_id,omitempty"`
}

// PaginatedLabelList — 标签列表（分页）
type PaginatedLabelList struct {
	Count   int     `json:"count"`
	Results []Label `json:"results"`
}

// LabelAttribute — 标签属性定义
type LabelAttribute struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Mutable   bool     `json:"mutable"`
	InputType string   `json:"input_type"`
	Values    []string `json:"values,omitempty"`
	Default   string   `json:"default,omitempty"`
}

// ============================================================
// Webhook 模型
// ============================================================

// WebhookPayload — CVAT Webhook 事件
type WebhookPayload struct {
	Action   string `json:"action"`   // "created" | "updated" | "deleted"
	Resource string `json:"resource"` // "annotation" | "label" | "project" | "task" | "job"
	Object   struct {
		ID        int `json:"id"`
		ProjectID int `json:"project_id,omitempty"`
		TaskID    int `json:"task_id,omitempty"`
		JobID     int `json:"job_id,omitempty"`
	} `json:"object"`
	Sender struct {
		WebhookID int `json:"webhook_id"`
	} `json:"sender"`
}

// WebhookRegistration — CVAT Webhook 注册请求
type WebhookRegistration struct {
	TargetURL string   `json:"target_url"`
	Events    []string `json:"events"` // ["create:annotation", "update:label", ...]
	IsActive  bool     `json:"is_active"`
	ProjectID *int     `json:"project_id,omitempty"`
	Secret    string   `json:"secret,omitempty"`
}

// WebhookInfo — CVAT Webhook 信息
type WebhookInfo struct {
	ID        int    `json:"id"`
	TargetURL string `json:"target_url"`
	IsActive  bool   `json:"is_active"`
}

// ============================================================
// 导出
// ============================================================

// ExportTarget 导出目标类型
type ExportTarget string

const (
	ExportTargetProject ExportTarget = "project"
	ExportTargetTask    ExportTarget = "task"
)

// ExportRequest 导出请求
type ExportRequest struct {
	Target     ExportTarget `json:"target"`
	ProjectID  int          `json:"project_id"`
	TaskID     int          `json:"task_id,omitempty"`
	Format     string       `json:"format"`      // CVAT 格式名，如 "YOLO 1.1"
	SaveImages bool         `json:"save_images"` // 是否包含图片
	Filename   string       `json:"filename,omitempty"`
}

// ExportHandle 导出句柄（纯内存，不持久化）
type ExportHandle struct {
	ID         string         `json:"id"`
	Status     AnnotateStatus `json:"status"` // 复用标注状态枚举
	Progress   int            `json:"progress"`
	Total      int            `json:"total"` // 固定为 100（百分比）
	Target     ExportTarget   `json:"target"`
	ProjectID  int            `json:"project_id"`
	TaskID     int            `json:"task_id,omitempty"`
	Format     string         `json:"format"`
	OutputPath string         `json:"output_path,omitempty"`
	StartedAt  time.Time      `json:"started_at"`
	EndedAt    *time.Time     `json:"ended_at,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// ExportFormatInfo CVAT 支持的导出格式信息
type ExportFormatInfo struct {
	Name      string `json:"name"`
	Ext       string `json:"ext"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
	Dimension string `json:"dimension"`
}

// ExportFormatListResponse 格式列表响应
type ExportFormatListResponse struct {
	Exporters []ExportFormatInfo `json:"exporters"`
}

// ExportRequestStatus CVAT 异步请求状态（内部使用）
type ExportRequestStatus struct {
	Status    string  `json:"status"` // queued/started/finished/failed
	Message   string  `json:"message"`
	Progress  float64 `json:"progress"`   // 0-1
	ResultURL string  `json:"result_url"` // 完成后的下载 URL
}
