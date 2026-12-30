package cvat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
)

// Client — CVAT REST API 客户端
type Client struct {
	baseURL    string
	httpClient *http.Client
	authMode   string // "token" | "pat" | "basic" | "login"
	token      string // legacy token 或 PAT
	basicUser  string
	basicPass  string
	loginUser  string
	loginPass  string
	log        *zap.SugaredLogger
}

// NewClient 创建 CVAT API 客户端
func NewClient(baseURL string, log *zap.SugaredLogger) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
		authMode: "token",
		log:      log,
	}
}

// SetTokenAuth 设置 Legacy Token 认证（/api/auth/login 返回的 key，使用 Token 前缀）
func (c *Client) SetTokenAuth(token string) {
	c.authMode = "token"
	c.token = token
}

// SetPATAuth 设置 Personal Access Token 认证（CVAT Settings 生成的 PAT，使用 Bearer 前缀）
func (c *Client) SetPATAuth(token string) {
	c.authMode = "pat"
	c.token = token
}

// SetBasicAuth 设置 Basic 认证
func (c *Client) SetBasicAuth(user, pass string) {
	c.authMode = "basic"
	c.basicUser = user
	c.basicPass = pass
}

// SetLoginAuth 设置登录认证（通过 /api/auth/login 获取 token）
func (c *Client) SetLoginAuth(user, pass string) {
	c.authMode = "login"
	c.loginUser = user
	c.loginPass = pass
}

// Login 通过用户名密码登录 CVAT 获取 token
func (c *Client) Login(ctx context.Context) error {
	payload := map[string]string{
		"username": c.loginUser,
		"password": c.loginPass,
	}
	jsonBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/auth/login", bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("cvat login: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("cvat login read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("cvat login failed: status %d, body: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("cvat login parse response: %w", err)
	}

	if result.Key == "" {
		return fmt.Errorf("cvat login: empty token in response")
	}

	// 登录成功后切换为 token 认证
	c.token = result.Key
	c.authMode = "token"
	return nil
}

// ============================================================
// Project API
// ============================================================

// GetProject 获取项目
func (c *Client) GetProject(ctx context.Context, id int) (*Project, error) {
	var proj Project
	if err := c.get(ctx, fmt.Sprintf("/api/projects/%d", id), &proj); err != nil {
		return nil, fmt.Errorf("get project %d: %w", id, err)
	}
	return &proj, nil
}

// ListProjects 获取项目列表
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var result ProjectList
	if err := c.get(ctx, "/api/projects?limit=100", &result); err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return result.Results, nil
}

// ============================================================
// Task API
// ============================================================

// GetTask 获取任务
func (c *Client) GetTask(ctx context.Context, id int) (*Task, error) {
	var task Task
	if err := c.get(ctx, fmt.Sprintf("/api/tasks/%d", id), &task); err != nil {
		return nil, fmt.Errorf("get task %d: %w", id, err)
	}
	return &task, nil
}

// ListTasks 获取任务列表（可按项目过滤）
func (c *Client) ListTasks(ctx context.Context, projectID int) ([]Task, error) {
	path := "/api/tasks?limit=100"
	if projectID > 0 {
		path = fmt.Sprintf("/api/tasks?project_id=%d&limit=100", projectID)
	}
	var result TaskList
	if err := c.get(ctx, path, &result); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return result.Results, nil
}

// ListJobs 获取 Job 列表（按任务过滤）
func (c *Client) ListJobs(ctx context.Context, taskID int) ([]Job, error) {
	path := "/api/jobs?limit=100"
	if taskID > 0 {
		path = fmt.Sprintf("/api/jobs?task_id=%d&limit=100", taskID)
	}
	var result JobList
	if err := c.get(ctx, path, &result); err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return result.Results, nil
}

// GetLabels 获取标签列表（通过 /api/labels 端点）
// CVAT 不允许 project_id 和 task_id 同时使用，优先使用 task_id
func (c *Client) GetLabels(ctx context.Context, projectID, taskID int) ([]Label, error) {
	var path string
	if taskID > 0 {
		path = fmt.Sprintf("/api/labels?task_id=%d", taskID)
	} else if projectID > 0 {
		path = fmt.Sprintf("/api/labels?project_id=%d", projectID)
	} else {
		path = "/api/labels"
	}

	var result PaginatedLabelList
	if err := c.get(ctx, path, &result); err != nil {
		return nil, fmt.Errorf("get labels: %w", err)
	}
	return result.Results, nil
}

// ============================================================
// Job API
// ============================================================

