package labelstudio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (d *LabelStudioDriver) Publish(ctx context.Context, eventType string, data map[string]any) error {
	if !d.isStarted() {
		return fmt.Errorf("driver not started")
	}

	projectID, _ := data["scenario_id"].(string)
	if projectID == "" {
		projectID, _ = data["channel_id"].(string)
	}

	payload := map[string]any{
		"event_type":    eventType,
		"source":        "raven-go",
		"model_version": d.modelVersion,
		"data":          data,
		"timestamp":     time.Now().Format(time.RFC3339),
	}

	if d.pushQueue != nil {
		select {
		case d.pushQueue <- &pushEntry{Project: projectID, Payload: payload}:
		default:
			d.log.Warnw("push queue full, dropping event", "eventType", eventType)
			return fmt.Errorf("push queue full")
		}
		return nil
	}

	return d.sendPush(ctx, projectID, payload)
}

func (d *LabelStudioDriver) startPushWorker() {
	pushQueueSize := d.cfg.PushQueueSize
	if pushQueueSize <= 0 {
		pushQueueSize = 256
	}

	pushWorkers := d.cfg.PushWorkers
	if pushWorkers <= 0 {
		pushWorkers = 2
	}

	d.pushQueue = make(chan *pushEntry, pushQueueSize)
	ctx, cancel := context.WithCancel(context.Background())
	d.pushCancel = cancel

	d.pushWg.Add(pushWorkers)
	for i := 0; i < pushWorkers; i++ {
		go d.pushWorker(ctx)
	}

	d.log.Infow("push workers started", "workers", pushWorkers, "queueSize", pushQueueSize)
}

func (d *LabelStudioDriver) pushWorker(ctx context.Context) {
	defer d.pushWg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case entry, ok := <-d.pushQueue:
			if !ok {
				return
			}
			if err := d.sendPushWithRetry(ctx, entry); err != nil {
				d.log.Warnw("push event failed after retries", "project", entry.Project, "error", err)
			}
		}
	}
}

func (d *LabelStudioDriver) sendPushWithRetry(ctx context.Context, entry *pushEntry) error {
	maxRetries := 3
	retryDelay := d.pushRetryDelay

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryDelay):
			}
			retryDelay *= 2
		}

		if err := d.sendPush(ctx, entry.Project, entry.Payload); err != nil {
			lastErr = err
			d.log.Debugw("push attempt failed", "attempt", attempt+1, "error", err)
			continue
		}
		return nil
	}

	return fmt.Errorf("after %d retries: %w", maxRetries, lastErr)
}

func (d *LabelStudioDriver) sendPush(ctx context.Context, project string, payload map[string]any) error {
	pushURL := strings.TrimRight(d.lsURL, "/") + "/api/projects/" + project + "/predictions"

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", pushURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	if err := d.setAuthHeader(req); err != nil {
		return fmt.Errorf("set auth header: %w", err)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send push: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("push returned status %d", resp.StatusCode)
	}

	d.log.Debugw("event pushed to Label Studio", "project", project, "eventType", payload["event_type"])
	return nil
}
