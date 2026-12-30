package labelstudio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// annotateHandle 内部异步标注句柄
type annotateHandle struct {
	req    LSAnnotateRequest
	handle LSAnnotateHandle
	cancel context.CancelFunc
	mu     sync.Mutex
}

func (h *annotateHandle) setStatus(s LSAnnotateStatus) {
	h.mu.Lock()
	h.handle.Status = s
	h.mu.Unlock()
}

func (h *annotateHandle) addProgress() {
	h.mu.Lock()
	h.handle.Progress++
	h.mu.Unlock()
}

func (h *annotateHandle) setTotal(n int) {
	h.mu.Lock()
	h.handle.Total = n
	h.mu.Unlock()
}

func (h *annotateHandle) setError(err string) {
	h.mu.Lock()
	h.handle.Error = err
	h.handle.Status = LSAnnotateFailed
	h.mu.Unlock()
}

func (h *annotateHandle) snapshot() LSAnnotateHandle {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.handle
}

// generateHandleID 生成唯一 handle ID
func generateHandleID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ls-" + hex.EncodeToString(b)
}

// AnnotateProject 启动项目级异步自动标注。
// 流程：拉取项目任务 → 过滤未标注 → 批量推理 → 写回 predictions/annotations。
func (d *LabelStudioDriver) AnnotateProject(ctx context.Context, req LSAnnotateRequest) (*LSAnnotateHandle, error) {
	if !d.isStarted() {
		return nil, fmt.Errorf("driver not started")
	}
	if d.service == nil || d.service.Detect == nil {
		return nil, fmt.Errorf("inference service not available")
	}
	if req.ProjectID <= 0 {
		return nil, fmt.Errorf("project_id must be positive")
	}

	batchSize := req.BatchSize
	if batchSize <= 0 {
		batchSize = 10
	}

	now := time.Now()
	h := &annotateHandle{
		req: req,
		handle: LSAnnotateHandle{
			ID:        generateHandleID(),
			Status:    LSAnnotatePending,
			ProjectID: req.ProjectID,
			StartedAt: now,
		},
	}

	detachedCtx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel

	d.annotateMu.Lock()
	d.annotateRuns[h.handle.ID] = h
	d.annotateMu.Unlock()

	d.log.Infow("ls annotate started", "handleId", h.handle.ID, "projectId", req.ProjectID, "batchSize", batchSize, "skipLabeled", req.SkipLabeled, "autoAccept", req.AutoAccept)

	go d.runAnnotate(detachedCtx, h)

	snap := h.snapshot()
	return &snap, nil
}

func (d *LabelStudioDriver) runAnnotate(ctx context.Context, h *annotateHandle) {
	defer d.finalizeAnnotate(h)

	client := NewClient(d)

	// 1. 获取项目 label_config
	proj, err := client.GetProject(ctx, h.req.ProjectID)
	if err != nil {
		h.setError(fmt.Sprintf("get project: %v", err))
		return
	}
	labelConfig := proj.LabelConfig

	// 2. 拉取全部任务
	h.setStatus(LSAnnotateRunning)
	tasks, err := client.ListAllTasks(ctx, h.req.ProjectID)
	if err != nil {
		h.setError(fmt.Sprintf("list tasks: %v", err))
		return
	}

	// 3. 过滤已标注
	if h.req.SkipLabeled {
		filtered := tasks[:0]
		for _, t := range tasks {
			labeled := false
			for _, ann := range t.Annotations {
				if ann.Completed && !ann.WasCanceled {
					labeled = true
					break
				}
			}
			if !labeled {
				filtered = append(filtered, t)
			}
		}
		tasks = filtered
	}

	h.setTotal(len(tasks))
	if len(tasks) == 0 {
		h.setStatus(LSAnnotateCompleted)
		return
	}

	// 4. 确定使用的 modelKey
	modelKey := h.req.ModelKey
	if modelKey == "" {
		modelKey = d.modelKey
	}

	var errCount int
	var lastErr string
	for _, lsTask := range tasks {
		if ctx.Err() != nil {
			h.setStatus(LSAnnotateCancelled)
			return
		}

		task := Task{
			ID:   lsTask.ID,
			Data: lsTask.Data,
		}

		prediction, err := d.predictTaskWithModel(ctx, task, labelConfig, modelKey)
		if err != nil {
			errCount++
			lastErr = fmt.Sprintf("task %v: %v", lsTask.ID, err)
			d.log.Warnw("ls annotate task failed", "handleId", h.handle.ID, "taskID", lsTask.ID, "error", err)
			h.addProgress()
			continue
		}

		if h.req.ModelVersion != "" {
			prediction.ModelVersion = h.req.ModelVersion
		} else {
			prediction.ModelVersion = d.modelVersion
		}

		// 写回 predictions
		if err := client.PatchTaskPredictions(ctx, lsTask.ID, []Prediction{*prediction}); err != nil {
			errCount++
			lastErr = fmt.Sprintf("patch predictions task %d: %v", lsTask.ID, err)
			d.log.Warnw("ls annotate patch predictions failed", "handleId", h.handle.ID, "taskID", lsTask.ID, "error", err)
			h.addProgress()
			continue
		}

		// auto_accept 模式：额外提交 annotation
		if h.req.AutoAccept {
			if err := client.PostAnnotation(ctx, lsTask.ID, prediction.Result, true); err != nil {
				d.log.Warnw("ls annotate post annotation failed", "handleId", h.handle.ID, "taskID", lsTask.ID, "error", err)
			}
		}

		h.addProgress()
	}

	if errCount > 0 && errCount == len(tasks) {
		h.setError(fmt.Sprintf("all %d tasks failed, last error: %s", errCount, lastErr))
		return
	}

	h.setStatus(LSAnnotateCompleted)
	if errCount > 0 {
		d.log.Infow("ls annotate completed with partial errors", "handleId", h.handle.ID, "total", len(tasks), "errors", errCount)
	}
}

