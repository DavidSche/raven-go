package dsl

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type WebhookAction struct {
	URL        string
	Method     string
	Secret     string
	Headers    map[string]string
	RetryCount int
	TimeoutSec int
	ruleID     string
}

func (a *WebhookAction) SetRuleID(id string) { a.ruleID = id }

func (a *WebhookAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	trackID := 0
	if det != nil {
		trackID = det.TrackID
	}

	attrs := map[string]any{
		"action_type": "webhook",
		"url":         a.URL,
		"method":      a.Method,
		"rule_id":     a.ruleID,
		"retry_count": a.RetryCount,
		"timeout_sec": a.TimeoutSec,
	}
	if a.Secret != "" {
		attrs["has_secret"] = true
	}
	for k, v := range a.Headers {
		attrs["header_"+k] = v
	}
	// aggregate 路径以 Execute(nil, nil, ...) 调用（无目标级 state），与 AlertAction 同款容错
	if state != nil {
		for k, v := range state.CopyAttributes() {
			attrs[k] = v
		}
	}

	return &RuleEvent{
		EventType:  "webhook",
		Detection:  det,
		TrackID:    trackID,
		Attributes: attrs,
	}
}

type SnapshotAction struct {
	Format            string
	Quality           int
	DrawROI           bool
	DrawBbox          bool
	DrawKeypoints     bool
	DrawLabel         bool
	DrawAllDetections bool
	SaveRaw           bool
	ruleID            string
}

func (a *SnapshotAction) SetRuleID(id string) { a.ruleID = id }

func (a *SnapshotAction) Execute(state *DSLObjectState, det *types.Detection, ctx *RuleContext, evalCtx *EvalContext) *RuleEvent {
	if evalCtx.Frame == nil {
		return nil
	}

	channelID := evalCtx.ChannelID
	if channelID == "" {
		channelID = "unknown"
	}

	snapDir := filepath.Join(".", "data", "event_snapshots", channelID)
	if err := os.MkdirAll(snapDir, 0755); err != nil {
		logger.Warnw("snapshot: failed to create dir", "error", err)
		return nil
	}

	ts := evalCtx.Timestamp.Format("20060102_150405")
	trackID := 0
	if det != nil {
		trackID = det.TrackID
	}
	baseName := fmt.Sprintf("%s_%s_%d", ts, a.ruleID, trackID)

	ext := ".jpg"
	if a.Format == "png" {
		ext = ".png"
	}
	quality := a.Quality
	if quality <= 0 || quality > 100 {
		quality = 85
	}

	needsAnnotation := a.DrawROI || a.DrawBbox || a.DrawKeypoints || a.DrawLabel

	var rawRelPath string
	if a.SaveRaw || needsAnnotation {
		rawFilename := baseName + ext
		rawRelPath = channelID + "/" + rawFilename
		rawSnapPath := filepath.Join(snapDir, rawFilename)
		if err := saveImage(evalCtx.Frame, rawSnapPath, a.Format, quality); err != nil {
			logger.Warnw("snapshot: failed to save raw image", "error", err)
			return nil
		}
	}

	var annotatedRelPath string
	if needsAnnotation {
		// drawAnnotations 保证返回非 nil 图像（内部 image.NewRGBA + draw.Draw）
		annotated := a.drawAnnotations(det, evalCtx)
		annotatedFilename := baseName + "_annotated" + ext
		annotatedRelPath = channelID + "/" + annotatedFilename
		annotatedSnapPath := filepath.Join(snapDir, annotatedFilename)
		if err := saveImage(annotated, annotatedSnapPath, a.Format, quality); err != nil {
			logger.Warnw("snapshot: failed to save annotated image", "error", err)
		}
	}

	if state != nil {
		if annotatedRelPath != "" {
			state.SetAttribute("snapshot_path", annotatedRelPath)
			state.SetAttribute("snapshot_raw_path", rawRelPath)
		} else if rawRelPath != "" {
			state.SetAttribute("snapshot_path", rawRelPath)
		}
	}

	logger.Debugw("snapshot: images saved",
		"rawPath", rawRelPath,
		"annotatedPath", annotatedRelPath,
		"channelID", channelID,
		"trackID", trackID,
	)

	return nil
}

func (a *SnapshotAction) drawAnnotations(triggerDet *types.Detection, evalCtx *EvalContext) image.Image {
	src := evalCtx.Frame
	bounds := src.Bounds()
	img := image.NewRGBA(bounds)
	draw.Draw(img, bounds, src, bounds.Min, draw.Src)

	// Use actual image dimensions for coordinate conversion, not evalCtx.FrameWidth/Height
	// which may be stale or from a different resolution path.
	fw := bounds.Dx()
	fh := bounds.Dy()

	if a.DrawROI && evalCtx.ROIMgr != nil {
		a.drawROIs(img, evalCtx, fw, fh)
	}

	if a.DrawBbox || a.DrawLabel || a.DrawKeypoints {
		a.drawDetections(img, triggerDet, evalCtx)
	}

	return img
}

func (a *SnapshotAction) drawROIs(img draw.Image, evalCtx *EvalContext, fw, fh int) {
	roiGetter, ok := evalCtx.ROIMgr.(interface {
		GetAllRegions() []*types.ROI
	})
	if !ok {
		return
	}

	regions := roiGetter.GetAllRegions()
	for _, roi := range regions {
		if len(roi.Polygon) < 3 {
			continue
		}
		pixelPoints := make([]image.Point, len(roi.Polygon))
		for i, pt := range roi.Polygon {
			pixelPoints[i] = image.Point{
				X: pt.X * fw / 10000,
				Y: pt.Y * fh / 10000,
			}
		}
		roiColor := color.RGBA{R: 255, G: 0, B: 0, A: 180}
		utils.DrawROI(img, pixelPoints, roiColor)
		if a.DrawLabel && len(pixelPoints) > 0 {
			utils.DrawText(img, roi.Name, pixelPoints[0], roiColor)
		}
	}
}

func (a *SnapshotAction) drawDetections(img draw.Image, triggerDet *types.Detection, evalCtx *EvalContext) {
	var drawDets []utils.Detection

	if a.DrawAllDetections && len(evalCtx.Detections) > 0 {
		drawDets = make([]utils.Detection, 0, len(evalCtx.Detections))
		for _, det := range evalCtx.Detections {
			drawDets = append(drawDets, det)
		}
	} else if triggerDet != nil {
		drawDets = []utils.Detection{triggerDet}
	}

	if len(drawDets) == 0 {
		return
	}

	cfg := &utils.DrawConfig{
		DrawBbox:       a.DrawBbox,
		DrawLabel:      a.DrawLabel,
		DrawConfidence: a.DrawLabel,
		DrawKeyPoints:  a.DrawKeypoints,
		DrawSkeleton:   a.DrawKeypoints,
		LineThickness:  2,
		MinBoxSize:     10,
		KeyPointRadius: 4,
		KeyPointThresh: 0.5,
	}

	utils.DrawDetectionsWithConfig(img, drawDets, cfg)
}

func saveImage(img image.Image, path string, format string, quality int) error {
	if format == "png" {
		return savePNG(img, path)
	}
	return saveJPEG(img, path, quality)
}

func saveJPEG(img image.Image, path string, quality int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
}

func savePNG(img image.Image, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
