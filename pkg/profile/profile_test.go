// profile 包的单元测试。
//
// 说明：该包并非 CPU/Memory profiling 包，而是"场景预设配置"包，
// 因此不存在 Profiler/Start/Stop/Report 之类的生命周期 API。
// 本测试针对实际导出的 API 编写：
//   - Profile / TrackerConfig 结构体
//   - TrackerConfig.ToTrackerConfig
//   - Presets 全局映射
//   - GetPreset
//   - ListPresets
//   - ResolveTrackerConfig
package profile

import (
	"sort"
	"testing"

	"github.com/DavidSche/raven-go/pkg/tracker"
)

// expectedPresetNames 是 Presets 中应当存在的预设名称集合。
// 用于 ListPresets / GetPreset 一致性校验，避免新增预设时遗漏测试。
var expectedPresetNames = []string{
	"surveillance",
	"crowd",
	"vehicle",
	"fast_motion",
	"warehouse",
	"retail",
	"factory",
}

// TestPresets_ContainsAllExpected 验证 Presets 包含所有预期的预设名。
func TestPresets_ContainsAllExpected(t *testing.T) {
	t.Parallel()
	for _, name := range expectedPresetNames {
		if _, ok := Presets[name]; !ok {
			t.Errorf("Presets 缺少预期预设: %q", name)
		}
	}
	if len(Presets) < len(expectedPresetNames) {
		t.Errorf("Presets 数量 %d 小于预期 %d", len(Presets), len(expectedPresetNames))
	}
}

// TestPresets_Consistency 验证每个预设的内部一致性：
//   - Name 字段与 map key 一致
//   - DisplayName 非空
//   - Description 非空
//   - Algorithm 为 bytetrack（当前内置预设均使用 bytetrack）
//   - 关键数值字段在合理范围内
func TestPresets_Consistency(t *testing.T) {
	t.Parallel()
	for name, p := range Presets {
		if p.Name != name {
			t.Errorf("预设 %q 的 Name 字段 = %q，与 map key 不一致", name, p.Name)
		}
		if p.DisplayName == "" {
			t.Errorf("预设 %q 的 DisplayName 为空", name)
		}
		if p.Description == "" {
			t.Errorf("预设 %q 的 Description 为空", name)
		}
		if p.Tracker.Algorithm != "bytetrack" {
			t.Errorf("预设 %q 的 Algorithm = %q，预期 bytetrack", name, p.Tracker.Algorithm)
		}
		if p.Tracker.TrackBuffer <= 0 {
			t.Errorf("预设 %q 的 TrackBuffer = %d，应为正数", name, p.Tracker.TrackBuffer)
		}
		if p.Tracker.FrameRate <= 0 {
			t.Errorf("预设 %q 的 FrameRate = %d，应为正数", name, p.Tracker.FrameRate)
		}
		if p.Tracker.MinConsecutiveFrames <= 0 {
			t.Errorf("预设 %q 的 MinConsecutiveFrames = %d，应为正数", name, p.Tracker.MinConsecutiveFrames)
		}
		// 阈值通常应在 (0, 1] 区间
		if p.Tracker.TrackThresh <= 0 || p.Tracker.TrackThresh > 1 {
			t.Errorf("预设 %q 的 TrackThresh = %v，超出 (0,1] 范围", name, p.Tracker.TrackThresh)
		}
		if p.Tracker.HighThresh <= 0 || p.Tracker.HighThresh > 1 {
			t.Errorf("预设 %q 的 HighThresh = %v，超出 (0,1] 范围", name, p.Tracker.HighThresh)
		}
		if p.Tracker.MatchThresh <= 0 || p.Tracker.MatchThresh > 1 {
			t.Errorf("预设 %q 的 MatchThresh = %v，超出 (0,1] 范围", name, p.Tracker.MatchThresh)
		}
	}
}