// finalizeAnnotate 结束 handle 并从运行表移除
func (d *LabelStudioDriver) finalizeAnnotate(h *annotateHandle) {
	now := time.Now()
	h.mu.Lock()
	h.handle.EndedAt = &now
	if h.handle.Status != LSAnnotateFailed && h.handle.Status != LSAnnotateCancelled {
		h.handle.Status = LSAnnotateCompleted
	}
	snap := h.handle
	h.mu.Unlock()

	d.annotateMu.Lock()
	// 保留句柄在 map 中以便查询历史，但限制大小
	// 循环淘汰已完成的句柄，直到低于上限
	for len(d.annotateRuns) >= maxRunHistory {
		var oldestID string
		var oldestTime time.Time
		for id, hh := range d.annotateRuns {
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
		delete(d.annotateRuns, oldestID)
	}
	d.annotateRuns[h.handle.ID] = h
	d.annotateMu.Unlock()

	d.log.Infow("ls annotate finalized", "handleId", snap.ID, "status", snap.Status, "progress", snap.Progress, "total", snap.Total)
}

// CancelAnnotate 取消正在运行的标注任务
func (d *LabelStudioDriver) CancelAnnotate(handleID string) error {
	d.annotateMu.RLock()
	h, ok := d.annotateRuns[handleID]
	d.annotateMu.RUnlock()
	if !ok {
		return fmt.Errorf("annotate handle %s not found", handleID)
	}

	h.mu.Lock()
	status := h.handle.Status
	if status == LSAnnotateCompleted || status == LSAnnotateFailed || status == LSAnnotateCancelled {
		h.mu.Unlock()
		return fmt.Errorf("handle %s already in terminal status: %s", handleID, status)
	}
	h.handle.Status = LSAnnotateCancelling
	h.mu.Unlock()

	h.cancel()
	return nil
}

// GetAnnotateStatus 查询单个标注句柄状态
func (d *LabelStudioDriver) GetAnnotateStatus(handleID string) (*LSAnnotateHandle, error) {
	d.annotateMu.RLock()
	h, ok := d.annotateRuns[handleID]
	d.annotateMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("annotate handle %s not found", handleID)
	}
	snap := h.snapshot()
	return &snap, nil
}

// ListAnnotateStatus 列出所有标注句柄
func (d *LabelStudioDriver) ListAnnotateStatus() []LSAnnotateHandle {
	d.annotateMu.RLock()
	defer d.annotateMu.RUnlock()

	list := make([]LSAnnotateHandle, 0, len(d.annotateRuns))
	for _, h := range d.annotateRuns {
		list = append(list, h.snapshot())
	}
	return list
}

// cancelAllAnnotate 在 driver Stop 时取消所有运行中的标注
func (d *LabelStudioDriver) cancelAllAnnotate() {
	d.annotateMu.Lock()
	defer d.annotateMu.Unlock()
	for _, h := range d.annotateRuns {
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

// maxRunHistory 限制内存中保留的句柄数量
const maxRunHistory = 50
