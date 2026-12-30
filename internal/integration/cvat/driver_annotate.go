package cvat

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/pkg/metrics"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// 标注核心逻辑
// ============================================================

// AnnotateJob — 唯一核心实现：Job 级自动标注
func (d *CvatDriver) AnnotateJob(ctx context.Context, req *AnnotateRequest) (result *AnnotateHandle, err error) {
	// 防止 panic 导致 500
	// M28: recover 后记录 stack trace + metrics 计数，避免吞掉严重 bug 的诊断线索
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			d.log.Errorw("AnnotateJob panic recovered",
				"panic", r,
				"stack", string(stack),
				"jobID", req.JobID,
			)
			metrics.RecordError("cvat", "annotate_panic")
			err = fmt.Errorf("internal error: %v", r)
		}
	}()

	if !d.started {
		return nil, fmt.Errorf("driver not started")
	}

	if req.JobID == nil {
		return nil, fmt.Errorf("job_id is required for AnnotateJob")
	}

	// 获取 Job 信息
	job, err := d.client.GetJob(ctx, *req.JobID)
	if err != nil {
		d.log.Errorw("get job failed", "jobID", *req.JobID, "error", err)
		return nil, fmt.Errorf("get job: %w", err)
	}

	d.log.Infow("job retrieved", "jobID", job.ID, "startFrame", job.StartFrame, "stopFrame", job.StopFrame)

	// 确定帧范围
	startFrame := job.StartFrame
	stopFrame := job.StopFrame
	if req.StartFrame != nil && *req.StartFrame > startFrame {
		startFrame = *req.StartFrame
	}
	if req.StopFrame != nil && *req.StopFrame < stopFrame {
		stopFrame = *req.StopFrame
	}

	totalFrames := stopFrame - startFrame + 1
	if totalFrames <= 0 {
		return nil, fmt.Errorf("invalid frame range: %d-%d", startFrame, stopFrame)
	}

	handle := d.newAnnotateHandle(req, totalFrames)

	// 检查断点
	if cp, err := d.checkpointStore.Get(ctx, handle.ID); err == nil && cp != nil && cp.LastCompletedFrame > 0 {
		startFrame = cp.LastCompletedFrame + 1
		d.log.Infow("resuming from checkpoint", "handle", handle.ID, "frame", startFrame)
	}

	// 创建独立的 context（脱离 HTTP 请求生命周期），仅通过 cancel 控制取消
	annotateCtx, cancel := context.WithCancel(context.Background())
	handle.cancel = cancel

	// 注册到运行中
	d.runningMu.Lock()
	d.runningHandles[handle.ID] = handle
	d.runningMu.Unlock()

	// 异步执行标注
	go d.runAnnotateJob(annotateCtx, handle, req, startFrame, stopFrame)

	return handle, nil
}

// AnnotateTask — 包装层：枚举 Task 下所有 Job，并发执行
func (d *CvatDriver) AnnotateTask(ctx context.Context, req *AnnotateRequest) (*AnnotateHandle, error) {
	task, err := d.client.GetTask(ctx, req.TaskID)
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}

	totalFrames := task.StopFrame - task.StartFrame + 1
	handle := d.newAnnotateHandle(req, totalFrames)

	// 创建独立的 context（脱离 HTTP 请求生命周期），仅通过 cancel 控制取消
	annotateCtx, cancel := context.WithCancel(context.Background())
	handle.cancel = cancel

	d.runningMu.Lock()
	d.runningHandles[handle.ID] = handle
	d.runningMu.Unlock()

	go d.runAnnotateTask(annotateCtx, handle, req, task)

	return handle, nil
}

// CancelAnnotate — 取消标注任务
func (d *CvatDriver) CancelAnnotate(handleID string) error {
	d.runningMu.Lock()
	handle, ok := d.runningHandles[handleID]
	d.runningMu.Unlock()

	if !ok {
		return fmt.Errorf("handle %s not found or already completed", handleID)
	}

	status := handle.getStatus()
	if status != AnnotateStatusRunning && status != AnnotateStatusPending {
		return fmt.Errorf("cannot cancel handle in status %s", status)
	}

	handle.setStatus(AnnotateStatusCancelling)
	if handle.cancel != nil {
		handle.cancel()
	}
	return nil
}

