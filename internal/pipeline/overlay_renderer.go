package pipeline

import (
	"image"
	"image/draw"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// renderOverlayFrame composites the video frame with overlay detections,
// key-points, skeleton, and proximity HUD. Returns the rendered RGBA image.
func renderOverlayFrame(
	frameImage image.Image,
	fps float64,
	overlayCache *types.OverlayCache,
	channelID string,
	overlayMaxAge time.Duration,
	drawConfigFn func(map[string]any) *utils.DrawConfig,
) *image.RGBA {
	imgCopy := image.NewRGBA(frameImage.Bounds())
	draw.Draw(imgCopy, frameImage.Bounds(), frameImage, image.Point{}, draw.Src)
	utils.DrawFPS(imgCopy, fps)

	if overlayCache != nil {
		if overlayData := overlayCache.Get(channelID); overlayData != nil {
			if age := time.Since(overlayData.Timestamp); age < overlayMaxAge && len(overlayData.Detections) > 0 {
				drawCfg := drawConfigFn(overlayData.DrawConfig)
				detections := make([]utils.Detection, len(overlayData.Detections))
				for i, det := range overlayData.Detections {
					detections[i] = det
				}
				utils.DrawDetectionsWithConfig(imgCopy, detections, drawCfg)
				if drawCfg.DrawKeyPoints || drawCfg.DrawSkeleton {
					for _, det := range overlayData.Detections {
						if len(det.KeyPoints) > 0 {
							if drawCfg.DrawSkeleton {
								utils.DrawSkeleton(imgCopy, det.KeyPoints, drawCfg.KeyPointThresh)
							}
							if drawCfg.DrawKeyPoints {
								utils.DrawKeyPoints(imgCopy, det.KeyPoints, drawCfg.KeyPointRadius, drawCfg.KeyPointThresh)
							}
						}
					}
				}
				if drawCfg.DrawProximityHUD {
					utils.DrawProximityHUD(imgCopy, detections, drawCfg)
				}
			}
		}
	}

	return imgCopy
}