// TestGetPreset 使用表驱动测试验证 GetPreset 对已知/未知预设名的行为。
func TestGetPreset(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		presetKey string
		wantFound bool
	}{
		{name: "已知预设 surveillance", presetKey: "surveillance", wantFound: true},
		{name: "已知预设 crowd", presetKey: "crowd", wantFound: true},
		{name: "已知预设 vehicle", presetKey: "vehicle", wantFound: true},
		{name: "已知预设 fast_motion", presetKey: "fast_motion", wantFound: true},
		{name: "已知预设 warehouse", presetKey: "warehouse", wantFound: true},
		{name: "已知预设 retail", presetKey: "retail", wantFound: true},
		{name: "已知预设 factory", presetKey: "factory", wantFound: true},
		{name: "未知预设", presetKey: "non_existent_preset", wantFound: false},
		{name: "空字符串预设名", presetKey: "", wantFound: false},
		{name: "大小写不匹配", presetKey: "Surveillance", wantFound: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := GetPreset(tc.presetKey)
			if tc.wantFound {
				if got == nil {
					t.Fatalf("GetPreset(%q) 返回 nil，预期非 nil", tc.presetKey)
				}
				if got.Name != tc.presetKey {
					t.Errorf("GetPreset(%q).Name = %q，预期 %q", tc.presetKey, got.Name, tc.presetKey)
				}
				// 返回的指针应指向与 Presets 中相同的值
				expected, ok := Presets[tc.presetKey]
				if !ok {
					t.Fatalf("Presets[%q] 不存在", tc.presetKey)
				}
				if *got != expected {
					t.Errorf("GetPreset(%q) 返回值与 Presets[%q] 不一致", tc.presetKey, tc.presetKey)
				}
			} else {
				if got != nil {
					t.Errorf("GetPreset(%q) 返回 %v，预期 nil", tc.presetKey, got)
				}
			}
		})
	}
}

// TestListPresets 验证 ListPresets 返回的名称集合与 Presets 一致。
// 由于 map 迭代顺序随机，此处排序后比较。
func TestListPresets(t *testing.T) {
	t.Parallel()
	got := ListPresets()
	if len(got) != len(Presets) {
		t.Fatalf("ListPresets() 返回 %d 个名称，预期 %d", len(got), len(Presets))
	}

	// 不应包含重复项
	seen := make(map[string]int, len(got))
	for _, n := range got {
		seen[n]++
	}
	for n, c := range seen {
		if c > 1 {
			t.Errorf("ListPresets() 返回重复名称 %q（出现 %d 次）", n, c)
		}
		if _, ok := Presets[n]; !ok {
			t.Errorf("ListPresets() 返回了 Presets 中不存在的名称 %q", n)
		}
	}

	// 排序后与预期集合比较
	sort.Strings(got)
	expected := make([]string, len(expectedPresetNames))
	copy(expected, expectedPresetNames)
	sort.Strings(expected)

	// 预期集合应是返回集合的子集（允许未来新增预设）
	wantSet := make(map[string]bool, len(expected))
	for _, n := range expected {
		wantSet[n] = true
	}
	for _, n := range got {
		if wantSet[n] {
			delete(wantSet, n)
		}
	}
	if len(wantSet) > 0 {
		t.Errorf("ListPresets() 缺少预期名称: %v", wantSet)
	}
}

// TestListPresets_DoesNotMutateGlobal 验证修改 ListPresets 返回的切片
// 不会影响后续调用或全局状态（每次调用应返回新切片）。
func TestListPresets_DoesNotMutateGlobal(t *testing.T) {
	t.Parallel()
	first := ListPresets()
	// 修改返回的切片
	if len(first) > 0 {
		first[0] = "__mutated__"
	}
	second := ListPresets()
	for _, n := range second {
		if n == "__mutated__" {
			t.Errorf("ListPresets() 返回的切片被外部修改后影响了后续调用，存在共享底层数组问题")
		}
	}
}

