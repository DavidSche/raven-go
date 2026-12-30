package labelstudio

import (
	"encoding/json"
	"time"
)

type Task struct {
	ID          any            `json:"id"`
	Data        map[string]any `json:"data"`
	Annotations []any          `json:"annotations,omitempty"`
	Predictions []any          `json:"predictions,omitempty"`
}

type PredictionResultItem struct {
	ID             string  `json:"id"`
	FromName       string  `json:"from_name"`
	ToName         string  `json:"to_name"`
	Type           string  `json:"type"`
	Value          any     `json:"value"`
	Score          float32 `json:"score,omitempty"`
	OriginalWidth  int     `json:"original_width,omitempty"`
	OriginalHeight int     `json:"original_height,omitempty"`
	ImageRotation  float64 `json:"image_rotation,omitempty"`
}

type Prediction struct {
	ModelVersion string                 `json:"model_version"`
	Score        float32                `json:"score"`
	Result       []PredictionResultItem `json:"result"`
}

type PredictResponse struct {
	Results []Prediction `json:"results"`
}

type PredictRequest struct {
	Tasks        []Task          `json:"tasks"`
	Project      string          `json:"project"`
	LabelConfig  string          `json:"label_config"`
	ModelVersion string          `json:"model_version,omitempty"`
	Params       json.RawMessage `json:"params,omitempty"`
}

type SetupRequest struct {
	Project       string          `json:"project"`
	Schema        string          `json:"schema"`
	Title         string          `json:"title,omitempty"`
	URL           string          `json:"url,omitempty"`
	AuthMethod    string          `json:"auth_method,omitempty"`
	ExtraParams   json.RawMessage `json:"extra_params,omitempty"`
	IsInteractive bool            `json:"is_interactive,omitempty"`
}

func (r *SetupRequest) ExtraParamsAsMap() map[string]any {
	if len(r.ExtraParams) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(r.ExtraParams, &m); err == nil {
		return m
	}
	return nil
}

type SetupResponse struct {
	ModelVersion string `json:"model_version"`
}

type WebhookProject struct {
	ID          any    `json:"id"`
	Title       string `json:"title"`
	LabelConfig string `json:"label_config,omitempty"`
}

type WebhookPayload struct {
	Action  string         `json:"action"`
	Project WebhookProject `json:"project"`
}

type HealthResponse struct {
	Status     string `json:"status"`
	ModelClass string `json:"model_class,omitempty"`
}

// ============================================================
// 项目/任务浏览（LS REST API）
// ============================================================

// LSProject — Label Studio 项目
type LSProject struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	LabelConfig string `json:"label_config,omitempty"`
	TaskNumber  int    `json:"task_number,omitempty"`
	Config      string `json:"config,omitempty"`
}

type LSProjectList struct {
	Results []LSProject `json:"results"`
	Count   int         `json:"count"`
	Next    string      `json:"next,omitempty"`
}

// LSTask — Label Studio 任务（简化版）
type LSTask struct {
	ID          int            `json:"id"`
	ProjectID   int            `json:"project_id,omitempty"`
	Data        map[string]any `json:"data"`
	Annotations []LSAnnotation `json:"annotations,omitempty"`
	Predictions []any          `json:"predictions,omitempty"`
	UpdatedAt   string         `json:"updated_at,omitempty"`
}

type LSTaskList struct {
	Results []LSTask `json:"results"`
	Count   int      `json:"count"`
	Next    string   `json:"next,omitempty"`
}

type LSAnnotation struct {
	ID          int   `json:"id"`
	Result      []any `json:"result,omitempty"`
	Completed   bool  `json:"completed"`
	WasCanceled bool  `json:"was_cancelled,omitempty"`
}

// ============================================================
// 异步标注句柄
// ============================================================

type LSAnnotateStatus string

const (
	LSAnnotatePending    LSAnnotateStatus = "pending"
	LSAnnotateRunning    LSAnnotateStatus = "running"
	LSAnnotateCancelling LSAnnotateStatus = "cancelling"
	LSAnnotateCancelled  LSAnnotateStatus = "cancelled"
	LSAnnotateCompleted  LSAnnotateStatus = "completed"
	LSAnnotateFailed     LSAnnotateStatus = "failed"
)

type LSAnnotateRequest struct {
	ProjectID    int    `json:"project_id"`
	ModelKey     string `json:"model_key,omitempty"`
	ModelVersion string `json:"model_version,omitempty"`
	BatchSize    int    `json:"batch_size,omitempty"`
	SkipLabeled  bool   `json:"skip_labeled,omitempty"`
	AutoAccept   bool   `json:"auto_accept,omitempty"`
}

type LSAnnotateHandle struct {
	ID        string           `json:"id"`
	Status    LSAnnotateStatus `json:"status"`
	Progress  int              `json:"progress"`
	Total     int              `json:"total"`
	ProjectID int              `json:"project_id"`
	StartedAt time.Time        `json:"started_at"`
	EndedAt   *time.Time       `json:"ended_at,omitempty"`
	Error     string           `json:"error,omitempty"`
}

// ============================================================
// 异步导出句柄
// ============================================================

type LSExportFormat string

const (
	LSExportYOLO LSExportFormat = "yolo"
	LSExportJSON LSExportFormat = "json"
	LSExportCOCO LSExportFormat = "coco"
)

type LSExportRequest struct {
	ProjectID  int            `json:"project_id"`
	Format     LSExportFormat `json:"format"`
	OutputDir  string         `json:"output_dir,omitempty"`
	TrainSplit float64        `json:"train_split,omitempty"`
}

type LSExportHandle struct {
	ID         string           `json:"id"`
	Status     LSAnnotateStatus `json:"status"`
	Progress   int              `json:"progress"`
	Total      int              `json:"total"`
	ProjectID  int              `json:"project_id"`
	Format     LSExportFormat   `json:"format"`
	OutputPath string           `json:"output_path,omitempty"`
	StartedAt  time.Time        `json:"started_at"`
	EndedAt    *time.Time       `json:"ended_at,omitempty"`
	Error      string           `json:"error,omitempty"`
}

// ============================================================
// ML Backend 注册
// ============================================================

type LSMLBackendRegister struct {
	ProjectID int    `json:"project_id"`
	URL       string `json:"url"`
	ModelName string `json:"model_name,omitempty"`
}
