package labelstudio

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// exportHandle 内部异步导出句柄
type exportHandle struct {
	req    LSExportRequest
	handle LSExportHandle
	cancel context.CancelFunc
	mu     sync.Mutex
}

func (h *exportHandle) setStatus(s LSAnnotateStatus) {
	h.mu.Lock()
	h.handle.Status = s
	h.mu.Unlock()
}

func (h *exportHandle) addProgress() {
	h.mu.Lock()
	h.handle.Progress++
	h.mu.Unlock()
}

func (h *exportHandle) setTotal(n int) {
	h.mu.Lock()
	h.handle.Total = n
	h.mu.Unlock()
}

func (h *exportHandle) setError(err string) {
	h.mu.Lock()
	h.handle.Error = err
	h.handle.Status = LSAnnotateFailed
	h.mu.Unlock()
}

func (h *exportHandle) setOutputPath(p string) {
	h.mu.Lock()
	h.handle.OutputPath = p
	h.mu.Unlock()
}

func (h *exportHandle) snapshot() LSExportHandle {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.handle
}

// ExportProject 启动项目异步导出
func (d *LabelStudioDriver) ExportProject(ctx context.Context, req LSExportRequest) (*LSExportHandle, error) {
	if !d.isStarted() {
		return nil, fmt.Errorf("driver not started")
	}
	if req.ProjectID <= 0 {
		return nil, fmt.Errorf("project_id must be positive")
	}
	if req.Format != LSExportYOLO && req.Format != LSExportJSON && req.Format != LSExportCOCO {
		return nil, fmt.Errorf("unsupported export format: %s", req.Format)
	}

	now := time.Now()
	h := &exportHandle{
		req: req,
		handle: LSExportHandle{
			ID:        generateHandleID(),
			Status:    LSAnnotatePending,
			ProjectID: req.ProjectID,
			Format:    req.Format,
			StartedAt: now,
		},
	}

	detachedCtx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel

	d.exportMu.Lock()
	d.exportRuns[h.handle.ID] = h
	d.exportMu.Unlock()

	d.log.Infow("ls export started", "handleId", h.handle.ID, "projectId", req.ProjectID, "format", req.Format)

	go d.runExport(detachedCtx, h)

	snap := h.snapshot()
	return &snap, nil
}

func (d *LabelStudioDriver) runExport(ctx context.Context, h *exportHandle) {
	defer d.finalizeExport(h)

	switch h.req.Format {
	case LSExportYOLO:
		d.runExportYOLO(ctx, h)
	case LSExportJSON:
		d.runExportNative(ctx, h, "JSON", "json")
	case LSExportCOCO:
		d.runExportNative(ctx, h, "COCO", "zip")
	default:
		h.setError(fmt.Sprintf("unsupported format: %s", h.req.Format))
	}
}

// runExportNative 调用 LS 原生导出（JSON/COCO），直接保存到文件
func (d *LabelStudioDriver) runExportNative(ctx context.Context, h *exportHandle, exportType, ext string) {
	client := NewClient(d)
	h.setStatus(LSAnnotateRunning)

	stream, err := client.ExportProject(ctx, h.req.ProjectID, exportType)
	if err != nil {
		h.setError(fmt.Sprintf("export request: %v", err))
		return
	}
	defer stream.Close()

	outputPath := d.buildExportPath(h.req.ProjectID, h.handle.ID, ext)
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		h.setError(fmt.Sprintf("create export dir: %v", err))
		return
	}

	f, err := os.Create(outputPath)
	if err != nil {
		h.setError(fmt.Sprintf("create export file: %v", err))
		return
	}
	defer f.Close()

	written, err := io.Copy(f, stream)
	if err != nil {
		h.setError(fmt.Sprintf("write export file: %v", err))
		return
	}

	h.setOutputPath(outputPath)
	h.setStatus(LSAnnotateCompleted)
	d.log.Infow("ls native export completed", "handleId", h.handle.ID, "outputPath", outputPath, "bytes", written)
}

