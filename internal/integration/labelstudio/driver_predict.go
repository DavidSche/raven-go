package labelstudio

import (
	"context"
	"fmt"
	"image"
	"io"
	"net/http"
	"strings"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

func (d *LabelStudioDriver) Predict(ctx context.Context, tasks []any, labelConfig string, modelVersion string) (any, error) {
	if !d.isStarted() {
		return nil, fmt.Errorf("driver not started")
	}

	if d.service == nil || d.service.Detect == nil {
		return nil, fmt.Errorf("inference service not available")
	}

	mv := d.modelVersion
	if modelVersion != "" {
		mv = modelVersion
	}

	lsTasks := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		task, ok := t.(Task)
		if !ok {
			data, _ := t.(map[string]any)
			if data != nil {
				taskData, _ := data["data"].(map[string]any)
				if taskData == nil {
					taskData = make(map[string]any)
				}
				lsTasks = append(lsTasks, Task{ID: data["id"], Data: taskData})
			}
			continue
		}
		lsTasks = append(lsTasks, task)
	}

	d.log.Infow("predict started",
		"taskCount", len(lsTasks),
		"modelVersion", mv,
		"labelConfigLen", len(labelConfig),
	)

	predictions := make([]Prediction, 0, len(lsTasks))
	for _, task := range lsTasks {
		prediction, err := d.predictTask(ctx, task, labelConfig)
		if err != nil {
			d.log.Warnw("task prediction failed", "taskID", task.ID, "error", err)
			predictions = append(predictions, Prediction{
				ModelVersion: mv,
				Score:        0,
				Result:       []PredictionResultItem{},
			})
			continue
		}
		prediction.ModelVersion = mv
		predictions = append(predictions, *prediction)
	}

	totalResults := 0
	for _, p := range predictions {
		totalResults += len(p.Result)
	}
	d.log.Infow("predict completed",
		"taskCount", len(lsTasks),
		"totalResultItems", totalResults,
		"modelVersion", mv,
	)

	return &PredictResponse{Results: predictions}, nil
}

func (d *LabelStudioDriver) predictTask(ctx context.Context, task Task, labelConfig string) (*Prediction, error) {
	imageURL, _ := task.Data["image"].(string)
	if imageURL == "" {
		d.log.Warnw("task has no image data", "taskID", task.ID, "dataKeys", func() []string {
			keys := make([]string, 0, len(task.Data))
			for k := range task.Data {
				keys = append(keys, k)
			}
			return keys
		}())
		return nil, fmt.Errorf("task has no image data")
	}

	d.log.Infow("loading image for prediction", "taskID", task.ID, "imageURL", imageURL)

	img, err := d.loadImage(ctx, imageURL)
	if err != nil {
		d.log.Warnw("image load failed", "taskID", task.ID, "imageURL", utils.SanitizeURL(imageURL), "error", err)
		return nil, fmt.Errorf("load image: %w", err)
	}

	d.log.Infow("image loaded", "taskID", task.ID, "width", img.Bounds().Dx(), "height", img.Bounds().Dy())

	d.predictMu.Lock()
	detections, err := d.service.Detect(ctx, img, d.modelKey)
	d.predictMu.Unlock()

	if err != nil {
		d.log.Warnw("detection failed", "taskID", task.ID, "error", err)
		return nil, fmt.Errorf("detect: %w", err)
	}

	d.log.Infow("detection completed", "taskID", task.ID, "detectionCount", len(detections))

	results := d.convertDetections(detections, img.Bounds().Dx(), img.Bounds().Dy(), labelConfig)

	var maxScore float32
	for _, det := range detections {
		if det.Score > maxScore {
			maxScore = det.Score
		}
	}

	return &Prediction{
		Score:  maxScore,
		Result: results,
	}, nil
}

// predictTaskWithModel 与 predictTask 相同，但允许覆盖 modelKey。
// modelKey 为空时使用 driver 默认的 d.modelKey。
func (d *LabelStudioDriver) predictTaskWithModel(ctx context.Context, task Task, labelConfig, modelKey string) (*Prediction, error) {
	imageURL, _ := task.Data["image"].(string)
	if imageURL == "" {
		return nil, fmt.Errorf("task has no image data")
	}

	img, err := d.loadImage(ctx, imageURL)
	if err != nil {
		return nil, fmt.Errorf("load image: %w", err)
	}

	effectiveKey := modelKey
	if effectiveKey == "" {
		effectiveKey = d.modelKey
	}

	d.predictMu.Lock()
	detections, err := d.service.Detect(ctx, img, effectiveKey)
	d.predictMu.Unlock()

	if err != nil {
		return nil, fmt.Errorf("detect: %w", err)
	}

	results := d.convertDetections(detections, img.Bounds().Dx(), img.Bounds().Dy(), labelConfig)

	var maxScore float32
	for _, det := range detections {
		if det.Score > maxScore {
			maxScore = det.Score
		}
	}

	return &Prediction{
		Score:  maxScore,
		Result: results,
	}, nil
}

func (d *LabelStudioDriver) loadImage(ctx context.Context, url string) (image.Image, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = strings.TrimRight(d.lsURL, "/") + "/" + strings.TrimLeft(url, "/")
	}

	d.log.Infow("loading image", "url", utils.SanitizeURL(url))

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if err := d.setAuthHeader(req); err != nil {
		d.log.Warnw("failed to set auth header for image request", "error", err)
	}
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	limitedReader := io.LimitReader(resp.Body, maxImageSize)
	img, _, err := image.Decode(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	bounds := img.Bounds()
	if bounds.Dx() > maxImageWidth || bounds.Dy() > maxImageHeight {
		return nil, fmt.Errorf("image resolution %dx%d exceeds maximum %dx%d", bounds.Dx(), bounds.Dy(), maxImageWidth, maxImageHeight)
	}

	return img, nil
}