// GetAnnotateStatus — 查询标注状态
func (d *CvatDriver) GetAnnotateStatus(handleID string) (*AnnotateHandle, error) {
	// 优先查运行中
	d.runningMu.Lock()
	handle, ok := d.runningHandles[handleID]
	d.runningMu.Unlock()

	if ok {
		return handle, nil
	}

	// 查持久化存储
	h, err := d.annotateStore.Get(context.Background(), handleID)
	if err != nil {
		return nil, err
	}
	if h == nil {
		return nil, fmt.Errorf("handle %s not found", handleID)
	}
	return h, nil
}

// ListAnnotateStatus — 列出标注任务（合并运行中+已持久化的）
func (d *CvatDriver) ListAnnotateStatus(ctx context.Context, filter AnnotateFilter) ([]*AnnotateHandle, error) {
	// 从 store 获取已持久化的 handles
	stored, err := d.annotateStore.List(ctx, filter)
	if err != nil {
		return nil, err
	}

	// 合并运行中的 handles
	d.runningMu.RLock()
	running := make([]*AnnotateHandle, 0, len(d.runningHandles))
	for _, h := range d.runningHandles {
		if filter.Status != "" && h.Status != filter.Status {
			continue
		}
		if filter.TaskID != 0 && h.TaskID != filter.TaskID {
			continue
		}
		if filter.JobID != 0 && (h.JobID == nil || *h.JobID != filter.JobID) {
			continue
		}
		running = append(running, h)
	}
	d.runningMu.RUnlock()

	// 运行中的优先（store 中不会有同 ID 的）
	result := append(running, stored...)
	return result, nil
}

// ============================================================
// 内部方法
// ============================================================

func (d *CvatDriver) newAnnotateHandle(req *AnnotateRequest, total int) *AnnotateHandle {
	now := time.Now()
	return &AnnotateHandle{
		ID:        generateHandleID(),
		Status:    AnnotateStatusPending,
		Progress:  0,
		Total:     total,
		JobID:     req.JobID,
		TaskID:    req.TaskID,
		StartedAt: now,
		done:      make(chan struct{}),
	}
}

