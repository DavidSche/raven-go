package cvat

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxExportHistory 限制内存中保留的导出句柄数量
const maxExportHistory = 50

// exportPollIntervalDefault 轮询 CVAT 异步请求状态的默认间隔。
// 运行时从 Driver 字段读取（exportPollInterval），测试可注入更小值以确定性驱动轮询（P2-S21 先例：重试退避可注入）。
const exportPollIntervalDefault = 5 * time.Second

// exportHandle 内部异步导出句柄
type exportHandle struct {
	req    ExportRequest
	handle ExportHandle
	rqID   string // CVAT 返回的请求 ID
	cancel context.CancelFunc
	mu     sync.Mutex
}

func (h *exportHandle) setStatus(s AnnotateStatus) {
	h.mu.Lock()
	h.handle.Status = s
	h.mu.Unlock()
}

func (h *exportHandle) setProgress(p int) {
	h.mu.Lock()
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	h.handle.Progress = p
	h.mu.Unlock()
}

func (h *exportHandle) setError(err string) {
	h.mu.Lock()
	h.handle.Error = err
	h.handle.Status = AnnotateStatusFailed
	h.mu.Unlock()
}

func (h *exportHandle) setOutputPath(p string) {
	h.mu.Lock()
	h.handle.OutputPath = p
	h.mu.Unlock()
}

func (h *exportHandle) snapshot() ExportHandle {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.handle
}

// ExportProject 启动项目级异步导出
func (d *CvatDriver) ExportProject(ctx context.Context, req ExportRequest) (*ExportHandle, error) {
	if !d.isStarted() {
		return nil, fmt.Errorf("driver not started")
	}
	if req.ProjectID <= 0 {
		return nil, fmt.Errorf("project_id must be positive")
	}
	if req.Format == "" {
		return nil, fmt.Errorf("format is required")
	}

	now := time.Now()
	h := &exportHandle{
		req: req,
		handle: ExportHandle{
			ID:        generateExportHandleID(),
			Status:    AnnotateStatusPending,
			Total:     100,
			Target:    req.Target,
			ProjectID: req.ProjectID,
			TaskID:    req.TaskID,
			Format:    req.Format,
			StartedAt: now,
		},
	}

	detachedCtx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel

	d.exportMu.Lock()
	d.exportRuns[h.handle.ID] = h
	d.exportMu.Unlock()

	d.log.Infow("cvat export started", "handleId", h.handle.ID, "target", req.Target, "projectId", req.ProjectID, "format", req.Format)

	go d.runExport(detachedCtx, h)

	snap := h.snapshot()
	return &snap, nil
}

// ExportTask 启动任务级异步导出
func (d *CvatDriver) ExportTask(ctx context.Context, req ExportRequest) (*ExportHandle, error) {
	if !d.isStarted() {
		return nil, fmt.Errorf("driver not started")
	}
	if req.TaskID <= 0 {
		return nil, fmt.Errorf("task_id must be positive")
	}
	if req.Format == "" {
		return nil, fmt.Errorf("format is required")
	}

	now := time.Now()
	h := &exportHandle{
		req: req,
		handle: ExportHandle{
			ID:        generateExportHandleID(),
			Status:    AnnotateStatusPending,
			Total:     100,
			Target:    req.Target,
			ProjectID: req.ProjectID,
			TaskID:    req.TaskID,
			Format:    req.Format,
			StartedAt: now,
		},
	}

	detachedCtx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel

	d.exportMu.Lock()
	d.exportRuns[h.handle.ID] = h
	d.exportMu.Unlock()

	d.log.Infow("cvat export started", "handleId", h.handle.ID, "target", req.Target, "taskId", req.TaskID, "format", req.Format)

	go d.runExport(detachedCtx, h)

	snap := h.snapshot()
	return &snap, nil
}

// runExport 三阶段异步导出流程
func (d *CvatDriver) runExport(ctx context.Context, h *exportHandle) {
	defer d.finalizeExport(h)
	h.setStatus(AnnotateStatusRunning)

	client := d.client

	// 阶段 1：发起导出请求
	var rqID string
	var err error
	if h.req.Target == ExportTargetProject {
		rqID, err = client.CreateProjectExport(ctx, h.req.ProjectID, h.req.Format, h.req.SaveImages)
	} else {
		rqID, err = client.CreateTaskExport(ctx, h.req.TaskID, h.req.Format, h.req.SaveImages)
	}
	if err != nil {
		h.setError(fmt.Sprintf("create export: %v", err))
		return
	}
	h.rqID = rqID

	// 阶段 2：轮询状态
	for {
		if ctx.Err() != nil {
			h.setStatus(AnnotateStatusCancelled)
			return
		}
		status, err := client.GetExportRequestStatus(ctx, rqID)
		if err != nil {
			h.setError(fmt.Sprintf("poll status: %v", err))
			return
		}
		h.setProgress(int(status.Progress * 100))

		switch status.Status {
		case "finished":
			if status.ResultURL == "" {
				h.setError("finished but no result_url")
				return
			}
			// 阶段 3：下载
			d.downloadExportResult(ctx, h, status.ResultURL)
			return
		case "failed":
			h.setError(fmt.Sprintf("cvat export failed: %s", status.Message))
			return
		}
		select {
		case <-ctx.Done():
			h.setStatus(AnnotateStatusCancelled)
			return
		case <-time.After(d.exportPollInterval):
		}
	}
}