func (d *LabelStudioDriver) convertDetections(detections []*types.Detection, imgW, imgH int, labelConfig string) []PredictionResultItem {
	tagInfo := parseLabelConfig(labelConfig)

	// Find all relevant tags by type
	brushTag := tagInfo.firstOfType("BrushLabels")
	rectTag := tagInfo.firstOfType("RectangleLabels")
	kpTag := tagInfo.firstOfType("KeyPointLabels")

	// Collect all configured label values across all tags for matching
	allConfiguredLabels := make(map[string]bool)
	for _, tag := range tagInfo.tags {
		for _, l := range tag.Labels {
			allConfiguredLabels[strings.ToLower(l)] = true
		}
	}

	// Find the first configured label as fallback for unmatched detections
	var firstConfiguredLabel string
	for _, tag := range tagInfo.tags {
		if len(tag.Labels) > 0 {
			firstConfiguredLabel = tag.Labels[0]
			break
		}
	}

	results := make([]PredictionResultItem, 0, len(detections)*2)
	for i, det := range detections {
		className := det.ClassName
		if className == "" {
			className = fmt.Sprintf("class_%d", det.ClassID)
		}

		// Map model class name to configured label
		// If the model class matches a configured label, use it directly
		// If not, map to the first configured label so the detection is still visible
		outputLabel := className
		if len(allConfiguredLabels) > 0 && !allConfiguredLabels[strings.ToLower(className)] {
			if firstConfiguredLabel != "" {
				d.log.Infow("convertDetections: mapping unmatched label to first configured label",
					"modelClass", className, "mappedTo", firstConfiguredLabel)
				outputLabel = firstConfiguredLabel
			}
		}

		if det.Mask != nil {
			// Segmentation result: output brushlabels if available
			if brushTag != nil {
				rle, rleW, rleH := d.maskToRLE(det.Mask, imgW, imgH)
				results = append(results, PredictionResultItem{
					ID:       fmt.Sprintf("pred_%d_brush", i),
					FromName: brushTag.FromName,
					ToName:   brushTag.ToName,
					Type:     "brushlabels",
					Value: map[string]any{
						"format":      "rle",
						"rle":         rle,
						"brushlabels": []string{outputLabel},
					},
					Score:          det.Score,
					OriginalWidth:  rleW,
					OriginalHeight: rleH,
					ImageRotation:  0,
				})
			}
			// Also output rectanglelabels if available (bounding box from mask)
			if rectTag != nil {
				results = append(results, makeRectResult(i, det, outputLabel, rectTag, imgW, imgH))
			}
			// Fallback: if neither tag is available, use rectanglelabels with default names
			if brushTag == nil && rectTag == nil {
				results = append(results, makeRectResult(i, det, outputLabel,
					&labelTagInfo{FromName: "label", ToName: "image", Type: "rectanglelabels"}, imgW, imgH))
			}
		} else {
			// Detection result (no mask): use RectangleLabels if available
			if rectTag != nil {
				results = append(results, makeRectResult(i, det, outputLabel, rectTag, imgW, imgH))
			} else if brushTag != nil {
				// Config only has BrushLabels but detection has no mask; output as rectangle anyway
				results = append(results, makeRectResult(i, det, outputLabel,
					&labelTagInfo{FromName: brushTag.FromName, ToName: brushTag.ToName, Type: "rectanglelabels"}, imgW, imgH))
			} else {
				results = append(results, makeRectResult(i, det, outputLabel,
					&labelTagInfo{FromName: "label", ToName: "image", Type: "rectanglelabels"}, imgW, imgH))
			}
		}

		// Output keypoint labels if detection has keypoints and config has KeyPointLabels
		if len(det.KeyPoints) > 0 && kpTag != nil {
			for j, kp := range det.KeyPoints {
				// Skip keypoints with very low confidence
				if kp.Score < 0.1 {
					continue
				}
				results = append(results, PredictionResultItem{
					ID:       fmt.Sprintf("pred_%d_kp_%d", i, j),
					FromName: kpTag.FromName,
					ToName:   kpTag.ToName,
					Type:     "keypointlabels",
					Value: map[string]any{
						"x":              float64(kp.X) / float64(imgW) * 100,
						"y":              float64(kp.Y) / float64(imgH) * 100,
						"width":          1.0 / float64(imgW) * 100,
						"keypointlabels": []string{outputLabel},
					},
					Score: kp.Score,
				})
			}
		}
	}
	return results
}

func makeRectResult(i int, det *types.Detection, className string, tag *labelTagInfo, imgW, imgH int) PredictionResultItem {
	box := det.Box
	x := float64(box.Min.X) / float64(imgW) * 100
	y := float64(box.Min.Y) / float64(imgH) * 100
	w := float64(box.Dx()) / float64(imgW) * 100
	h := float64(box.Dy()) / float64(imgH) * 100

	return PredictionResultItem{
		ID:       fmt.Sprintf("pred_%d_rect", i),
		FromName: tag.FromName,
		ToName:   tag.ToName,
		Type:     "rectanglelabels",
		Value: map[string]any{
			"x":               x,
			"y":               y,
			"width":           w,
			"height":          h,
			"rotation":        0,
			"rectanglelabels": []string{className},
		},
		Score:          det.Score,
		OriginalWidth:  imgW,
		OriginalHeight: imgH,
	}
}