// GetJob 获取 Job
func (c *Client) GetJob(ctx context.Context, id int) (*Job, error) {
	var job Job
	if err := c.get(ctx, fmt.Sprintf("/api/jobs/%d", id), &job); err != nil {
		return nil, fmt.Errorf("get job %d: %w", id, err)
	}
	return &job, nil
}

// ============================================================
// Annotation API
// ============================================================

// GetAnnotations 获取 Job 的标注数据
func (c *Client) GetAnnotations(ctx context.Context, jobID int) (*LabeledData, error) {
	var data LabeledData
	if err := c.get(ctx, fmt.Sprintf("/api/jobs/%d/annotations", jobID), &data); err != nil {
		return nil, fmt.Errorf("get annotations for job %d: %w", jobID, err)
	}
	return &data, nil
}

// UpdateAnnotations 更新 Job 的标注数据（PUT 全量替换）
func (c *Client) UpdateAnnotations(ctx context.Context, jobID int, data *LabeledData) (*LabeledData, error) {
	var result LabeledData
	if err := c.put(ctx, fmt.Sprintf("/api/jobs/%d/annotations", jobID), data, &result); err != nil {
		return nil, fmt.Errorf("update annotations for job %d: %w", jobID, err)
	}
	return &result, nil
}

// PatchAnnotations 增量更新 Job 的标注数据（PATCH 追加/修改）
// CVAT v2.68 要求 action 查询参数：create/update/delete
func (c *Client) PatchAnnotations(ctx context.Context, jobID int, data *LabeledData) (*LabeledData, error) {
	var result LabeledData
	if err := c.patch(ctx, fmt.Sprintf("/api/jobs/%d/annotations?action=create", jobID), data, &result); err != nil {
		return nil, fmt.Errorf("patch annotations for job %d: %w", jobID, err)
	}
	return &result, nil
}

// DeleteAnnotations 删除 Job 的标注数据
func (c *Client) DeleteAnnotations(ctx context.Context, jobID int) error {
	return c.delete(ctx, fmt.Sprintf("/api/jobs/%d/annotations", jobID))
}

// ============================================================
// Frame API
// ============================================================

// GetFrameImage 获取 Job 的帧图片
func (c *Client) GetFrameImage(ctx context.Context, jobID, frame int) ([]byte, error) {
	url := fmt.Sprintf("%s/api/jobs/%d/data?quality=original&type=frame&number=%d",
		c.baseURL, jobID, frame)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	c.setAuth(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get frame %d for job %d: %w", frame, jobID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("get frame %d for job %d: status %d, body: %s", frame, jobID, resp.StatusCode, string(body))
	}

	return io.ReadAll(resp.Body)
}

// ============================================================
// Webhook API
// ============================================================

// CreateWebhook 注册 Webhook
func (c *Client) CreateWebhook(ctx context.Context, req *WebhookRegistration) (*WebhookInfo, error) {
	var info WebhookInfo
	if err := c.post(ctx, "/api/webhooks", req, &info); err != nil {
		return nil, fmt.Errorf("create webhook: %w", err)
	}
	return &info, nil
}

// DeleteWebhook 删除 Webhook
func (c *Client) DeleteWebhook(ctx context.Context, id int) error {
	return c.delete(ctx, fmt.Sprintf("/api/webhooks/%d", id))
}

// ============================================================
// Health API
// ============================================================

// HealthCheck 检查 CVAT 服务器健康状态
func (c *Client) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/server/annotation/formats", nil)
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Accept", "application/vnd.cvat+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("cvat health check: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("cvat health check: status %d", resp.StatusCode)
	}
	return nil
}

// ============================================================
// Export API
// ============================================================

// ListExportFormats 获取 CVAT 支持的导出格式列表
// GET /api/server/annotation/formats
func (c *Client) ListExportFormats(ctx context.Context) (*ExportFormatListResponse, error) {
	var resp struct {
		Exporters []ExportFormatInfo `json:"exporters"`
	}
	if err := c.get(ctx, "/api/server/annotation/formats", &resp); err != nil {
		return nil, err
	}
	return &ExportFormatListResponse{Exporters: resp.Exporters}, nil
}

// CreateProjectExport 发起项目级数据集导出
// POST /api/projects/{id}/dataset/export?format=X&save_images=true
// 返回 202 {"rq_id":"..."}
func (c *Client) CreateProjectExport(ctx context.Context, projectID int, format string, saveImages bool) (string, error) {
	path := fmt.Sprintf("/api/projects/%d/dataset/export?format=%s&save_images=%t",
		projectID, url.QueryEscape(format), saveImages)
	var resp struct {
		RqID string `json:"rq_id"`
	}
	if err := c.postEmpty(ctx, path, &resp); err != nil {
		return "", err
	}
	if resp.RqID == "" {
		return "", fmt.Errorf("empty rq_id in export response")
	}
	return resp.RqID, nil
}