// TestToTrackerConfig 验证 TrackerConfig.ToTrackerConfig 的字段映射。
// 注意：tracker.Config 中的 StdWeightPosition / StdWeightVelocity 不在
// TrackerConfig 中，转换后应为零值。
func TestToTrackerConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   TrackerConfig
		want tracker.Config
	}{
		{
			name: "完整字段转换",
			in: TrackerConfig{
				Algorithm:            "bytetrack",
				TrackThresh:          0.5,
				HighThresh:           0.6,
				MatchThresh:          0.1,
				TrackBuffer:          30,
				MinConsecutiveFrames: 2,
				FrameRate:            25,
			},
			want: tracker.Config{
				Algorithm:            "bytetrack",
				FrameRate:            25,
				TrackBuffer:          30,
				TrackThresh:          0.5,
				HighThresh:           0.6,
				MatchThresh:          0.1,
				MinConsecutiveFrames: 2,
				StdWeightPosition:    0,
				StdWeightVelocity:    0,
			},
		},
		{
			name: "OC-SORT 专用字段不参与转换",
			in: TrackerConfig{
				Algorithm:       "ocsort",
				DirectionWeight: 0.2,
				DeltaT:          3,
				TrackBuffer:     10,
				FrameRate:       30,
			},
			want: tracker.Config{
				Algorithm:            "ocsort",
				FrameRate:            30,
				TrackBuffer:          10,
				TrackThresh:          0,
				HighThresh:           0,
				MatchThresh:          0,
				MinConsecutiveFrames: 0,
				StdWeightPosition:    0,
				StdWeightVelocity:    0,
			},
		},
		{
			name: "空 TrackerConfig",
			in:   TrackerConfig{},
			want: tracker.Config{},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.in.ToTrackerConfig()
			if got != tc.want {
				t.Errorf("ToTrackerConfig() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestToTrackerConfig_DoesNotMutate 验证 ToTrackerConfig 不会修改接收者。
func TestToTrackerConfig_DoesNotMutate(t *testing.T) {
	t.Parallel()
	src := TrackerConfig{
		Algorithm:            "bytetrack",
		TrackThresh:          0.5,
		HighThresh:           0.6,
		MatchThresh:          0.1,
		TrackBuffer:          30,
		MinConsecutiveFrames: 2,
		FrameRate:            25,
		DirectionWeight:      0.5,
		DeltaT:               4,
	}
	srcCopy := src
	_ = src.ToTrackerConfig()
	if src != srcCopy {
		t.Errorf("ToTrackerConfig() 修改了接收者: %+v, 原值 %+v", src, srcCopy)
	}
}

// TestResolveTrackerConfig 使用表驱动测试验证预设解析与用户覆盖逻辑。
func TestResolveTrackerConfig(t *testing.T) {
	t.Parallel()

	surveillanceTracker := Presets["surveillance"].Tracker

	tests := []struct {
		name        string
		presetName  string
		overrides   *TrackerConfig
		want        tracker.Config
		description string
	}{
		{
			name:        "未知预设且无覆盖-使用默认base",
			presetName:  "__unknown__",
			overrides:   nil,
			want:        TrackerConfig{Algorithm: "bytetrack", TrackThresh: 0.5, HighThresh: 0.6, MatchThresh: 0.1, TrackBuffer: 30, MinConsecutiveFrames: 2, FrameRate: 25}.ToTrackerConfig(),
			description: "未知名时应使用 ResolveTrackerConfig 内部硬编码的 base 默认值",
		},
		{
			name:        "空字符串预设且无覆盖-使用默认base",
			presetName:  "",
			overrides:   nil,
			want:        TrackerConfig{Algorithm: "bytetrack", TrackThresh: 0.5, HighThresh: 0.6, MatchThresh: 0.1, TrackBuffer: 30, MinConsecutiveFrames: 2, FrameRate: 25}.ToTrackerConfig(),
			description: "空字符串预设名等价于未命中预设",
		},
		{
			name:        "已知预设且无覆盖-返回预设配置",
			presetName:  "surveillance",
			overrides:   nil,
			want:        surveillanceTracker.ToTrackerConfig(),
			description: "已知预设应直接返回该预设的 Tracker 配置",
		},
		{
			name:       "覆盖单个字段-Algorithm",
			presetName: "surveillance",
			overrides:  &TrackerConfig{Algorithm: "ocsort"},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.Algorithm = "ocsort"
				return c.ToTrackerConfig()
			}(),
			description: "非空 Algorithm 应覆盖预设值",
		},
		{
			name:       "覆盖单个字段-TrackThresh",
			presetName: "surveillance",
			overrides:  &TrackerConfig{TrackThresh: 0.42},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.TrackThresh = 0.42
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖单个字段-HighThresh",
			presetName: "surveillance",
			overrides:  &TrackerConfig{HighThresh: 0.77},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.HighThresh = 0.77
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖单个字段-MatchThresh",
			presetName: "surveillance",
			overrides:  &TrackerConfig{MatchThresh: 0.33},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.MatchThresh = 0.33
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖单个字段-TrackBuffer",
			presetName: "surveillance",
			overrides:  &TrackerConfig{TrackBuffer: 99},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.TrackBuffer = 99
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖单个字段-MinConsecutiveFrames",
			presetName: "surveillance",
			overrides:  &TrackerConfig{MinConsecutiveFrames: 5},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.MinConsecutiveFrames = 5
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖单个字段-FrameRate",
			presetName: "surveillance",
			overrides:  &TrackerConfig{FrameRate: 60},
			want: func() tracker.Config {
				c := surveillanceTracker
				c.FrameRate = 60
				return c.ToTrackerConfig()
			}(),
		},
		{
			name:       "覆盖全部字段",
			presetName: "surveillance",
			overrides: &TrackerConfig{
				Algorithm:            "ocsort",
				TrackThresh:          0.1,
				HighThresh:           0.2,
				MatchThresh:          0.3,
				TrackBuffer:          100,
				MinConsecutiveFrames: 7,
				FrameRate:            50,
			},
			want: tracker.Config{
				Algorithm:            "ocsort",
				TrackThresh:          0.1,
				HighThresh:           0.2,
				MatchThresh:          0.3,
				TrackBuffer:          100,
				MinConsecutiveFrames: 7,
				FrameRate:            50,
			},
		},
		{
			name:        "空覆盖结构体-零值不覆盖",
			presetName:  "surveillance",
			overrides:   &TrackerConfig{},
			want:        surveillanceTracker.ToTrackerConfig(),
			description: "零值字段应被忽略，保持预设值不变",
		},
		{
			name:        "零值无法覆盖-TrackThresh为0时被忽略",
			presetName:  "surveillance",
			overrides:   &TrackerConfig{TrackThresh: 0, TrackBuffer: 0, FrameRate: 0, Algorithm: ""},
			want:        surveillanceTracker.ToTrackerConfig(),
			description: "覆盖逻辑使用 > 0 / != \"\" 判断，零值无法覆盖预设",
		},
		{
			name:       "OC-SORT专用字段在覆盖中被忽略",
			presetName: "surveillance",
			overrides: &TrackerConfig{
				DirectionWeight: 0.9,
				DeltaT:          10,
			},
			want:        surveillanceTracker.ToTrackerConfig(),
			description: "DirectionWeight/DeltaT 不参与 ResolveTrackerConfig 的覆盖逻辑",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ResolveTrackerConfig(tc.presetName, tc.overrides)
			if got != tc.want {
				t.Errorf("ResolveTrackerConfig(%q, %+v)\n  got  = %+v\n  want = %+v",
					tc.presetName, tc.overrides, got, tc.want)
			}
		})
	}
}

// TestResolveTrackerConfig_DefaultBaseValues 显式验证当预设未命中且无覆盖时，
// 返回的是 ResolveTrackerConfig 内部硬编码的默认值（而非 tracker.DefaultConfig）。
// 这是一个重要的差异点：tracker.DefaultConfig().MatchThresh == 0.8，
// 但 ResolveTrackerConfig 的默认 base.MatchThresh == 0.1。
func TestResolveTrackerConfig_DefaultBaseValues(t *testing.T) {
	t.Parallel()
	got := ResolveTrackerConfig("__definitely_unknown__", nil)
	want := tracker.Config{
		Algorithm:            "bytetrack",
		FrameRate:            25,
		TrackBuffer:          30,
		TrackThresh:          0.5,
		HighThresh:           0.6,
		MatchThresh:          0.1,
		MinConsecutiveFrames: 2,
		StdWeightPosition:    0,
		StdWeightVelocity:    0,
	}
	if got != want {
		t.Errorf("未知预设+无覆盖的默认值不匹配\n  got  = %+v\n  want = %+v", got, want)
	}

	// 与 tracker.DefaultConfig 区分，防止未来误改
	td := tracker.DefaultConfig()
	if got.MatchThresh == td.MatchThresh {
		t.Errorf("ResolveTrackerConfig 默认 MatchThresh = %v 与 tracker.DefaultConfig() = %v 相同，"+
			"两者本应不同（profile 默认 0.1，tracker 默认 0.8）", got.MatchThresh, td.MatchThresh)
	}
	if got.FrameRate == td.FrameRate {
		// tracker.DefaultConfig FrameRate=30，profile base FrameRate=25
		t.Errorf("ResolveTrackerConfig 默认 FrameRate = %v 与 tracker.DefaultConfig() = %v 相同，"+
			"两者本应不同（profile 默认 25，tracker 默认 30）", got.FrameRate, td.FrameRate)
	}
}

// TestResolveTrackerConfig_AllKnownPresets 遍历所有已知预设，验证在不带覆盖时
// 返回值等于预设自身的 TrackerConfig.ToTrackerConfig()。
// 这能在新增预设时自动覆盖回归。
func TestResolveTrackerConfig_AllKnownPresets(t *testing.T) {
	t.Parallel()
	for _, name := range expectedPresetNames {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, ok := Presets[name]
			if !ok {
				t.Fatalf("Presets[%q] 不存在", name)
			}
			got := ResolveTrackerConfig(name, nil)
			want := p.Tracker.ToTrackerConfig()
			if got != want {
				t.Errorf("ResolveTrackerConfig(%q, nil)\n  got  = %+v\n  want = %+v",
					name, got, want)
			}
		})
	}
}

