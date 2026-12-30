//go:build !windows

package scenario

import (
	"errors"
	"time"
)

type stabilityProcessStats struct {
	workingSetBytes uint64
	heapAllocBytes  uint64
	privateBytes    uint64
	cpuTotal        time.Duration
}

func readStabilityProcessStats() (stabilityProcessStats, error) {
	return stabilityProcessStats{}, errors.New("process RSS/private CPU sampling is only implemented on Windows")
}
