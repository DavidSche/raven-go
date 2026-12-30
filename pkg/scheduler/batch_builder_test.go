package scheduler

import (
	"testing"
	"time"
)

func receiveBatch(t *testing.T, output <-chan *Batch) *Batch {
	t.Helper()
	select {
	case batch := <-output:
		if batch == nil {
			t.Fatal("batch builder emitted nil batch")
		}
		return batch
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for batch")
		return nil
	}
}

func assertChannelFrameCounts(t *testing.T, batch *Batch) {
	t.Helper()
	counts := make(map[string][]int64)
	for _, task := range batch.Tasks {
		counts[task.ChannelID] = append(counts[task.ChannelID], task.FrameID)
	}
	if len(counts) != 2 {
		t.Fatalf("batch channels = %v, want 2 channels", counts)
	}
	for channelID, frameIDs := range counts {
		if len(frameIDs) != 2 {
			t.Fatalf("channel %s got %d tasks, want fair cap of 2", channelID, len(frameIDs))
		}
		if frameIDs[0] > frameIDs[1] {
			t.Fatalf("channel %s frame order = %v, want FIFO", channelID, frameIDs)
		}
	}
}

func TestFairBatchBuilder_FairPerChannelCap(t *testing.T) {
	input := make(chan *ScheduledTask, 4)
	builder := NewFairBatchBuilder(input, &FairBatchBuilderConfig{
		MaxBatch:          4,
		MaxPerChannel:     2,
		Timeout:           time.Second,
		OutputSize:        1,
		MaxFrameGap:       0,
		MaxWaitPerChannel: time.Second,
	})
	builder.Start()
	defer builder.Stop()

	input <- newScheduledTask("camera-a", 1)
	input <- newScheduledTask("camera-a", 2)
	input <- newScheduledTask("camera-b", 1)
	input <- newScheduledTask("camera-b", 2)

	assertChannelFrameCounts(t, receiveBatch(t, builder.Output()))
}

func TestFairBatchBuilder_TimeoutFlush(t *testing.T) {
	input := make(chan *ScheduledTask, 1)
	builder := NewFairBatchBuilder(input, &FairBatchBuilderConfig{
		MaxBatch:          4,
		MaxPerChannel:     2,
		Timeout:           20 * time.Millisecond,
		OutputSize:        1,
		MaxFrameGap:       0,
		MaxWaitPerChannel: 0,
	})
	builder.Start()
	defer builder.Stop()

	input <- newScheduledTask("camera-a", 1)
	batch := receiveBatch(t, builder.Output())
	if len(batch.Tasks) != 1 || batch.Tasks[0].ChannelID != "camera-a" || batch.Tasks[0].FrameID != 1 {
		t.Fatalf("timeout batch = %+v, want one camera-a frame 1 task", batch.Tasks)
	}
}

func TestFairBatchBuilder_FrameGapFlush(t *testing.T) {
	input := make(chan *ScheduledTask, 3)
	builder := NewFairBatchBuilder(input, &FairBatchBuilderConfig{
		MaxBatch:          4,
		MaxPerChannel:     4,
		Timeout:           time.Second,
		OutputSize:        4,
		MaxFrameGap:       10,
		MaxWaitPerChannel: 0,
	})
	builder.Start()
	defer builder.Stop()

	input <- newScheduledTask("camera-a", 1)
	input <- newScheduledTask("camera-a", 2)
	input <- newScheduledTask("camera-a", 100)
	close(input)

	first := receiveBatch(t, builder.Output())
	if len(first.Tasks) != 2 || first.Tasks[0].FrameID != 1 || first.Tasks[1].FrameID != 2 {
		t.Fatalf("frame gap batch = %+v, want frames 1 and 2", first.Tasks)
	}
	second := receiveBatch(t, builder.Output())
	if len(second.Tasks) != 1 || second.Tasks[0].FrameID != 100 {
		t.Fatalf("post-gap batch = %+v, want frame 100", second.Tasks)
	}
}

func TestFairBatchBuilder_SetMaxBatchBounds(t *testing.T) {
	builder := NewFairBatchBuilder(make(chan *ScheduledTask), nil)
	builder.SetMaxBatch(0)
	if got := builder.GetMaxBatch(); got != 1 {
		t.Fatalf("max batch after zero = %d, want 1", got)
	}
	builder.SetMaxBatch(-2)
	if got := builder.GetMaxBatch(); got != 1 {
		t.Fatalf("max batch after negative = %d, want 1", got)
	}
	builder.SetMaxBatch(7)
	if got := builder.GetMaxBatch(); got != 7 {
		t.Fatalf("max batch = %d, want 7", got)
	}
}