// TestResolveTrackerConfig_DoesNotMutateOverrides 验证 ResolveTrackerConfig
// 不会修改调用方传入的 overrides 指针所指向的结构体。
func TestResolveTrackerConfig_DoesNotMutateOverrides(t *testing.T) {
	t.Parallel()
	overrides := &TrackerConfig{
		Algorithm:            "ocsort",
		TrackThresh:          0.3,
		HighThresh:           0.4,
		MatchThresh:          0.2,
		TrackBuffer:          50,
		MinConsecutiveFrames: 4,
		FrameRate:            30,
	}
	overridesCopy := *overrides

	_ = ResolveTrackerConfig("surveillance", overrides)
	if *overrides != overridesCopy {
		t.Errorf("ResolveTrackerConfig 修改了传入的 overrides:\n  got  = %+v\n  want = %+v",
			*overrides, overridesCopy)
	}
}

// TestResolveTrackerConfig_DoesNotMutatePresets 验证 ResolveTrackerConfig
// 不会修改全局 Presets 中存储的 Profile / TrackerConfig 值。
func TestResolveTrackerConfig_DoesNotMutatePresets(t *testing.T) {
	t.Parallel()
	// 拍快照
	snapshot := make(map[string]Profile, len(Presets))
	for k, v := range Presets {
		snapshot[k] = v
	}

	_ = ResolveTrackerConfig("surveillance", &TrackerConfig{
		Algorithm:   "ocsort",
		TrackThresh: 0.99,
		TrackBuffer: 999,
		FrameRate:   120,
	})

	for k, v := range snapshot {
		got, ok := Presets[k]
		if !ok {
			t.Errorf("ResolveTrackerConfig 后 Presets[%q] 消失", k)
			continue
		}
		if got != v {
			t.Errorf("ResolveTrackerConfig 修改了 Presets[%q]:\n  got  = %+v\n  want = %+v",
				k, got, v)
		}
	}
}

// TestGetPreset_ReturnsCopy 验证 GetPreset 返回的指针指向副本，
// 修改它不应影响全局 Presets。
func TestGetPreset_ReturnsCopy(t *testing.T) {
	t.Parallel()
	before := Presets["surveillance"]

	p := GetPreset("surveillance")
	if p == nil {
		t.Fatalf("GetPreset(\"surveillance\") 返回 nil")
	}
	// 修改返回值
	p.Name = "__tampered__"
	p.Tracker.TrackBuffer = 9999

	after := Presets["surveillance"]
	if after.Name != before.Name {
		t.Errorf("GetPreset 返回值的修改泄漏到全局 Presets: Name = %q, 预期 %q",
			after.Name, before.Name)
	}
	if after.Tracker.TrackBuffer != before.Tracker.TrackBuffer {
		t.Errorf("GetPreset 返回值的修改泄漏到全局 Presets: TrackBuffer = %d, 预期 %d",
			after.Tracker.TrackBuffer, before.Tracker.TrackBuffer)
	}
}