// downloadExportResult 下载导出结果文件到本地
func (d *CvatDriver) downloadExportResult(ctx context.Context, h *exportHandle, resultURL string) {
	stream, err := d.client.DownloadExportFile(ctx, resultURL)
	if err != nil {
		h.setError(fmt.Sprintf("download: %v", err))
		return
	}
	defer stream.Close()

	outputPath := d.buildExportPath(h.req.Target, h.req.ProjectID, h.req.TaskID, h.handle.ID, "zip")
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		h.setError(fmt.Sprintf("mkdir: %v", err))
		return
	}
	f, err := os.Create(outputPath)
	if err != nil {
		h.setError(fmt.Sprintf("create file: %v", err))
		return
	}
	defer f.Close()

	written, err := io.Copy(f, stream)
	if err != nil {
		h.setError(fmt.Sprintf("write file: %v", err))
		return
	}
	h.setProgress(100)
	h.setOutputPath(outputPath)
	h.setStatus(AnnotateStatusCompleted)
	d.log.Infow("cvat export completed", "handleId", h.handle.ID, "outputPath", outputPath, "bytes", written)
}

// CancelExport 取消导出
func (d *CvatDriver) CancelExport(handleID string) error {
	d.exportMu.RLock()
	h, ok := d.exportRuns[handleID]
	d.exportMu.RUnlock()
	if !ok {
		return fmt.Errorf("export handle %s not found", handleID)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handle.Status == AnnotateStatusCompleted || h.handle.Status == AnnotateStatusFailed || h.handle.Status == AnnotateStatusCancelled {
		return fmt.Errorf("export already in terminal status: %s", h.handle.Status)
	}
	h.handle.Status = AnnotateStatusCancelling
	if h.cancel != nil {
		h.cancel()
	}
	return nil
}

// GetExportStatus 查询单个导出状态
func (d *CvatDriver) GetExportStatus(handleID string) (*ExportHandle, error) {
	d.exportMu.RLock()
	defer d.exportMu.RUnlock()
	h, ok := d.exportRuns[handleID]
	if !ok {
		return nil, fmt.Errorf("export handle %s not found", handleID)
	}
	snap := h.snapshot()
	return &snap, nil
}

// ListExportStatus 列出所有导出状态
func (d *CvatDriver) ListExportStatus() []ExportHandle {
	d.exportMu.RLock()
	defer d.exportMu.RUnlock()
	result := make([]ExportHandle, 0, len(d.exportRuns))
	for _, h := range d.exportRuns {
		result = append(result, h.snapshot())
	}
	return result
}

// GetExportFilePath 获取已完成导出的文件路径（供下载）
func (d *CvatDriver) GetExportFilePath(handleID string) (string, error) {
	d.exportMu.RLock()
	defer d.exportMu.RUnlock()
	h, ok := d.exportRuns[handleID]
	if !ok {
		return "", fmt.Errorf("export handle %s not found", handleID)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handle.Status != AnnotateStatusCompleted {
		return "", fmt.Errorf("export not completed, current status: %s", h.handle.Status)
	}
	if h.handle.OutputPath == "" {
		return "", fmt.Errorf("export output path is empty")
	}
	return h.handle.OutputPath, nil
}

// ListExportFormats 获取 CVAT 支持的导出格式列表
func (d *CvatDriver) ListExportFormats(ctx context.Context) (*ExportFormatListResponse, error) {
	return d.client.ListExportFormats(ctx)
}

// cancelAllExport 取消所有运行中的导出（driver Stop 时调用）
func (d *CvatDriver) cancelAllExport() {
	d.exportMu.Lock()
	defer d.exportMu.Unlock()
	for _, h := range d.exportRuns {
		h.mu.Lock()
		if h.handle.Status == AnnotateStatusRunning || h.handle.Status == AnnotateStatusPending {
			h.handle.Status = AnnotateStatusCancelled
			now := time.Now()
			if h.handle.EndedAt == nil {
				h.handle.EndedAt = &now
			}
		}
		h.mu.Unlock()
		if h.cancel != nil {
			h.cancel()
		}
	}
}

// finalizeExport 导出结束后的清理（LRU 淘汰）
func (d *CvatDriver) finalizeExport(h *exportHandle) {
	now := time.Now()
	h.mu.Lock()
	h.handle.EndedAt = &now
	if h.handle.Status != AnnotateStatusFailed && h.handle.Status != AnnotateStatusCancelled {
		h.handle.Status = AnnotateStatusCompleted
	}
	h.mu.Unlock()

	d.exportMu.Lock()
	for len(d.exportRuns) >= maxExportHistory {
		var oldestID string
		var oldestTime time.Time
		for id, hh := range d.exportRuns {
			hh.mu.Lock()
			st := hh.handle.Status
			started := hh.handle.StartedAt
			hh.mu.Unlock()
			if st == AnnotateStatusCompleted || st == AnnotateStatusFailed || st == AnnotateStatusCancelled {
				if oldestID == "" || started.Before(oldestTime) {
					oldestID = id
					oldestTime = started
				}
			}
		}
		if oldestID == "" {
			break
		}
		delete(d.exportRuns, oldestID)
	}
	d.exportRuns[h.handle.ID] = h
	d.exportMu.Unlock()
}

// buildExportPath 构建导出文件路径（路径遍历防护）
// 路径格式：{exportRootDir}/cvat_{proj|task}_{id}_{handleID}.zip
func (d *CvatDriver) buildExportPath(target ExportTarget, projectID, taskID int, handleID, ext string) string {
	var idStr string
	if target == ExportTargetProject {
		idStr = fmt.Sprintf("proj_%d", projectID)
	} else {
		idStr = fmt.Sprintf("task_%d", taskID)
	}
	return filepath.Join(d.exportRootDir, fmt.Sprintf("cvat_%s_%s.%s", idStr, handleID, ext))
}

// generateExportHandleID 生成导出句柄 ID（格式：exp_<unixnano>）
func generateExportHandleID() string {
	return fmt.Sprintf("exp_%d", time.Now().UnixNano())
}