// CreateTaskExport 发起任务级数据集导出
// POST /api/tasks/{id}/dataset/export?format=X&save_images=true
func (c *Client) CreateTaskExport(ctx context.Context, taskID int, format string, saveImages bool) (string, error) {
	path := fmt.Sprintf("/api/tasks/%d/dataset/export?format=%s&save_images=%t",
		taskID, url.QueryEscape(format), saveImages)
	var resp struct {
		RqID string `json:"rq_id"`
	}
	if err := c.postEmpty(ctx, path, &resp); err != nil {
		return "", err
	}
	if resp.RqID == "" {
		return "", fmt.Errorf("empty rq_id in export response")
	}
	return resp.RqID, nil
}

// GetExportRequestStatus 查询异步导出请求状态
// GET /api/requests/{rq_id}
func (c *Client) GetExportRequestStatus(ctx context.Context, rqID string) (*ExportRequestStatus, error) {
	var resp ExportRequestStatus
	if err := c.get(ctx, "/api/requests/"+rqID, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// DownloadExportFile 下载导出结果文件（流式）
// GET {result_url} — result_url 是完整 URL，直接请求
func (c *Client) DownloadExportFile(ctx context.Context, resultURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resultURL, nil)
	if err != nil {
		return nil, err
	}
	c.setAuth(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &APIError{StatusCode: resp.StatusCode, Path: resultURL, Body: string(body)}
	}
	return resp.Body, nil
}

// ============================================================
// HTTP 基础方法
// ============================================================

func (c *Client) setAuth(req *http.Request) {
	switch c.authMode {
	case "token":
		if c.token != "" {
			req.Header.Set("Authorization", "Token "+c.token)
		}
	case "pat":
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
	case "basic":
		req.SetBasicAuth(c.basicUser, c.basicPass)
	case "login":
		// login 模式下应该先调用 Login() 获取 token，然后自动切换为 token 模式
		if c.token != "" {
			req.Header.Set("Authorization", "Token "+c.token)
		}
	}
}

func (c *Client) get(ctx context.Context, path string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Accept", "application/vnd.cvat+json")

	return c.doRequest(req, result)
}

func (c *Client) post(ctx context.Context, path string, body any, result any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.cvat+json")

	return c.doRequest(req, result)
}

func (c *Client) put(ctx context.Context, path string, body any, result any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.baseURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.cvat+json")

	return c.doRequest(req, result)
}

func (c *Client) patch(ctx context.Context, path string, body any, result any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.cvat+json")

	return c.doRequest(req, result)
}

func (c *Client) delete(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	c.setAuth(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("DELETE %s: status %d, body: %s", path, resp.StatusCode, string(body))
	}
	return nil
}

// postEmpty 发送无 body 的 POST 请求（CVAT 导出端点不需要请求体）
func (c *Client) postEmpty(ctx context.Context, path string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	c.setAuth(req)
	req.Header.Set("Accept", "application/vnd.cvat+json")
	return c.doRequest(req, result)
}

func (c *Client) doRequest(req *http.Request, result any) error {
	start := time.Now()
	method := req.Method
	path := req.URL.Path

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if c.log != nil {
			c.log.Errorw("cvat api request failed", "method", method, "path", path, "error", err, "duration", time.Since(start))
		}
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	duration := time.Since(start)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if c.log != nil {
			c.log.Errorw("cvat api error response", "method", method, "path", path, "status", resp.StatusCode, "duration", duration, "body", truncateString(string(body), 500))
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Path:       path,
			Body:       string(body),
		}
	}

	if c.log != nil {
		c.log.Debugw("cvat api response", "method", method, "path", path, "status", resp.StatusCode, "duration", duration, "body_size", len(body))
	}

	if result != nil {
		if err := json.Unmarshal(body, result); err != nil {
			return fmt.Errorf("unmarshal response: %w, body: %s", err, truncateString(string(body), 200))
		}
	}
	return nil
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// APIError — CVAT API 错误
type APIError struct {
	StatusCode int
	Path       string
	Body       string
}

func (e *APIError) Error() string {
	return "cvat api error: " + e.Path + " status=" + strconv.Itoa(e.StatusCode) + " body=" + e.Body
}
