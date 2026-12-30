// metrics 包的单元测试。
//
// 该包通过 promauto 将所有指标注册到 Prometheus 默认注册器，
// 指标为全局变量且具有状态（Counter 单调递增、Gauge 保存最新值）。
// 因此测试策略为：
//   - 每个测试用例使用唯一标签值，避免不同用例间相互干扰
//   - 对 Counter/Gauge 使用 testutil.ToFloat64 读取值，通过前后差值验证增量
//   - 对 Histogram 使用 dto.Metric 提取样本计数
//   - 表驱动测试覆盖正常值、空字符串标签、重复调用等边界情况
package metrics

import (
	"errors"
	"math"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

// ---------------------------------------------------------------------------
// 辅助函数
// ---------------------------------------------------------------------------

// floatEquals 比较两个 float64 是否在允许的误差范围内相等。
func floatEquals(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

// histogramSampleCount 从 Histogram 指标中提取样本总数。
// 用于验证 Observe 是否被调用。
// HistogramVec.WithLabelValues 返回 prometheus.Observer 接口，
// 但其底层具体类型同时实现了 prometheus.Metric，因此可通过类型断言获取。
func histogramSampleCount(t *testing.T, m prometheus.Observer) uint64 {
	t.Helper()
	metric, ok := m.(prometheus.Metric)
	if !ok {
		t.Fatal("Observer 类型断言为 Metric 失败")
	}
	pb := &dto.Metric{}
	if err := metric.Write(pb); err != nil {
		t.Fatalf("写入 metric 失败: %v", err)
	}
	if pb.Histogram == nil {
		t.Fatal("指标不是 Histogram 类型")
	}
	return pb.Histogram.GetSampleCount()
}

// ---------------------------------------------------------------------------
// TestRecordInference — 表驱动测试覆盖 success/error/空标签
// ---------------------------------------------------------------------------

func TestRecordInference(t *testing.T) {
	tests := []struct {
		name       string
		modelKey   string
		latencyMs  float64
		batchSize  int
		err        error
		wantStatus string
	}{
		{
			name:       "success状态",
			modelKey:   "test-inference-success",
			latencyMs:  12.5,
			batchSize:  8,
			err:        nil,
			wantStatus: "success",
		},
		{
			name:       "error状态",
			modelKey:   "test-inference-error",
			latencyMs:  0.0,
			batchSize:  0,
			err:        errors.New("model not found"),
			wantStatus: "error",
		},
		{
			name:       "空model_key且success",
			modelKey:   "",
			latencyMs:  1.0,
			batchSize:  1,
			err:        nil,
			wantStatus: "success",
		},
		{
			name:       "空model_key且error",
			modelKey:   "",
			latencyMs:  3.0,
			batchSize:  2,
			err:        errors.New("runtime error"),
			wantStatus: "error",
		},
		{
			name:       "负延迟值",
			modelKey:   "test-inference-neg-latency",
			latencyMs:  -1.0,
			batchSize:  0,
			err:        nil,
			wantStatus: "success",
		},
		{
			name:       "大批次",
			modelKey:   "test-inference-big-batch",
			latencyMs:  100.0,
			batchSize:  1024,
			err:        nil,
			wantStatus: "success",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// 读取前值
			counterBefore := testutil.ToFloat64(
				InferenceTotal.WithLabelValues(tc.modelKey, tc.wantStatus),
			)
			histBefore := histogramSampleCount(
				t, InferenceLatencyMs.WithLabelValues(tc.modelKey),
			)

			RecordInference(tc.modelKey, tc.latencyMs, tc.batchSize, tc.err)

			// 验证 InferenceTotal 计数器递增 1
			counterAfter := testutil.ToFloat64(
				InferenceTotal.WithLabelValues(tc.modelKey, tc.wantStatus),
			)
			if got := counterAfter - counterBefore; got != 1 {
				t.Errorf("InferenceTotal[%s,%s] 期望增量 1, 实际 %v",
					tc.modelKey, tc.wantStatus, got)
			}

			// 验证对立状态计数器未被递增（使用唯一 modelKey 时差值应为 0）
			otherStatus := "error"
			if tc.wantStatus == "error" {
				otherStatus = "success"
			}
			otherBefore := testutil.ToFloat64(
				InferenceTotal.WithLabelValues(tc.modelKey, otherStatus),
			)
			otherAfter := testutil.ToFloat64(
				InferenceTotal.WithLabelValues(tc.modelKey, otherStatus),
			)
			if got := otherAfter - otherBefore; got != 0 {
				t.Errorf("InferenceTotal[%s,%s] 不应变化, 实际增量 %v",
					tc.modelKey, otherStatus, got)
			}

			// 验证 InferenceBatchSize Gauge 被正确设置
			batchVal := testutil.ToFloat64(
				InferenceBatchSize.WithLabelValues(tc.modelKey),
			)
			if !floatEquals(batchVal, float64(tc.batchSize)) {
				t.Errorf("InferenceBatchSize[%s] = %v, 期望 %v",
					tc.modelKey, batchVal, tc.batchSize)
			}

			// 验证 InferenceLatencyMs Histogram 接收到一次观测
			histAfter := histogramSampleCount(
				t, InferenceLatencyMs.WithLabelValues(tc.modelKey),
			)
			if got := histAfter - histBefore; got != 1 {
				t.Errorf("InferenceLatencyMs[%s] 样本数期望增量 1, 实际 %v",
					tc.modelKey, got)
			}
		})
	}
}

// TestRecordInference_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordInference_RepeatedCalls(t *testing.T) {
	modelKey := "test-inference-repeated"
	const n = 5

	successBefore := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "success"),
	)
	histBefore := histogramSampleCount(
		t, InferenceLatencyMs.WithLabelValues(modelKey),
	)

	for i := 0; i < n; i++ {
		RecordInference(modelKey, float64(i), i, nil)
	}

	successAfter := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "success"),
	)
	if got := successAfter - successBefore; got != float64(n) {
		t.Errorf("重复调用 %d 次后 InferenceTotal 增量 = %v, 期望 %d",
			n, got, n)
	}

	histAfter := histogramSampleCount(
		t, InferenceLatencyMs.WithLabelValues(modelKey),
	)
	if got := histAfter - histBefore; uint64(got) != uint64(n) {
		t.Errorf("重复调用 %d 次后 Histogram 样本增量 = %d, 期望 %d",
			n, got, n)
	}

	// 最后一次设置的 batchSize 应为 n-1
	batchVal := testutil.ToFloat64(
		InferenceBatchSize.WithLabelValues(modelKey),
	)
	if !floatEquals(batchVal, float64(n-1)) {
		t.Errorf("InferenceBatchSize = %v, 期望 %v", batchVal, n-1)
	}
}

