package cvat

import (
	"context"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// 标注辅助方法
// ============================================================

// convertDetections 将检测结果转换为 CVAT LabeledShape
func (d *CvatDriver) convertDetections(ctx context.Context, detections []*types.Detection, imgW, imgH, frame int, req *AnnotateRequest) ([]LabeledShape, error) {
	shapes := make([]LabeledShape, 0, len(detections))

	for _, det := range detections {
		// 解析标签映射
		lm, err := d.labelMapper.Resolve(ctx, req.ProjectID, req.TaskID, det.ClassName, d.fetchLabels)
		if err != nil {
			d.log.Warnw("label mapping not found, skipping", "class", det.ClassName, "error", err)
			continue
		}

		// 1. 分割掩码 → polygon 类型
		// 注意：CVAT REST API 对 mask 类型的 points 字段有严格验证，
		// 直接发送 RLE mask 容易出现 "invalid length for shape type 'mask'" 错误，
		// 因此统一转为 polygon 发送，这是最可靠的方式。
		if det.Mask != nil {
			contourPoints := maskToContourPoints(det.Mask, imgW, imgH)
			if len(contourPoints) >= 6 { // 至少 3 个点
				shape := LabeledShape{
					Type:    ShapeTypePolygon,
					LabelID: lm.CVATLabelID,
					Frame:   frame,
					Points:  contourPoints,
					Source:  "auto",
					Group:   0,
					ZOrder:  0,
				}
				shapes = append(shapes, shape)
			}
			continue
		}

		// 2. 关键点 → skeleton/points 类型
		if len(det.KeyPoints) > 0 {
			shape := LabeledShape{
				LabelID: lm.CVATLabelID,
				Frame:   frame,
				Source:  "auto",
				Group:   0,
				ZOrder:  0,
			}

			// 如果标签有 sublabels（skeleton 类型），使用 skeleton
			if len(lm.Sublabels) > 0 {
				shape.Type = ShapeTypeSkeleton
				// skeleton 的 points 为空或中心点
				box := det.Box
				shape.Points = []float64{
					float64(box.Min.X+box.Max.X) / 2,
					float64(box.Min.Y+box.Max.Y) / 2,
				}
				// 将关键点映射到 sublabels
				shape.Elements = keypointsToSkeletonElements(det.KeyPoints, lm.Sublabels, frame)
			} else {
				// 普通 points 类型
				shape.Type = ShapeTypePoints
				shape.Points = keypointsToPoints(det.KeyPoints)
			}
			shapes = append(shapes, shape)
			continue
		}

		// 3. 默认：边界框 → rectangle 类型
		box := det.Box
		points := []float64{
			float64(box.Min.X),
			float64(box.Min.Y),
			float64(box.Max.X),
			float64(box.Max.Y),
		}

		shape := LabeledShape{
			Type:    ShapeTypeRectangle,
			LabelID: lm.CVATLabelID,
			Frame:   frame,
			Points:  points,
			Source:  "auto",
			Group:   0,
			ZOrder:  0,
		}
		shapes = append(shapes, shape)
	}

	return shapes, nil
}

// fetchLabels 从 CVAT 获取标签列表（通过 /api/labels 端点）
func (d *CvatDriver) fetchLabels(ctx context.Context, projectID, taskID int) ([]Label, string, error) {
	labels, err := d.client.GetLabels(ctx, projectID, taskID)
	if err != nil {
		return nil, "", err
	}

	etag := computeETag(labels)
	return labels, etag, nil
}

// cleanupAnnotations 根据策略清理已有标注
func (d *CvatDriver) cleanupAnnotations(ctx context.Context, jobID int, policy CleanupPolicy) error {
	switch policy {
	case CleanupAppend:
		return nil // 不清理
	case CleanupReplaceAuto:
		data, err := d.client.GetAnnotations(ctx, jobID)
		if err != nil {
			return err
		}
		// 仅保留 source=manual 的标注
		manualShapes := make([]LabeledShape, 0)
		for _, s := range data.Shapes {
			if s.Source == "manual" {
				manualShapes = append(manualShapes, s)
			}
		}
		manualTracks := make([]LabeledTrack, 0)
		for _, t := range data.Tracks {
			if t.Source == "manual" {
				manualTracks = append(manualTracks, t)
			}
		}
		manualTags := make([]LabeledTag, 0)
		for _, t := range data.Tags {
			if t.Source == "manual" {
				manualTags = append(manualTags, t)
			}
		}
		data.Shapes = manualShapes
		data.Tracks = manualTracks
		data.Tags = manualTags
		data.Version = 0
		_, err = d.client.UpdateAnnotations(ctx, jobID, data)
		return err
	case CleanupReplaceAll:
		return d.client.DeleteAnnotations(ctx, jobID)
	}
	return nil
}

// saveCheckpoint 保存检查点
func (d *CvatDriver) saveCheckpoint(ctx context.Context, handle *AnnotateHandle, jobID, taskID, startFrame, stopFrame, currentFrame int) {
	cp := &AnnotateCheckpoint{
		HandleID:           handle.ID,
		JobID:              jobID,
		TaskID:             taskID,
		StartFrame:         startFrame,
		StopFrame:          stopFrame,
		LastCompletedFrame: currentFrame,
		TotalFrames:        stopFrame - startFrame + 1,
		Status:             AnnotateStatusRunning,
		UpdatedAt:          time.Now(),
	}
	if err := d.checkpointStore.Save(ctx, cp); err != nil {
		d.log.Warnw("save checkpoint failed", "handle", handle.ID, "error", err)
	}
}

// finalizeHandle 完成后持久化 Handle 并从运行中移除
func (d *CvatDriver) finalizeHandle(handle *AnnotateHandle) {
	// 持久化
	if err := d.annotateStore.Save(context.Background(), handle); err != nil {
		d.log.Errorw("save handle failed", "id", handle.ID, "error", err)
	}

	// 从运行中移除
	d.runningMu.Lock()
	delete(d.runningHandles, handle.ID)
	d.runningMu.Unlock()
}

// recoverRunningTasks 恢复未完成的任务
func (d *CvatDriver) recoverRunningTasks() {
	running, err := d.checkpointStore.ListRunning(context.Background())
	if err != nil {
		d.log.Warnw("list running checkpoints failed", "error", err)
		return
	}

	for _, cp := range running {
		if cp.LastCompletedFrame > 0 {
			// 有断点 → 自动续传
			d.log.Infow("recovering annotate task from checkpoint",
				"handleID", cp.HandleID,
				"jobID", cp.JobID,
				"frame", cp.LastCompletedFrame+1,
			)
			d.resumeAnnotateJob(cp)
		} else {
			// 无断点 → 标记 Failed
			cp.Status = AnnotateStatusFailed
			if err := d.checkpointStore.Save(context.Background(), cp); err != nil {
				d.log.Warnw("failed to save failed checkpoint", "handle", cp.HandleID, "error", err)
			}

			handle, err := d.annotateStore.Get(context.Background(), cp.HandleID)
			if err == nil && handle != nil {
				handle.setStatus(AnnotateStatusFailed)
				handle.Error = "raven-go restarted, no checkpoint available"
				if err := d.annotateStore.Save(context.Background(), handle); err != nil {
					d.log.Warnw("failed to save failed annotate handle", "handle", handle.ID, "error", err)
				}
			}
		}
	}
}

// resumeAnnotateJob 从检查点恢复标注任务
func (d *CvatDriver) resumeAnnotateJob(cp *AnnotateCheckpoint) {
	req := &AnnotateRequest{
		ProjectID:  0, // 需要从 checkpoint 恢复
		TaskID:     cp.TaskID,
		JobID:      &cp.JobID,
		StartFrame: &cp.StartFrame,
		StopFrame:  &cp.StopFrame,
	}

	handle, err := d.AnnotateJob(context.Background(), req)
	if err != nil {
		d.log.Errorw("resume annotate job failed", "handleID", cp.HandleID, "error", err)
		return
	}

	// 更新 ID 以匹配原 Handle
	d.runningMu.Lock()
	delete(d.runningHandles, handle.ID)
	handle.ID = cp.HandleID
	d.runningHandles[handle.ID] = handle
	d.runningMu.Unlock()
}

// ttlCleanupLoop 定期清理过期的 Handle
func (d *CvatDriver) ttlCleanupLoop() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		if !d.isStarted() {
			return
		}
		deleted, err := d.annotateStore.EnforceTTL(context.Background(), time.Hour)
		if err != nil {
			d.log.Warnw("enforce TTL failed", "error", err)
		} else if deleted > 0 {
			d.log.Infow("cleaned up expired annotate handles", "count", deleted)
		}
	}
}
