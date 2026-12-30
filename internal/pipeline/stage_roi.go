package pipeline

import (
	"image"
	"image/draw"

	"github.com/DavidSche/raven-go/internal/pipeline/stages"
	"github.com/DavidSche/raven-go/pkg/types"
)

// CropROI extracts a sub-image from the given bounds.
func CropROI(img image.Image, box image.Rectangle) image.Image {
	bounds := img.Bounds()
	clippedBox := box.Intersect(bounds)
	if clippedBox.Empty() {
		return nil
	}

	w := clippedBox.Dx()
	h := clippedBox.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), img, clippedBox.Min, draw.Src)
	return dst
}

// DetectionsToRegions converts detections to DetectedRegion slices for AIDataBus.
func DetectionsToRegions(detections []*types.Detection, sourceTask string) []*stages.DetectedRegion {
	regions := make([]*stages.DetectedRegion, 0, len(detections))
	for _, det := range detections {
		if det.TrackID <= 0 {
			continue
		}
		regions = append(regions, &stages.DetectedRegion{
			Label:      det.ClassName,
			Box:        det.Box,
			Score:      det.Score,
			TrackID:    int64(det.TrackID),
			SourceTask: sourceTask,
		})
	}
	return regions
}
