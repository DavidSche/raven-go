package dsl

import (
	"time"
)

const ringBufferSize = 4096

type WindowSample struct {
	Timestamp time.Time
	Value     float64
}

type AggResult struct {
	Count int
	Value float64
}

type AggregateExecutor struct {
	windowSec int
	ring      [ringBufferSize]WindowSample
	ringHead  int
	ringLen   int
}

func NewAggregateExecutor(aggDef *Aggregate) *AggregateExecutor {
	windowSec := 60
	if aggDef != nil && aggDef.WindowSec > 0 {
		windowSec = aggDef.WindowSec
	}
	return &AggregateExecutor{
		windowSec: windowSec,
	}
}

func (a *AggregateExecutor) WindowSec() int {
	return a.windowSec
}

func (a *AggregateExecutor) Process(detections int, timestamp time.Time) *AggResult {
	if a.windowSec == 0 {
		return &AggResult{Count: detections, Value: float64(detections)}
	}

	for i := 0; i < detections; i++ {
		a.ring[a.ringHead] = WindowSample{Timestamp: timestamp, Value: 1.0}
		a.ringHead = (a.ringHead + 1) % ringBufferSize
		if a.ringLen < ringBufferSize {
			a.ringLen++
		}
	}

	window := time.Duration(a.windowSec) * time.Second
	count := 0
	for i := 0; i < a.ringLen; i++ {
		idx := (a.ringHead - a.ringLen + i + ringBufferSize) % ringBufferSize
		if timestamp.Sub(a.ring[idx].Timestamp) <= window {
			count++
		}
	}

	return &AggResult{Count: count, Value: float64(count)}
}

func (a *AggregateExecutor) Reset() {
	a.ringLen = 0
	a.ringHead = 0
}
