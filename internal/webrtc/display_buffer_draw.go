package webrtc

import (
	"image"
	"image/draw"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// drawOverlayWithConfig 在帧上绘制检测结果，使用传入的配置
func (b *FrameDisplayBuffer) drawOverlayWithConfig(img *image.RGBA, dets []*types.Detection, predicted bool, drawConfigMap map[string]any) *image.RGBA {
	if len(dets) == 0 {
		return img
	}

	cfg := b.parseDrawConfig(drawConfigMap)

	result := image.NewRGBA(img.Bounds())
	draw.Draw(result, img.Bounds(), img, image.Point{}, draw.Src)

	detections := make([]utils.Detection, len(dets))
	for i, det := range dets {
		detections[i] = det
	}

	if predicted {
		utils.DrawDetectionsWithStyle(result, detections, cfg, utils.PredictedDrawStyle())
	} else {
		utils.DrawDetectionsWithConfig(result, detections, cfg)
	}

	if cfg.DrawKeyPoints || cfg.DrawSkeleton {
		for _, det := range dets {
			if len(det.KeyPoints) > 0 {
				if cfg.DrawSkeleton {
					utils.DrawSkeleton(result, det.KeyPoints, cfg.KeyPointThresh)
				}
				if cfg.DrawKeyPoints {
					utils.DrawKeyPoints(result, det.KeyPoints, cfg.KeyPointRadius, cfg.KeyPointThresh)
				}
			}
		}
	}

	// Draw proximity HUD panel
	if cfg.DrawProximityHUD {
		utils.DrawProximityHUD(result, detections, cfg)
	}

	return result
}

func (b *FrameDisplayBuffer) drawHeldOverlayWithConfig(img *image.RGBA, dets []*types.Detection, drawConfigMap map[string]any) *image.RGBA {
	if len(dets) == 0 {
		return img
	}

	cfg := b.parseDrawConfig(drawConfigMap)

	result := image.NewRGBA(img.Bounds())
	draw.Draw(result, img.Bounds(), img, image.Point{}, draw.Src)

	detections := make([]utils.Detection, len(dets))
	for i, det := range dets {
		detections[i] = det
	}

	utils.DrawDetectionsWithStyle(result, detections, cfg, utils.DrawStyle{
		Alpha:       0.35,
		LabelSuffix: " ≈",
		Dashed:      true,
	})

	if cfg.DrawKeyPoints || cfg.DrawSkeleton {
		for _, det := range dets {
			if len(det.KeyPoints) > 0 {
				if cfg.DrawSkeleton {
					utils.DrawSkeleton(result, det.KeyPoints, cfg.KeyPointThresh)
				}
				if cfg.DrawKeyPoints {
					utils.DrawKeyPoints(result, det.KeyPoints, cfg.KeyPointRadius, cfg.KeyPointThresh)
				}
			}
		}
	}

	return result
}

// parseDrawConfig 从 map[string]any 解析 DrawConfig
func (b *FrameDisplayBuffer) parseDrawConfig(m map[string]any) *utils.DrawConfig {
	cfg := &utils.DrawConfig{
		DrawBbox:       true,
		DrawLabel:      true,
		DrawConfidence: true,
		LineThickness:  2,
		MinBoxSize:     10,
	}
	if m == nil {
		return cfg
	}
	if v, ok := m["draw_bbox"].(bool); ok {
		cfg.DrawBbox = v
	}
	if v, ok := m["draw_label"].(bool); ok {
		cfg.DrawLabel = v
	}
	if v, ok := m["draw_conf"].(bool); ok {
		cfg.DrawConfidence = v
	}
	if v, ok := m["draw_mask"].(bool); ok {
		cfg.DrawMask = v
	}
	if v, ok := m["draw_keypoints"].(bool); ok {
		cfg.DrawKeyPoints = v
	}
	if v, ok := m["draw_skeleton"].(bool); ok {
		cfg.DrawSkeleton = v
	}
	if v, ok := m["keypoint_radius"].(int); ok {
		cfg.KeyPointRadius = v
	}
	if v, ok := m["keypoint_thresh"].(float32); ok {
		cfg.KeyPointThresh = v
	} else if v, ok := m["keypoint_thresh"].(float64); ok {
		cfg.KeyPointThresh = float32(v)
	}
	if v, ok := m["line_thickness"].(int); ok {
		cfg.LineThickness = v
	}
	if v, ok := m["font_scale"].(float64); ok {
		cfg.FontScale = v
	} else if v, ok := m["font_scale"].(float32); ok {
		cfg.FontScale = float64(v)
	}
	if v, ok := m["draw_proximity"].(bool); ok {
		cfg.DrawProximity = v
	}
	if v, ok := m["draw_proximity_hud"].(bool); ok {
		cfg.DrawProximityHUD = v
	}
	if v, ok := m["draw_depth_pip"].(bool); ok {
		cfg.DrawDepthPiP = v
	}
	if v, ok := m["depth_pip_scale"].(float64); ok {
		cfg.DepthPiPScale = v
	} else if v, ok := m["depth_pip_scale"].(float32); ok {
		cfg.DepthPiPScale = float64(v)
	}
	if cfg.DepthPiPScale == 0 {
		cfg.DepthPiPScale = 0.22
	}
	if v, ok := m["proximity_safe_ratio"].(float64); ok {
		cfg.ProximitySafeRatio = v
	} else if v, ok := m["proximity_safe_ratio"].(float32); ok {
		cfg.ProximitySafeRatio = float64(v)
	}
	if cfg.ProximitySafeRatio == 0 {
		cfg.ProximitySafeRatio = 0.15
	}
	if v, ok := m["proximity_danger_ratio"].(float64); ok {
		cfg.ProximityDangerRatio = v
	} else if v, ok := m["proximity_danger_ratio"].(float32); ok {
		cfg.ProximityDangerRatio = float64(v)
	}
	if cfg.ProximityDangerRatio == 0 {
		cfg.ProximityDangerRatio = 0.70
	}
	return cfg
}

// drawOverlay 在帧上绘制检测结果
func (b *FrameDisplayBuffer) drawOverlay(img *image.RGBA, dets []*types.Detection, predicted bool) *image.RGBA {
	if len(dets) == 0 {
		return img
	}

	result := image.NewRGBA(img.Bounds())
	draw.Draw(result, img.Bounds(), img, image.Point{}, draw.Src)

	cfg := b.drawConfig
	if cfg == nil {
		cfg = &utils.DrawConfig{
			DrawBbox:       true,
			DrawLabel:      true,
			DrawConfidence: true,
			LineThickness:  2,
			MinBoxSize:     10,
		}
	}

	// M20: 使用 zapcore.Check 懒构造
	if ce := b.log.Desugar().Check(zapcore.DebugLevel, "drawOverlay starting"); ce != nil {
		ce.Write(
			zap.Int("detectionCount", len(dets)),
			zap.Bool("predicted", predicted),
			zap.Bool("drawBbox", cfg.DrawBbox),
			zap.Bool("drawKeyPoints", cfg.DrawKeyPoints),
			zap.Bool("drawSkeleton", cfg.DrawSkeleton),
			zap.Int("keyPointRadius", cfg.KeyPointRadius),
			zap.Float64("keyPointThresh", float64(cfg.KeyPointThresh)),
		)
	}

	detections := make([]utils.Detection, len(dets))
	keyPointCount := 0
	poseDetectionCount := 0
	var firstDetWithKp *types.Detection
	for i, det := range dets {
		detections[i] = det
		if len(det.KeyPoints) > 0 {
			keyPointCount++
			if firstDetWithKp == nil {
				firstDetWithKp = det
			}
			if keyPointCount <= 3 {
				b.log.Debugw("detection has keypoints",
					"index", i,
					"keyPointCount", len(det.KeyPoints),
					"firstKp", det.KeyPoints[0],
				)
			}
		}
		if _, ok := interface{}(det).(utils.PoseDetection); ok {
			poseDetectionCount++
		}
	}

	if firstDetWithKp != nil && len(firstDetWithKp.KeyPoints) > 0 {
		kpScores := make([]float32, len(firstDetWithKp.KeyPoints))
		for i, kp := range firstDetWithKp.KeyPoints {
			kpScores[i] = kp.Score
		}
		drawable, lowScore, outOfBounds := utils.CountDrawableKeyPoints(firstDetWithKp.KeyPoints, cfg.KeyPointThresh, result.Bounds())
		b.log.Debugw("first detection keypoints detail",
			"box", firstDetWithKp.Box,
			"keyPointScores", kpScores,
			"drawable", drawable,
			"lowScore", lowScore,
			"outOfBounds", outOfBounds,
		)
	}

	if keyPointCount > 0 {
		b.log.Debugw("drawOverlay keypoints summary",
			"totalDetections", len(dets),
			"detectionsWithKeypoints", keyPointCount,
			"poseDetectionCount", poseDetectionCount,
			"drawKeyPoints", cfg.DrawKeyPoints,
			"drawSkeleton", cfg.DrawSkeleton,
			"keyPointRadius", cfg.KeyPointRadius,
			"keyPointThresh", cfg.KeyPointThresh,
			"imgBounds", result.Bounds(),
		)
	}

	if predicted {
		utils.DrawDetectionsWithStyle(result, detections, cfg, utils.PredictedDrawStyle())
	} else {
		utils.DrawDetectionsWithConfig(result, detections, cfg)
	}

	if cfg.DrawKeyPoints || cfg.DrawSkeleton {
		totalKpDrawn := 0
		totalSkeletonDrawn := 0
		for _, det := range dets {
			if len(det.KeyPoints) > 0 {
				if cfg.DrawSkeleton {
					totalSkeletonDrawn += utils.DrawSkeleton(result, det.KeyPoints, cfg.KeyPointThresh)
				}
				if cfg.DrawKeyPoints {
					totalKpDrawn += utils.DrawKeyPoints(result, det.KeyPoints, cfg.KeyPointRadius, cfg.KeyPointThresh)
				}
			}
		}
		if totalKpDrawn > 0 || totalSkeletonDrawn > 0 {
			b.log.Debugw("drawOverlay keypoints drawn directly",
				"detectionCount", len(dets),
				"totalKpDrawn", totalKpDrawn,
				"totalSkeletonDrawn", totalSkeletonDrawn,
			)
		}
	}

	return result
}
