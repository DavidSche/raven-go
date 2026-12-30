package stages

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/DavidSche/raven-go/internal/pipeline/core"
	"github.com/DavidSche/raven-go/pkg/types"
)

// The plan requires that generic event/log/persistence serializers never
// carry AnomalyMap. AnomalySummary is the runtime carrier that feeds generic
// JSON paths; its AnomalyMap field must be excluded from MarshalJSON output.
func TestAnomalySummaryJSONDoesNotCarryAnomalyMap(t *testing.T) {
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		Threshold:   0.2,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "anomaly_map") {
		t.Fatalf("generic AnomalySummary serialization leaked anomaly_map: %s", data)
	}
}

// The anomaly overlay rendering contract is the only explicit path that
// forwards the map to the client data contract. Its JSON must include it.
func TestAnomalyOverlayResultJSONCarriesAnomalyMap(t *testing.T) {
	result := &AnomalyOverlayResult{
		Score:       0.9,
		IsAnomalous: true,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "anomaly_map") {
		t.Fatalf("explicit overlay contract must carry anomaly_map: %s", data)
	}
}

func TestAnomalyOverlayStage_DropsOversizedMap(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{
		Alpha:         0.4,
		Colormap:      "jet",
		OnlyAnomalous: true,
		MaxMapPixels:  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3},
	}
	ctx := anomalyOverlayContext(summary)
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}
	render := core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay)
	if render == nil {
		t.Fatal("overlay result should still forward identity metadata")
	}
	if render.AnomalyMap != nil {
		t.Fatalf("oversized map must be dropped from the rendering contract, got %d elements", len(render.AnomalyMap))
	}
	if render.MapWidth != 2 || render.MapHeight != 2 || render.Score != 0.9 {
		t.Fatalf("identity metadata must survive the size limit: %+v", render)
	}
}

func TestAnomalyOverlayStage_ForwardsMapWithinLimit(t *testing.T) {
	stage, err := NewAnomalyOverlayStage(&AnomalyOverlayConfig{
		Alpha:         0.4,
		Colormap:      "jet",
		OnlyAnomalous: true,
		MaxMapPixels:  4,
	})
	if err != nil {
		t.Fatal(err)
	}
	summary := &types.AnomalySummary{
		Score:       0.9,
		IsAnomalous: true,
		MapWidth:    2,
		MapHeight:   2,
		AnomalyMap:  []float32{0.1, 0.2, 0.3, 0.4},
	}
	ctx := anomalyOverlayContext(summary)
	if err := stage.Process(ctx); err != nil {
		t.Fatal(err)
	}
	render := core.GetStageData[AnomalyOverlayResult](ctx, core.StageAnomalyOverlay)
	if render == nil || len(render.AnomalyMap) != 4 {
		t.Fatalf("map within limit must be forwarded, got %+v", render)
	}
}

func TestAnomalyOverlayResultJSONMapIsRowMajorFlat(t *testing.T) {
	result := &AnomalyOverlayResult{
		MapWidth:   2,
		MapHeight:  2,
		AnomalyMap: []float32{0, 0.25, 0.5, 1},
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		AnomalyMap []float32 `json:"anomaly_map"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	want := []float64{0, 0.25, 0.5, 1}
	if len(decoded.AnomalyMap) != len(want) {
		t.Fatalf("flat map length = %d, want %d", len(decoded.AnomalyMap), len(want))
	}
	for i, value := range want {
		if got := float64(decoded.AnomalyMap[i]); got != value {
			t.Fatalf("flat map[%d] = %v, want %v", i, got, value)
		}
	}
}