// TestRecordInference_StatusIsolation 验证同一 modelKey 下
// success 和 error 两种状态计数器互不干扰。
func TestRecordInference_StatusIsolation(t *testing.T) {
	modelKey := "test-inference-isolation"

	successBefore := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "success"),
	)
	errorBefore := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "error"),
	)

	// 仅记录 success
	RecordInference(modelKey, 5.0, 1, nil)

	successAfter := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "success"),
	)
	errorAfter := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "error"),
	)

	if got := successAfter - successBefore; got != 1 {
		t.Errorf("success 计数器增量 = %v, 期望 1", got)
	}
	if got := errorAfter - errorBefore; got != 0 {
		t.Errorf("error 计数器不应变化, 增量 = %v", got)
	}

	// 仅记录 error
	RecordInference(modelKey, 0, 0, errors.New("fail"))

	successAfter2 := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "success"),
	)
	errorAfter2 := testutil.ToFloat64(
		InferenceTotal.WithLabelValues(modelKey, "error"),
	)

	if got := successAfter2 - successAfter; got != 0 {
		t.Errorf("success 计数器不应变化, 增量 = %v", got)
	}
	if got := errorAfter2 - errorAfter; got != 1 {
		t.Errorf("error 计数器增量 = %v, 期望 1", got)
	}
}

// ---------------------------------------------------------------------------
// TestRecordFrameDrop — 表驱动测试
// ---------------------------------------------------------------------------

