package scenario

import (
	"fmt"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/pipeline/engine"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/types"
)

// benchChannels 生成通道 ID 列表
func benchChannels(n int) []string {
	chs := make([]string, n)
	for i := range chs {
		chs[i] = fmt.Sprintf("cam_%03d", i)
	}
	return chs
}

// benchRules 构造跨通道规则集（每个条件引用 channel:<通道>:<类别>）
func benchRules(numRules, condsPerRule int, channels []string, cooldownSec int) []*model.RuleDef {
	rules := make([]*model.RuleDef, 0, numRules)
	for i := 0; i < numRules; i++ {
		all := make([]model.RuleCondition, 0, condsPerRule)
		for c := 0; c < condsPerRule; c++ {
			ch := channels[(i*2+c)%len(channels)]
			cls := "person"
			if c%2 == 1 {
				cls = "vehicle"
			}
			all = append(all, model.RuleCondition{
				Fact:     "channel:" + ch + ":" + cls,
				Operator: "gt",
				Value:    2,
			})
		}
		r := &model.RuleDef{
			ID:      fmt.Sprintf("rule_%03d", i),
			Name:    fmt.Sprintf("rule_%03d", i),
			Enabled: true,
			When:    model.RuleCondition{All: all},
			Then:    []model.ActionRef{{Action: "alert", Params: map[string]any{"event_type": "bench"}}},
		}
		if cooldownSec > 0 {
			r.Aggregate = &model.AggregateDef{Type: "count", WindowSec: cooldownSec}
		}
		rules = append(rules, r)
	}
	return rules
}

// benchStateStore 构造通道状态数据源（每通道 person 8 + vehicle 3）。
// 直接写入 states map 时需持锁，避免与 NewChannelStateStore 启动的
// cleanupLoop（每 10s 加锁遍历清理）产生数据竞争。
func benchStateStore(channels []string) *ChannelStateStore {
	ss := NewChannelStateStore()
	now := time.Now()
	ss.mu.Lock()
	for _, ch := range channels {
		ss.states[ch] = &ChannelState{
			ChannelID: ch,
			Detections: []ChannelDetection{
				{Class: "person", Count: 8, Confidence: 0.9, UpdatedAt: now},
				{Class: "vehicle", Count: 3, Confidence: 0.8, UpdatedAt: now},
			},
			UpdatedAt: now,
		}
	}
	ss.mu.Unlock()
	return ss
}

// benchTimelineStore 构造帧时间线数据源（每通道 5 person + 1 vehicle）
func benchTimelineStore(channels []string) *engine.FrameTimelineStore {
	ts := engine.NewFrameTimelineStore(300, 5*time.Second)
	for _, ch := range channels {
		ts.UpdateModelResult(ch, &types.InferenceResult{
			ChannelID: ch,
			ModelKey:  "detect",
			TaskType:  "detect",
			Detections: []*types.Detection{
				{ClassName: "person", Score: 0.9},
				{ClassName: "person", Score: 0.85},
				{ClassName: "person", Score: 0.8},
				{ClassName: "person", Score: 0.75},
				{ClassName: "person", Score: 0.7},
				{ClassName: "vehicle", Score: 0.8},
			},
			StreamPTS: 1 * time.Second,
		})
	}
	return ts
}

// 测量口径说明：BenchmarkEvaluate_* 覆盖完整周期评估行为——bench 数据（person 8/vehicle 3）
// 满足全部条件（person>2、vehicle>0），故每条规则评估通过后均执行 fireRule
// （原子记录触发时刻 + 日志记账），实测值包含条件求值与触发记账的开销，与真实周期评估一致。
// NewChannelStateStore 启动的 cleanupLoop goroutine 随测试进程退出而结束，不影响测量。

// BenchmarkEvaluate_StateStore：状态数据源路径——单次周期评估（全量活跃规则遍历）
func BenchmarkEvaluate_StateStore(b *testing.B) {
	for _, cfg := range []struct{ rules, conds, chans int }{
		{10, 2, 4}, {50, 2, 8}, {100, 3, 8}, {500, 4, 16},
	} {
		b.Run(fmt.Sprintf("rules=%d_conds=%d_channels=%d", cfg.rules, cfg.conds, cfg.chans), func(b *testing.B) {
			channels := benchChannels(cfg.chans)
			eng := NewScenarioRuleEngine(benchStateStore(channels), nil)
			eng.LoadRulesFromScenario(&model.Scenario{ID: "sc_bench", Rules: benchRules(cfg.rules, cfg.conds, channels, 0)})
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				eng.Evaluate()
			}
		})
	}
}

// BenchmarkEvaluate_Timeline：帧时间线数据源路径（真实实现优先数据源）
func BenchmarkEvaluate_Timeline(b *testing.B) {
	for _, cfg := range []struct{ rules, conds, chans int }{
		{10, 2, 4}, {50, 2, 8}, {100, 3, 8}, {500, 4, 16},
	} {
		b.Run(fmt.Sprintf("rules=%d_conds=%d_channels=%d", cfg.rules, cfg.conds, cfg.chans), func(b *testing.B) {
			channels := benchChannels(cfg.chans)
			eng := NewScenarioRuleEngine(nil, nil)
			eng.SetTimelineStore(benchTimelineStore(channels))
			eng.LoadRulesFromScenario(&model.Scenario{ID: "sc_bench", Rules: benchRules(cfg.rules, cfg.conds, channels, 0)})
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				eng.Evaluate()
			}
		})
	}
}

// BenchmarkEvaluate_CooldownActive：100 规则冷却期内评估（冷却判断前置，条件求值被跳过）
func BenchmarkEvaluate_CooldownActive(b *testing.B) {
	channels := benchChannels(8)
	eng := NewScenarioRuleEngine(benchStateStore(channels), nil)
	eng.LoadRulesFromScenario(&model.Scenario{ID: "sc_bench", Rules: benchRules(100, 3, channels, 30)})
	now := time.Now().UnixMilli()
	eng.ruleMu.Lock()
	for _, r := range eng.rules {
		r.LastFiredAt.Store(now)
	}
	eng.ruleMu.Unlock()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		eng.Evaluate()
	}
}

// BenchmarkEvaluate_CooldownExpired：100 规则冷却期满评估（完整条件求值）
func BenchmarkEvaluate_CooldownExpired(b *testing.B) {
	channels := benchChannels(8)
	eng := NewScenarioRuleEngine(benchStateStore(channels), nil)
	eng.LoadRulesFromScenario(&model.Scenario{ID: "sc_bench", Rules: benchRules(100, 3, channels, 30)})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		eng.Evaluate()
	}
}

// BenchmarkCompareCount：六种比较操作符微基准
func BenchmarkCompareCount(b *testing.B) {
	for _, op := range []string{"eq", "ne", "gt", "ge", "lt", "le", "unknown"} {
		b.Run(op, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				compareCount(10, op, 5)
			}
		})
	}
}