// runAnnotateJob — Job 级标注核心逻辑
func (d *CvatDriver) runAnnotateJob(ctx context.Context, handle *AnnotateHandle, req *AnnotateRequest, startFrame, stopFrame int) {
	handle.setStatus(AnnotateStatusRunning)
	d.log.Infow("runAnnotateJob started", "handle", handle.ID, "jobID", *req.JobID, "startFrame", startFrame, "stopFrame", stopFrame, "totalFrames", stopFrame-startFrame+1)
	defer func() {
		status := handle.getStatus()
		if status == AnnotateStatusRunning {
			handle.setStatus(AnnotateStatusCompleted)
		}
		d.log.Infow("runAnnotateJob finished", "handle", handle.ID, "status", handle.getStatus(), "progress", handle.Progress, "total", handle.Total)
		d.finalizeHandle(handle)
	}()

	// 获取 Job 锁
	release := d.jobLockMgr.Acquire(*req.JobID)
	defer release()

	// 清理策略处理
	cleanup := req.Cleanup
	if cleanup == "" {
		cleanup = d.defaultCleanup
	}
	d.log.Infow("cleanup policy", "jobID", *req.JobID, "cleanup", cleanup)
	if cleanup != CleanupAppend {
		if err := d.cleanupAnnotations(ctx, *req.JobID, cleanup); err != nil {
			d.log.Errorw("cleanup annotations failed", "jobID", *req.JobID, "error", err)
			handle.setStatus(AnnotateStatusFailed)
			handle.Error = fmt.Sprintf("cleanup failed: %v", err)
			return
		}
		d.log.Infow("cleanup annotations done", "jobID", *req.JobID)
	}

	// 逐帧处理
	threshold := req.Threshold
	if threshold == 0 {
		threshold = d.defaultThreshold
	}
	modelKey := req.ModelKey
	if modelKey == "" {
		modelKey = d.modelKey
	}

	for frame := startFrame; frame <= stopFrame; frame++ {
		select {
		case <-ctx.Done():
			if handle.getStatus() == AnnotateStatusCancelling {
				handle.setStatus(AnnotateStatusCancelled)
			}
			return
		default:
		}

		d.log.Infow("processing frame", "jobID", *req.JobID, "frame", frame, "modelKey", modelKey)

		// 获取帧图片
		imgData, err := d.client.GetFrameImage(ctx, *req.JobID, frame)
		if err != nil {
			d.log.Warnw("get frame failed", "jobID", *req.JobID, "frame", frame, "error", err)
			continue
		}

		// 解码图片
		img, err := decodeImage(imgData)
		if err != nil {
			d.log.Warnw("decode frame failed", "jobID", *req.JobID, "frame", frame, "error", err)
			continue
		}

		// 推理
		detections, err := d.service.Detect(ctx, img, modelKey)
		if err != nil {
			d.log.Warnw("detect failed", "jobID", *req.JobID, "frame", frame, "error", err)
			continue
		}

		// 过滤低置信度
		var filtered []*types.Detection
		for _, det := range detections {
			if det.Score >= float32(threshold) {
				filtered = append(filtered, det)
			}
		}

		if len(filtered) == 0 {
			handle.addProgress(1)
			continue
		}

		// 转换为 CVAT 标注
		shapes, err := d.convertDetections(ctx, filtered, img.Bounds().Dx(), img.Bounds().Dy(), frame, req)
		if err != nil {
			d.log.Warnw("convert detections failed", "jobID", *req.JobID, "frame", frame, "error", err)
			continue
		}

		// 写入 CVAT
		if len(shapes) > 0 {
			patchData := &LabeledData{
				Shapes:  shapes,
				Version: 0,
			}
			if _, err := d.client.PatchAnnotations(ctx, *req.JobID, patchData); err != nil {
				d.log.Warnw("patch annotations failed", "jobID", *req.JobID, "frame", frame, "error", err)
				continue
			}
		}

		handle.addProgress(1)

		// 定期保存检查点
		if (frame-startFrame+1)%d.frameBatchSize == 0 {
			d.saveCheckpoint(ctx, handle, *req.JobID, req.TaskID, startFrame, stopFrame, frame)
		}
	}

	// 完成后删除检查点
	if err := d.checkpointStore.Delete(ctx, handle.ID); err != nil {
		d.log.Warnw("failed to delete checkpoint", "handle", handle.ID, "error", err)
	}
}

// runAnnotateTask — Task 级标注（并发执行多个 Job）
func (d *CvatDriver) runAnnotateTask(ctx context.Context, handle *AnnotateHandle, req *AnnotateRequest, task *Task) {
	handle.setStatus(AnnotateStatusRunning)
	defer func() {
		status := handle.getStatus()
		if status == AnnotateStatusRunning {
			handle.setStatus(AnnotateStatusCompleted)
		}
		d.finalizeHandle(handle)
	}()

	jobs := task.Jobs.Results
	if len(jobs) == 0 {
		return
	}

	// 使用信号量控制并发
	sem := make(chan struct{}, d.maxConcurrentJobs)
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	for _, job := range jobs {
		select {
		case <-ctx.Done():
			if handle.getStatus() == AnnotateStatusCancelling {
				handle.setStatus(AnnotateStatusCancelled)
			}
			return
		default:
		}

		sem <- struct{}{} // acquire
		wg.Add(1)

		go func(job Job) {
			defer wg.Done()
			defer func() { <-sem }() // release

			jobReq := *req
			jobReq.JobID = &job.ID

			jobHandle, err := d.AnnotateJob(ctx, &jobReq)
			if err != nil {
				errOnce.Do(func() { firstErr = err })
				d.log.Errorw("annotate job failed", "jobID", job.ID, "error", err)
				return
			}

			// 等待 Job 完成（使用 channel 通知替代轮询，M15）
			<-jobHandle.done

			handle.addProgress(job.StopFrame - job.StartFrame + 1)
		}(job)
	}

	wg.Wait()

	if firstErr != nil && handle.getStatus() == AnnotateStatusRunning {
		handle.setStatus(AnnotateStatusFailed)
		handle.Error = firstErr.Error()
	}
}