func TestRecordFrameDrop(t *testing.T) {
	tests := []struct {
		name      string
		channelID string
		reason    string
	}{
		{"正常值", "ch-drop-normal", "timeout"},
		{"空channel_id", "", "timeout"},
		{"空reason", "ch-drop-empty-reason", ""},
		{"两者均空", "", ""},
		{"长channel_id", "ch-drop-very-long-channel-id-1234567890", "buffer_full"},
		{"特殊字符reason", "ch-drop-special", "decode_error: h264"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			before := testutil.ToFloat64(
				FrameDropTotal.WithLabelValues(tc.channelID, tc.reason),
			)

			RecordFrameDrop(tc.channelID, tc.reason)

			after := testutil.ToFloat64(
				FrameDropTotal.WithLabelValues(tc.channelID, tc.reason),
			)
			if got := after - before; got != 1 {
				t.Errorf("FrameDropTotal[%s,%s] 期望增量 1, 实际 %v",
					tc.channelID, tc.reason, got)
			}
		})
	}
}

// TestRecordFrameDrop_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordFrameDrop_RepeatedCalls(t *testing.T) {
	channelID := "ch-drop-repeat"
	reason := "timeout"
	const n = 10

	before := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, reason),
	)

	for i := 0; i < n; i++ {
		RecordFrameDrop(channelID, reason)
	}

	after := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, reason),
	)
	if got := after - before; got != float64(n) {
		t.Errorf("重复调用 %d 次后 FrameDropTotal 增量 = %v, 期望 %d",
			n, got, n)
	}
}

// TestRecordFrameDrop_DifferentReasons 验证同一 channel 不同 reason 互不干扰。
func TestRecordFrameDrop_DifferentReasons(t *testing.T) {
	channelID := "ch-drop-multi-reason"

	timeoutBefore := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, "timeout"),
	)
	bufferBefore := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, "buffer_full"),
	)

	RecordFrameDrop(channelID, "timeout")

	timeoutAfter := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, "timeout"),
	)
	bufferAfter := testutil.ToFloat64(
		FrameDropTotal.WithLabelValues(channelID, "buffer_full"),
	)

	if got := timeoutAfter - timeoutBefore; got != 1 {
		t.Errorf("timeout 计数器增量 = %v, 期望 1", got)
	}
	if got := bufferAfter - bufferBefore; got != 0 {
		t.Errorf("buffer_full 计数器不应变化, 增量 = %v", got)
	}
}

// ---------------------------------------------------------------------------
// TestRecordFrameProcessed — 表驱动测试
// ---------------------------------------------------------------------------

func TestRecordFrameProcessed(t *testing.T) {
	tests := []struct {
		name      string
		channelID string
	}{
		{"正常值", "ch-processed-normal"},
		{"空channel_id", ""},
		{"长channel_id", "ch-processed-very-long-channel-id-abcdef"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			before := testutil.ToFloat64(
				FrameProcessedTotal.WithLabelValues(tc.channelID),
			)

			RecordFrameProcessed(tc.channelID)

			after := testutil.ToFloat64(
				FrameProcessedTotal.WithLabelValues(tc.channelID),
			)
			if got := after - before; got != 1 {
				t.Errorf("FrameProcessedTotal[%s] 期望增量 1, 实际 %v",
					tc.channelID, got)
			}
		})
	}
}

// TestRecordFrameProcessed_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordFrameProcessed_RepeatedCalls(t *testing.T) {
	channelID := "ch-processed-repeat"
	const n = 100

	before := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(channelID),
	)

	for i := 0; i < n; i++ {
		RecordFrameProcessed(channelID)
	}

	after := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(channelID),
	)
	if got := after - before; got != float64(n) {
		t.Errorf("重复调用 %d 次后 FrameProcessedTotal 增量 = %v, 期望 %d",
			n, got, n)
	}
}

// TestRecordFrameProcessed_MultipleChannels 验证不同 channel 互不干扰。
func TestRecordFrameProcessed_MultipleChannels(t *testing.T) {
	ch1 := "ch-processed-multi-1"
	ch2 := "ch-processed-multi-2"

	before1 := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(ch1),
	)
	before2 := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(ch2),
	)

	RecordFrameProcessed(ch1)
	RecordFrameProcessed(ch1)
	RecordFrameProcessed(ch2)

	after1 := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(ch1),
	)
	after2 := testutil.ToFloat64(
		FrameProcessedTotal.WithLabelValues(ch2),
	)

	if got := after1 - before1; got != 2 {
		t.Errorf("ch1 计数器增量 = %v, 期望 2", got)
	}
	if got := after2 - before2; got != 1 {
		t.Errorf("ch2 计数器增量 = %v, 期望 1", got)
	}
}

