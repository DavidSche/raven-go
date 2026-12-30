package scenario

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// TestCrossChannelPackageLanding 守护跨通道规则场景包落地链路（专利创新点 05 实施例支撑）：
// 占位符替换（channel:${契约KEY}:类别 → 实际通道 ID）
// → ManifestRuleToRuleDef 转换 → LoadRulesFromScenario 装载解析。
// 对应 scene_packages/cross_perimeter_defense 与 cross_parking_gathering 两个跨通道场景包。
func TestCrossChannelPackageLanding(t *testing.T) {
	dirs := []string{"cross_perimeter_defense", "cross_parking_gathering"}
	for _, dir := range dirs {
		path := filepath.Join("..", "..", "scene_packages", dir, "manifest.json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: read manifest: %v", dir, err)
		}

		// 1. 契约 key → 实际通道 ID 绑定
		var peek struct {
			RequiredChannels []ChannelContract `json:"required_channels"`
		}
		if err := json.Unmarshal(data, &peek); err != nil {
			t.Fatalf("%s: peek required_channels: %v", dir, err)
		}
		bindings := NewPlaceholderBindings()
		for i, ch := range peek.RequiredChannels {
			bindings.Channels[ch.Key] = "cam_00" + string(rune('0'+i))
		}

		// 2. 占位符替换：channel:${KEY}:class → channel:<实际ID>:class
		resolved, err := ResolveManifestPlaceholders(data, bindings)
		if err != nil {
			t.Fatalf("%s: resolve placeholders: %v", dir, err)
		}
		for _, ch := range peek.RequiredChannels {
			if !bytes.Contains(resolved, []byte("channel:"+bindings.Channels[ch.Key]+":")) {
				t.Fatalf("%s: resolved manifest missing channel:%s:", dir, bindings.Channels[ch.Key])
			}
			if bytes.Contains(resolved, []byte("channel:${"+ch.Key+"}")) {
				t.Fatalf("%s: placeholder not resolved for %s", dir, ch.Key)
			}
		}

		// 3. ManifestRuleToRuleDef 转换
		var m Manifest
		if err := json.Unmarshal(resolved, &m); err != nil {
			t.Fatalf("%s: manifest unmarshal: %v", dir, err)
		}
		rules := make([]*model.RuleDef, 0, len(m.Rules))
		for _, mr := range m.Rules {
			rules = append(rules, ManifestRuleToRuleDef(mr, "cam_000"))
		}

		// 4. LoadRulesFromScenario 装载（stateStore/eventBus 传 nil，装载阶段不评估）
		eng := NewScenarioRuleEngine(nil, nil)
		eng.LoadRulesFromScenario(&model.Scenario{ID: "sc_verify_" + dir, Rules: rules})

		eng.ruleMu.RLock()
		loaded := len(eng.rules)
		minConditions := -1
		for _, r := range eng.rules {
			if minConditions == -1 || len(r.Conditions) < minConditions {
				minConditions = len(r.Conditions)
			}
		}
		eng.ruleMu.RUnlock()

		if loaded != len(m.Rules) {
			t.Fatalf("%s: loaded %d rules, want %d", dir, loaded, len(m.Rules))
		}
		if minConditions < 2 {
			t.Fatalf("%s: expected >=2 cross-channel conditions per rule, got %d", dir, minConditions)
		}
	}
}
