package cvat

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/types"
	"github.com/DavidSche/raven-go/pkg/utils"
)

// ============================================================
// 工具函数
// ============================================================

// getWebhookVerifier 返回 Webhook 签名验证器（懒加载）。
// secret 为空时返回 nil，通知调用方跳过验证。
func (d *CvatDriver) getWebhookVerifier(secret string) integration.SignatureVerifier {
	if secret == "" {
		return nil
	}
	if d.webhookVerifier == nil {
		verifier, err := NewCVATHMACVerifier(secret)
		if err != nil {
			d.log.Errorw("failed to create webhook verifier", "error", err)
			return nil
		}
		d.webhookVerifier = verifier
	}
	return d.webhookVerifier
}

func generateHandleID() string {
	return fmt.Sprintf("ann_%d", time.Now().UnixNano())
}

func sha256Sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

// maskToContourPoints 将分割掩码转换为多边形轮廓点（像素坐标）
// 使用 Moore 邻域轮廓追踪算法精确提取掩码外轮廓
func maskToContourPoints(mask *image.Gray, imgW, imgH int) []float64 {
	contour := utils.FindContour(mask)
	if len(contour) < 3 {
		return nil
	}

	// Douglas-Peucker 简化：epsilon=1.0 像素，几乎不损失精度但能去除共线冗余点
	simplified := utils.DouglasPeucker(contour, 1.0)

	// 将轮廓点转为 float64 坐标
	points := make([]float64, 0, len(simplified)*2)
	for _, p := range simplified {
		points = append(points, float64(p.X), float64(p.Y))
	}

	return points
}

// keypointsToPoints 将关键点列表转换为 CVAT points 格式 [x1,y1,x2,y2,...]
func keypointsToPoints(kps []types.KeyPoint) []float64 {
	points := make([]float64, 0, len(kps)*2)
	for _, kp := range kps {
		points = append(points, float64(kp.X), float64(kp.Y))
	}
	return points
}

// keypointsToSkeletonElements 将关键点映射到 CVAT skeleton 子形状
func keypointsToSkeletonElements(kps []types.KeyPoint, sublabels []Label, frame int) []SubLabeledShape {
	elements := make([]SubLabeledShape, 0, len(sublabels))

	for i, sub := range sublabels {
		if i < len(kps) {
			kp := kps[i]
			elements = append(elements, SubLabeledShape{
				Type:    ShapeTypePoints,
				LabelID: sub.ID,
				Frame:   frame,
				Points:  []float64{float64(kp.X), float64(kp.Y)},
				Source:  "auto",
				Group:   0,
				ZOrder:  0,
				Outside: kp.Score < 0.1, // 低置信度标记为 outside
			})
		} else {
			// 缺失的关键点
			elements = append(elements, SubLabeledShape{
				Type:    ShapeTypePoints,
				LabelID: sub.ID,
				Frame:   frame,
				Points:  []float64{0, 0},
				Source:  "auto",
				Group:   0,
				ZOrder:  0,
				Outside: true,
			})
		}
	}

	return elements
}

func getString(m map[string]any, key, def string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return def
}

func getFloat(m map[string]any, key string, def float64) float64 {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			return n
		case float32:
			return float64(n)
		case int:
			return float64(n)
		}
	}
	return def
}

func getInt(m map[string]any, key string, def int) int {
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case int:
			return n
		case float64:
			return int(n)
		}
	}
	return def
}

func getBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}
