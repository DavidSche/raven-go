package scenario

import (
	"image"
	"image/color"
	"sync"

	"go.uber.org/zap"

	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

type OverlayLayer int

const (
	LayerROI        OverlayLayer = 0
	LayerSegment    OverlayLayer = 1
	LayerBBox       OverlayLayer = 2
	LayerSkeleton   OverlayLayer = 3
	LayerTrajectory OverlayLayer = 4
	LayerEvent      OverlayLayer = 5
	LayerLabel      OverlayLayer = 6
	LayerHUD        OverlayLayer = 7
)

type OverlayDrawFunc func(img *image.RGBA)

type OverlayLayerEntry struct {
	Layer OverlayLayer
	Draw  OverlayDrawFunc
}

type DrawConfig struct {
	DrawBbox       bool
	DrawLabel      bool
	DrawConfidence bool
	DrawSkeleton   bool
	DrawKeyPoints  bool
	DrawMask       bool
	DrawROI        bool
	DrawTrajectory bool
	DrawEvent      bool
	LineThickness  int
	FontScale      float64
	KeyPointRadius int
	KeyPointThresh float32
	EMAAlpha       float64
	EMAMaxAge      int
}

func DefaultDrawConfig() DrawConfig {
	return DrawConfig{
		DrawBbox:       true,
		DrawLabel:      true,
		DrawConfidence: true,
		DrawSkeleton:   true,
		DrawKeyPoints:  true,
		DrawMask:       false,
		DrawROI:        true,
		DrawTrajectory: false,
		DrawEvent:      true,
		LineThickness:  2,
		FontScale:      0.45,
		KeyPointRadius: 4,
		KeyPointThresh: 0.5,
		EMAAlpha:       0.75,
		EMAMaxAge:      45,
	}
}

type AIOverlayComposer struct {
	ChannelID  string
	Config     DrawConfig
	roiManager ROIProvider
	mu         sync.RWMutex
	log        *zap.SugaredLogger
}

type ROIProvider interface {
	GetAllRegions() []*types.ROI
	GetRegionsByScenario(scenarioID string) []*types.ROI
}

var ScenarioPalette = []color.RGBA{
	{R: 0, G: 255, B: 128, A: 128},
	{R: 255, G: 128, B: 0, A: 128},
	{R: 0, G: 180, B: 255, A: 128},
	{R: 255, G: 64, B: 128, A: 128},
	{R: 180, G: 255, B: 0, A: 128},
	{R: 128, G: 64, B: 255, A: 128},
	{R: 255, G: 255, B: 0, A: 128},
	{R: 0, G: 255, B: 255, A: 128},
}

func ScenarioColor(scenarioIdx int) color.RGBA {
	if scenarioIdx < 0 {
		return color.RGBA{R: 0, G: 255, B: 0, A: 128}
	}
	return ScenarioPalette[scenarioIdx%len(ScenarioPalette)]
}

func NewAIOverlayComposer(channelID string, cfg DrawConfig, roiMgr ROIProvider) *AIOverlayComposer {
	return &AIOverlayComposer{
		ChannelID:  channelID,
		Config:     cfg,
		roiManager: roiMgr,
		log: logger.With(
			zap.String("component", "ai_overlay_composer"),
			zap.String("channelID", channelID),
		),
	}
}

// Compose 在帧上绘制 overlay 层。
// skipDetections=true 时仅绘制 ROI 和 FPS 等非检测层，跳过 bbox/skeleton/label 等
// 检测相关层。当 DisplayBuffer 可用时传入 true，由 DisplayBuffer 负责精确的检测框绘制，
// 避免同一帧上叠加两套位置不同的检测框（缓存框 vs 元数据框）导致"双框"问题。
func (c *AIOverlayComposer) Compose(img *image.RGBA, cache *OverlayFrameCache, fps float64, activeScenarios []types.ScenarioInfo, skipDetections bool) {
	if img == nil {
		return
	}

	c.mu.RLock()
	cfg := c.Config
	c.mu.RUnlock()

	var detections []*types.Detection
	if !skipDetections {
		detections = cache.GetAll()
	}

	var layers []OverlayLayerEntry

	if cfg.DrawROI && c.roiManager != nil {
		if len(activeScenarios) > 0 {
			for idx, sc := range activeScenarios {
				regions := c.roiManager.GetRegionsByScenario(sc.ID)
				if len(regions) == 0 {
					continue
				}
				roiColor := ScenarioColor(idx)
				layers = append(layers, OverlayLayerEntry{
					Layer: LayerROI,
					Draw: func(img *image.RGBA) {
						for _, roi := range regions {
							if len(roi.Polygon) < 3 {
								continue
							}
							utils.DrawROI(img, roi.Polygon, roiColor)
						}
					},
				})
			}
		} else {
			regions := c.roiManager.GetAllRegions()
			if len(regions) > 0 {
				layers = append(layers, OverlayLayerEntry{
					Layer: LayerROI,
					Draw: func(img *image.RGBA) {
						for _, roi := range regions {
							if len(roi.Polygon) < 3 {
								continue
							}
							utils.DrawROI(img, roi.Polygon, color.RGBA{R: 0, G: 255, B: 0, A: 128})
						}
					},
				})
			}
		}
	}

	drawDets := make([]utils.Detection, len(detections))
	for i, det := range detections {
		drawDets[i] = det
	}

	if len(detections) > 0 {
		drawCfg := utils.DrawConfig{
			DrawBbox:       cfg.DrawBbox,
			DrawLabel:      cfg.DrawLabel,
			DrawConfidence: cfg.DrawConfidence,
			DrawMask:       cfg.DrawMask,
			DrawKeyPoints:  cfg.DrawKeyPoints,
			DrawSkeleton:   cfg.DrawSkeleton,
			KeyPointRadius: cfg.KeyPointRadius,
			KeyPointThresh: cfg.KeyPointThresh,
			LineThickness:  cfg.LineThickness,
			FontScale:      cfg.FontScale,
			EMAAlpha:       cfg.EMAAlpha,
			EMAMaxAge:      cfg.EMAMaxAge,
		}

		if cfg.DrawMask {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerSegment,
				Draw: func(img *image.RGBA) {
					utils.DrawMasks(img, drawDets, &drawCfg)
				},
			})
		}

		if cfg.DrawBbox {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerBBox,
				Draw: func(img *image.RGBA) {
					utils.DrawBoundingBoxes(img, drawDets, &drawCfg)
				},
			})
		}

		if cfg.DrawSkeleton {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerSkeleton,
				Draw: func(img *image.RGBA) {
					utils.DrawSkeletons(img, drawDets, &drawCfg)
				},
			})
		}

		if cfg.DrawTrajectory {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerTrajectory,
				Draw: func(img *image.RGBA) {
					utils.DrawTrajectories(img, drawDets, &drawCfg)
				},
			})
		}

		if cfg.DrawLabel {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerLabel,
				Draw: func(img *image.RGBA) {
					utils.DrawLabels(img, drawDets, &drawCfg)
				},
			})
		}

		if cfg.DrawEvent {
			layers = append(layers, OverlayLayerEntry{
				Layer: LayerEvent,
				Draw: func(img *image.RGBA) {
					utils.DrawEvents(img, drawDets, &utils.DrawConfig{
						LineThickness: cfg.LineThickness,
						FontScale:     cfg.FontScale,
					})
				},
			})
		}
	}

	if fps > 0 {
		layers = append(layers, OverlayLayerEntry{
			Layer: LayerHUD,
			Draw: func(img *image.RGBA) {
				utils.DrawFPS(img, fps)
			},
		})
	}

	sortLayers(layers)
	for _, entry := range layers {
		entry.Draw(img)
	}
}

func sortLayers(layers []OverlayLayerEntry) {
	for i := 1; i < len(layers); i++ {
		for j := i; j > 0 && layers[j].Layer < layers[j-1].Layer; j-- {
			layers[j], layers[j-1] = layers[j-1], layers[j]
		}
	}
}

func (c *AIOverlayComposer) UpdateConfig(cfg DrawConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Config = cfg
}