// ---------------------------------------------------------------------------
// TestRecordOverlayCacheOp — 表驱动测试
// ---------------------------------------------------------------------------

func TestRecordOverlayCacheOp(t *testing.T) {
	tests := []struct {
		name       string
		channelID  string
		hit        bool
		wantResult string
	}{
		{"hit", "ch-overlay-hit", true, "hit"},
		{"miss", "ch-overlay-miss", false, "miss"},
		{"空channel且hit", "", true, "hit"},
		{"空channel且miss", "", false, "miss"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			wantBefore := testutil.ToFloat64(
				OverlayCacheOperations.WithLabelValues(tc.channelID, tc.wantResult),
			)

			RecordOverlayCacheOp(tc.channelID, tc.hit)

			wantAfter := testutil.ToFloat64(
				OverlayCacheOperations.WithLabelValues(tc.channelID, tc.wantResult),
			)
			if got := wantAfter - wantBefore; got != 1 {
				t.Errorf("OverlayCacheOperations[%s,%s] 期望增量 1, 实际 %v",
					tc.channelID, tc.wantResult, got)
			}
		})
	}
}

// TestRecordOverlayCacheOp_ResultIsolation 验证 hit/miss 标签互不干扰。
func TestRecordOverlayCacheOp_ResultIsolation(t *testing.T) {
	channelID := "ch-overlay-isolation"

	hitBefore := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "hit"),
	)
	missBefore := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "miss"),
	)

	// 记录一次 hit
	RecordOverlayCacheOp(channelID, true)

	hitAfter := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "hit"),
	)
	missAfter := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "miss"),
	)

	if got := hitAfter - hitBefore; got != 1 {
		t.Errorf("hit 计数器增量 = %v, 期望 1", got)
	}
	if got := missAfter - missBefore; got != 0 {
		t.Errorf("miss 计数器不应变化, 增量 = %v", got)
	}

	// 记录一次 miss
	RecordOverlayCacheOp(channelID, false)

	hitAfter2 := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "hit"),
	)
	missAfter2 := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "miss"),
	)

	if got := hitAfter2 - hitAfter; got != 0 {
		t.Errorf("hit 计数器不应变化, 增量 = %v", got)
	}
	if got := missAfter2 - missAfter; got != 1 {
		t.Errorf("miss 计数器增量 = %v, 期望 1", got)
	}
}

// TestRecordOverlayCacheOp_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordOverlayCacheOp_RepeatedCalls(t *testing.T) {
	channelID := "ch-overlay-repeat"
	const hitN = 3
	const missN = 7

	hitBefore := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "hit"),
	)
	missBefore := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "miss"),
	)

	for i := 0; i < hitN; i++ {
		RecordOverlayCacheOp(channelID, true)
	}
	for i := 0; i < missN; i++ {
		RecordOverlayCacheOp(channelID, false)
	}

	hitAfter := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "hit"),
	)
	missAfter := testutil.ToFloat64(
		OverlayCacheOperations.WithLabelValues(channelID, "miss"),
	)

	if got := hitAfter - hitBefore; got != float64(hitN) {
		t.Errorf("hit 计数器增量 = %v, 期望 %d", got, hitN)
	}
	if got := missAfter - missBefore; got != float64(missN) {
		t.Errorf("miss 计数器增量 = %v, 期望 %d", got, missN)
	}
}

// ---------------------------------------------------------------------------
// TestRecordError — 表驱动测试
// ---------------------------------------------------------------------------

func TestRecordError(t *testing.T) {
	tests := []struct {
		name       string
		component  string
		errorClass string
	}{
		{"正常值", "inferencer", "onnx_runtime"},
		{"空component", "", "timeout"},
		{"空error_class", "decoder", ""},
		{"两者均空", "", ""},
		{"长component", "video_reader_pipeline_stage_1", "frame_decode_failed"},
		{"特殊字符error_class", "tracker", "kalman:cholesky_decomposition_failed"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			before := testutil.ToFloat64(
				ErrorTotal.WithLabelValues(tc.component, tc.errorClass),
			)

			RecordError(tc.component, tc.errorClass)

			after := testutil.ToFloat64(
				ErrorTotal.WithLabelValues(tc.component, tc.errorClass),
			)
			if got := after - before; got != 1 {
				t.Errorf("ErrorTotal[%s,%s] 期望增量 1, 实际 %v",
					tc.component, tc.errorClass, got)
			}
		})
	}
}

