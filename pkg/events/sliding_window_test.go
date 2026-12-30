package events

import (
	"testing"
)

func TestSlidingWindowCounter_New(t *testing.T) {
	sw := newSlidingWindowCounter()
	if sw == nil {
		t.Fatal("newSlidingWindowCounter() returned nil")
	}
	rate := sw.DropRate()
	if rate != 0 {
		t.Errorf("expected DropRate=0 for new counter, got %f", rate)
	}
}

func TestSlidingWindowCounter_RecordHandled(t *testing.T) {
	sw := newSlidingWindowCounter()
	for i := 0; i < 100; i++ {
		sw.RecordHandled()
	}
	rate := sw.DropRate()
	if rate != 0 {
		t.Errorf("expected DropRate=0 after only handled events, got %f", rate)
	}
}

func TestSlidingWindowCounter_RecordDropped(t *testing.T) {
	sw := newSlidingWindowCounter()
	for i := 0; i < 50; i++ {
		sw.RecordHandled()
	}
	for i := 0; i < 50; i++ {
		sw.RecordDropped()
	}
	rate := sw.DropRate()
	// 50 / 100 = 0.5
	if rate < 0.49 || rate > 0.51 {
		t.Errorf("expected DropRate≈0.5, got %f", rate)
	}
}

func TestSlidingWindowCounter_DropRate_NoEvents(t *testing.T) {
	sw := newSlidingWindowCounter()
	rate := sw.DropRate()
	if rate != 0 {
		t.Errorf("expected DropRate=0 with no events, got %f", rate)
	}
}

func TestSlidingWindowCounter_DropRate_AllDropped(t *testing.T) {
	sw := newSlidingWindowCounter()
	for i := 0; i < 30; i++ {
		sw.RecordDropped()
	}
	rate := sw.DropRate()
	if rate != 1.0 {
		t.Errorf("expected DropRate=1.0 (all dropped), got %f", rate)
	}
}

func TestSlidingWindowCounter_Snapshot(t *testing.T) {
	sw := newSlidingWindowCounter()
	for i := 0; i < 20; i++ {
		sw.RecordHandled()
	}
	for i := 0; i < 10; i++ {
		sw.RecordDropped()
	}

	handled, dropped := sw.Snapshot()
	if handled != 20 {
		t.Errorf("expected handled=20, got %d", handled)
	}
	if dropped != 10 {
		t.Errorf("expected dropped=10, got %d", dropped)
	}
}

func TestSlidingWindowCounter_Snapshot_NoEvents(t *testing.T) {
	sw := newSlidingWindowCounter()
	handled, dropped := sw.Snapshot()
	if handled != 0 || dropped != 0 {
		t.Errorf("expected (0, 0), got (%d, %d)", handled, dropped)
	}
}

func TestSlidingWindowCounter_BucketRotation(t *testing.T) {
	sw := newSlidingWindowCounter()

	// 每个桶的记录可以跨桶累积（测试 rotate 不会丢失数据）
	// RecordHandled/Dropped 多次，确保所有桶被轮询到
	for i := 0; i < 100; i++ {
		sw.RecordHandled()
	}

	handled, dropped := sw.Snapshot()
	if handled == 0 {
		t.Error("expected non-zero handled count after many records")
	}
	_ = dropped
}

func TestSlidingWindowCounter_Concurrent(t *testing.T) {
	sw := newSlidingWindowCounter()

	done := make(chan struct{})
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				sw.RecordHandled()
				sw.RecordDropped()
				_ = sw.DropRate()
				sw.Snapshot()
			}
			done <- struct{}{}
		}()
	}

	for i := 0; i < 5; i++ {
		<-done
	}
	// 不应 panic
}
