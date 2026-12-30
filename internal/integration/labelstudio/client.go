package labelstudio

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"go.uber.org/zap"
)

// Client — Label Studio REST API 客户端。
// 复用 driver 的认证（setAuthHeader/getAccessToken）和 httpClient，避免重复实现 token 刷新。
type Client struct {
	driver *LabelStudioDriver
	log    *zap.SugaredLogger
}

// NewClient 创建 LS REST 客户端
func NewClient(d *LabelStudioDriver) *Client {
	return &Client{
		driver: d,
		log:    d.log,
	}
}

// ============================================================
// Project API
// ============================================================

// ListProjects 列出 LS 所有项目
func (c *Client) ListProjects(ctx context.Context) ([]LSProject, error) {
	var result LSProjectList
	if err := c.doGet(ctx, "/api/projects?page_size=100", &result); err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return result.Results, nil
}

// GetProject 获取单个项目详情（含 label_config）
func (c *Client) GetProject(ctx context.Context, id int) (*LSProject, error) {
	var proj LSProject
	if err := c.doGet(ctx, fmt.Sprintf("/api/projects/%d", id), &proj); err != nil {
		return nil, fmt.Errorf("get project %d: %w", id, err)
	}
	return &proj, nil
}

// ============================================================
// Task API
// ============================================================

// ListTasks 列出项目任务
func (c *Client) ListTasks(ctx context.Context, projectID, page, pageSize int) (*LSTaskList, error) {
	path := fmt.Sprintf("/api/tasks?project=%d&page=%d&page_size=%d", projectID, page, pageSize)
	var result LSTaskList
	if err := c.doGet(ctx, path, &result); err != nil {
		return nil, fmt.Errorf("list tasks for project %d: %w", projectID, err)
	}
	return &result, nil
}

// ListAllTasks 循环分页拉取项目全部任务
func (c *Client) ListAllTasks(ctx context.Context, projectID int) ([]LSTask, error) {
	var all []LSTask
	page := 1
	pageSize := 100
	for {
		result, err := c.ListTasks(ctx, projectID, page, pageSize)
		if err != nil {
			return nil, err
		}
		all = append(all, result.Results...)
		if len(result.Results) == 0 || (result.Count > 0 && len(all) >= result.Count) || result.Next == "" {
			break
		}
		page++
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return all, nil
}

// ============================================================
// Annotation API（两步写回）
// ============================================================

// PatchTaskPredictions 写入任务的 predictions（PATCH /api/tasks/{id}）
func (c *Client) PatchTaskPredictions(ctx context.Context, taskID int, predictions []Prediction) error {
	body := map[string]any{"predictions": predictions}
	return c.doPatch(ctx, fmt.Sprintf("/api/tasks/%d", taskID), body, nil)
}

// PostAnnotation 提交标注（POST /api/tasks/{id}/annotations）
// completed=true 表示直接标记为已完成标注；false 表示仅创建草稿
func (c *Client) PostAnnotation(ctx context.Context, taskID int, result []PredictionResultItem, completed bool) error {
	body := map[string]any{
		"result":       result,
		"completed":    completed,
		"ground_truth": false,
		"was_canceled": false,
	}
	return c.doPost(ctx, fmt.Sprintf("/api/tasks/%d/annotations", taskID), body, nil)
}

// ============================================================
// Export API
// ============================================================

// ExportProject 调用 LS 原生导出接口，返回原始响应流供调用方写入文件。
// 调用方负责关闭返回的 ReadCloser。
func (c *Client) ExportProject(ctx context.Context, projectID int, exportType string) (io.ReadCloser, error) {
	path := fmt.Sprintf("/api/projects/%d/export?exportType=%s", projectID, exportType)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.driver.lsURL+path, nil)
	if err != nil {
		return nil, err
	}
	if err := c.driver.setAuthHeader(req); err != nil {
		return nil, fmt.Errorf("set auth: %w", err)
	}
	resp, err := c.driver.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("export project %d: %w", projectID, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
		return nil, fmt.Errorf("export project %d: status %d, body: %s", projectID, resp.StatusCode, string(body))
	}
	return resp.Body, nil
}

// ============================================================
// ML Backend API
// ============================================================