// TestRecordError_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordError_RepeatedCalls(t *testing.T) {
	component := "inferencer"
	errorClass := "model_load_failed"
	const n = 8

	before := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, errorClass),
	)

	for i := 0; i < n; i++ {
		RecordError(component, errorClass)
	}

	after := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, errorClass),
	)
	if got := after - before; got != float64(n) {
		t.Errorf("重复调用 %d 次后 ErrorTotal 增量 = %v, 期望 %d",
			n, got, n)
	}
}

// TestRecordError_DifferentLabels 验证不同标签组合互不干扰。
func TestRecordError_DifferentLabels(t *testing.T) {
	component := "video_reader"

	before1 := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, "timeout"),
	)
	before2 := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, "io_error"),
	)

	RecordError(component, "timeout")

	after1 := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, "timeout"),
	)
	after2 := testutil.ToFloat64(
		ErrorTotal.WithLabelValues(component, "io_error"),
	)

	if got := after1 - before1; got != 1 {
		t.Errorf("timeout 计数器增量 = %v, 期望 1", got)
	}
	if got := after2 - before2; got != 0 {
		t.Errorf("io_error 计数器不应变化, 增量 = %v", got)
	}
}

// ---------------------------------------------------------------------------
// TestRecordReconnect — 表驱动测试
// ---------------------------------------------------------------------------

func TestRecordReconnect(t *testing.T) {
	tests := []struct {
		name      string
		channelID string
		result    string
	}{
		{"success结果", "ch-reconnect-success", "success"},
		{"fail结果", "ch-reconnect-fail", "fail"},
		{"空channel_id", "", "success"},
		{"空result", "ch-reconnect-empty-result", ""},
		{"两者均空", "", ""},
		{"retry结果", "ch-reconnect-retry", "retry"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			before := testutil.ToFloat64(
				VideoReaderReconnectTotal.WithLabelValues(tc.channelID, tc.result),
			)

			RecordReconnect(tc.channelID, tc.result)

			after := testutil.ToFloat64(
				VideoReaderReconnectTotal.WithLabelValues(tc.channelID, tc.result),
			)
			if got := after - before; got != 1 {
				t.Errorf("VideoReaderReconnectTotal[%s,%s] 期望增量 1, 实际 %v",
					tc.channelID, tc.result, got)
			}
		})
	}
}

// TestRecordReconnect_RepeatedCalls 验证重复调用时计数器正确累积。
func TestRecordReconnect_RepeatedCalls(t *testing.T) {
	channelID := "ch-reconnect-repeat"
	result := "success"
	const n = 6

	before := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, result),
	)

	for i := 0; i < n; i++ {
		RecordReconnect(channelID, result)
	}

	after := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, result),
	)
	if got := after - before; got != float64(n) {
		t.Errorf("重复调用 %d 次后 VideoReaderReconnectTotal 增量 = %v, 期望 %d",
			n, got, n)
	}
}

// TestRecordReconnect_ResultIsolation 验证不同 result 互不干扰。
func TestRecordReconnect_ResultIsolation(t *testing.T) {
	channelID := "ch-reconnect-isolation"

	successBefore := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, "success"),
	)
	failBefore := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, "fail"),
	)

	RecordReconnect(channelID, "success")

	successAfter := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, "success"),
	)
	failAfter := testutil.ToFloat64(
		VideoReaderReconnectTotal.WithLabelValues(channelID, "fail"),
	)

	if got := successAfter - successBefore; got != 1 {
		t.Errorf("success 计数器增量 = %v, 期望 1", got)
	}
	if got := failAfter - failBefore; got != 0 {
		t.Errorf("fail 计数器不应变化, 增量 = %v", got)
	}
}

// ---------------------------------------------------------------------------
// TestRecordTrackerMetrics — 完整 Delta 上报
// ---------------------------------------------------------------------------