// finalizeExport 结束导出 handle
func (d *LabelStudioDriver) finalizeExport(h *exportHandle) {
	now := time.Now()
	h.mu.Lock()
	h.handle.EndedAt = &now
	if h.handle.Status != LSAnnotateFailed && h.handle.Status != LSAnnotateCancelled {
		h.handle.Status = LSAnnotateCompleted
	}
	h.mu.Unlock()

	d.exportMu.Lock()
	for len(d.exportRuns) >= maxRunHistory {
		var oldestID string
		var oldestTime time.Time
		for id, hh := range d.exportRuns {
			hh.mu.Lock()
			st := hh.handle.Status
			started := hh.handle.StartedAt
			hh.mu.Unlock()
			if st == LSAnnotateCompleted || st == LSAnnotateFailed || st == LSAnnotateCancelled {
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

// CancelExport 取消导出
func (d *LabelStudioDriver) CancelExport(handleID string) error {
	d.exportMu.RLock()
	h, ok := d.exportRuns[handleID]
	d.exportMu.RUnlock()
	if !ok {
		return fmt.Errorf("export handle %s not found", handleID)
	}

	h.mu.Lock()
	status := h.handle.Status
	h.mu.Unlock()

	if status == LSAnnotateCompleted || status == LSAnnotateFailed || status == LSAnnotateCancelled {
		return fmt.Errorf("handle %s already in terminal status: %s", handleID, status)
	}

	h.setStatus(LSAnnotateCancelling)
	h.cancel()
	return nil
}

// GetExportStatus 查询单个导出句柄
func (d *LabelStudioDriver) GetExportStatus(handleID string) (*LSExportHandle, error) {
	d.exportMu.RLock()
	h, ok := d.exportRuns[handleID]
	d.exportMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("export handle %s not found", handleID)
	}
	snap := h.snapshot()
	return &snap, nil
}

// ListExportStatus 列出所有导出句柄
func (d *LabelStudioDriver) ListExportStatus() []LSExportHandle {
	d.exportMu.RLock()
	defer d.exportMu.RUnlock()

	list := make([]LSExportHandle, 0, len(d.exportRuns))
	for _, h := range d.exportRuns {
		list = append(list, h.snapshot())
	}
	return list
}

// GetExportFilePath 获取已完成导出的文件路径（供 handler 下载）
func (d *LabelStudioDriver) GetExportFilePath(handleID string) (string, error) {
	d.exportMu.RLock()
	h, ok := d.exportRuns[handleID]
	d.exportMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("export handle %s not found", handleID)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handle.Status != LSAnnotateCompleted {
		return "", fmt.Errorf("export not completed, current status: %s", h.handle.Status)
	}
	if h.handle.OutputPath == "" {
		return "", fmt.Errorf("export output path is empty")
	}
	return h.handle.OutputPath, nil
}

// cancelAllExport 在 driver Stop 时取消所有运行中的导出
func (d *LabelStudioDriver) cancelAllExport() {
	d.exportMu.Lock()
	defer d.exportMu.Unlock()
	for _, h := range d.exportRuns {
		h.mu.Lock()
		status := h.handle.Status
		if status == LSAnnotateRunning || status == LSAnnotatePending {
			h.handle.Status = LSAnnotateCancelled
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

// ListLSProjects 列出 LS 所有项目（代理方法）
func (d *LabelStudioDriver) ListLSProjects(ctx context.Context) ([]LSProject, error) {
	return NewClient(d).ListProjects(ctx)
}

// ListLSTasks 列出项目全部任务（代理方法）
func (d *LabelStudioDriver) ListLSTasks(ctx context.Context, projectID int) ([]LSTask, error) {
	return NewClient(d).ListAllTasks(ctx, projectID)
}

// RegisterMLBackend 注册 ML Backend（代理方法）
func (d *LabelStudioDriver) RegisterMLBackend(ctx context.Context, projectID int, url, modelName string) error {
	return NewClient(d).RegisterMLBackend(ctx, projectID, url, modelName)
}