// RegisterMLBackend 向 LS 项目注册 ML Backend。
// 容忍 400 "already exists"（已注册视为成功）。
func (c *Client) RegisterMLBackend(ctx context.Context, projectID int, url, modelName string) error {
	body := map[string]any{
		"project":    projectID,
		"url":        url,
		"model_name": modelName,
	}
	var respBody []byte
	resp, err := c.doRequestRaw(ctx, http.MethodPost, "/api/ml", body)
	if err != nil {
		return fmt.Errorf("register ml backend: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ = io.ReadAll(io.LimitReader(resp.Body, 2048))

	// 201 成功；400 且 body 含 "already exist" 视为已注册（幂等）
	if resp.StatusCode == http.StatusCreated {
		return nil
	}
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(string(respBody)), "already exist") {
		return nil
	}
	return fmt.Errorf("register ml backend: status %d, body: %s", resp.StatusCode, string(respBody))
}

// ============================================================
// Label API
// ============================================================

// GetProjectLabels 解析项目 label_config 中的 <Label value="..."> 标签，
// 返回 sorted unique label→index 映射（用于 YOLO class ID）。
func (c *Client) GetProjectLabels(ctx context.Context, projectID int) (map[string]int, error) {
	proj, err := c.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return parseLabelConfigForYOLO(proj.LabelConfig), nil
}

// parseLabelConfigForYOLO 解析 LS label_config XML，提取所有 <Label value="..."> 的 value，
// 按 sorted unique 顺序分配索引（0,1,2,...）。
//
// 兼容两种文档形态：
//   - 标准单根 <View>…</View>（LS 默认导出形态）：根元素即 View，
//     Views 递归解析直接命中其内的控制标签；
//   - 多根 <View> 并列包裹形态：外层包装结构按子级 View 解析。
func parseLabelConfigForYOLO(labelConfig string) map[string]int {
	type xmlLabel struct {
		Value string `xml:"value,attr"`
	}
	type xmlLabelContainer struct {
		Labels []xmlLabel `xml:"Label"`
	}
	type xmlView struct {
		RectangleLabels xmlLabelContainer `xml:"RectangleLabels"`
		BrushLabels     xmlLabelContainer `xml:"BrushLabels"`
		KeyPointLabels  xmlLabelContainer `xml:"KeyPointLabels"`
		PolygonLabels   xmlLabelContainer `xml:"PolygonLabels"`
		Views           []xmlView         `xml:"View"` // 递归嵌套 View
	}
	type xmlConfig struct {
		Views []xmlView `xml:"View"`
	}

	var cfg xmlConfig
	if err := xml.Unmarshal([]byte(labelConfig), &cfg); err != nil {
		return map[string]int{}
	}

	// 标准单根形态：根元素本身就是 View，其控制标签落在根级字段中。
	// Go encoding/xml 将根元素映射到结构体本身，Views 字段只匹配根的子级 View，
	// 因此单根形态下 cfg.Views 为空，必须额外收集根级控制标签。
	var allViews []xmlView
	var rootView xmlView
	if err := xml.Unmarshal([]byte(labelConfig), &rootView); err == nil {
		allViews = append(allViews, rootView)
	}
	allViews = append(allViews, cfg.Views...)

	set := make(map[string]struct{})
	for _, v := range allViews {
		for _, l := range v.RectangleLabels.Labels {
			if l.Value != "" {
				set[l.Value] = struct{}{}
			}
		}
		for _, l := range v.BrushLabels.Labels {
			if l.Value != "" {
				set[l.Value] = struct{}{}
			}
		}
		for _, l := range v.KeyPointLabels.Labels {
			if l.Value != "" {
				set[l.Value] = struct{}{}
			}
		}
		for _, l := range v.PolygonLabels.Labels {
			if l.Value != "" {
				set[l.Value] = struct{}{}
			}
		}
	}

	labels := make([]string, 0, len(set))
	for v := range set {
		labels = append(labels, v)
	}
	sort.Strings(labels)

	result := make(map[string]int, len(labels))
	for i, v := range labels {
		result[v] = i
	}
	return result
}

// ============================================================
// HTTP 基础方法
// ============================================================

func (c *Client) doGet(ctx context.Context, path string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.driver.lsURL+path, nil)
	if err != nil {
		return err
	}
	if err := c.driver.setAuthHeader(req); err != nil {
		return fmt.Errorf("set auth: %w", err)
	}
	return c.doRequest(req, result)
}

func (c *Client) doPost(ctx context.Context, path string, body any, result any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.driver.lsURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	if err := c.driver.setAuthHeader(req); err != nil {
		return fmt.Errorf("set auth: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req, result)
}

func (c *Client) doPatch(ctx context.Context, path string, body any, result any) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.driver.lsURL+path, bytes.NewReader(jsonBody))
	if err != nil {
		return err
	}
	if err := c.driver.setAuthHeader(req); err != nil {
		return fmt.Errorf("set auth: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doRequest(req, result)
}

// doRequestRaw 执行请求并返回原始 *http.Response，调用方负责关闭 Body
func (c *Client) doRequestRaw(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var reqBody io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(jsonBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.driver.lsURL+path, reqBody)
	if err != nil {
		return nil, err
	}
	if err := c.driver.setAuthHeader(req); err != nil {
		return nil, fmt.Errorf("set auth: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.driver.httpClient.Do(req)
}

func (c *Client) doRequest(req *http.Request, result any) error {
	resp, err := c.driver.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxExportReadSize))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &LSAPIError{
			StatusCode: resp.StatusCode,
			Path:       req.URL.Path,
			Body:       string(body),
		}
	}

	if result != nil && len(body) > 0 {
		if err := json.Unmarshal(body, result); err != nil {
			return fmt.Errorf("unmarshal response: %w, body: %s", err, truncateBody(string(body), 200))
		}
	}
	return nil
}

func truncateBody(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// maxExportReadSize 限制单个 API 响应读取大小（10MB）
const maxExportReadSize = 10 * 1024 * 1024

// LSAPIError — Label Studio API 错误
type LSAPIError struct {
	StatusCode int
	Path       string
	Body       string
}

func (e *LSAPIError) Error() string {
	return fmt.Sprintf("LS API %s: status %d, body: %s", e.Path, e.StatusCode, truncateBody(e.Body, 200))
}
