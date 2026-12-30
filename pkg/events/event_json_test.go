package events

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/pkg/types"
)

// ─── Event JSON 序列化（SA1026 回归）────────────────────
//
// Event 含 ROI.Rules[].Trigger（func 字段），若未排除会导致 json.Marshal 报错，
// 从而使 webhook/websocket 推送完全失效。
func TestEventMarshal_WithFuncTriggerField(t *testing.T) {
	evt := &Event{
		Type:      EventType("detect"),
		ChannelID: "ch1",
		Timestamp: time.Now(),
		ROI: &types.ROI{
			ID:   "roi1",
			Name: "zone",
			Rules: []types.ROIRule{
				{Name: "r1", Type: "enter", Trigger: func(*types.Detection, *types.ROI) bool { return true }},
			},
		},
	}

	data, err := json.Marshal(evt)
	if err != nil {
		t.Fatalf("json.Marshal(event with func Trigger) failed: %v", err)
	}
	// 锁定 JSON 契约：ROI 字段为 camelCase（id/name/rules），Trigger（func）必须排除
	for _, want := range []string{`"id":"roi1"`, `"name":"zone"`, `"rules"`, `"type":"detect"`, `"channel_id":"ch1"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("serialized event missing %s: %s", want, string(data))
		}
	}
	if strings.Contains(string(data), "Trigger") || strings.Contains(string(data), "trigger") {
		t.Errorf("func Trigger field should be excluded from JSON: %s", string(data))
	}
}
