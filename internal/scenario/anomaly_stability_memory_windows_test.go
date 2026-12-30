//go:build windows

package scenario

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

type stabilityProcessStats struct {
	workingSetBytes uint64
	heapAllocBytes  uint64
	privateBytes    uint64
	cpuTotal        time.Duration
}

type stabilityMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

var (
	stabilityProcGetCurrentProcess    = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentProcess")
	stabilityProcGetProcessMemoryInfo = syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	stabilityProcGetProcessTimes      = syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessTimes")
)

func readStabilityProcessStats() (stabilityProcessStats, error) {
	if err := stabilityProcGetProcessMemoryInfo.Find(); err != nil {
		return stabilityProcessStats{}, fmt.Errorf("GetProcessMemoryInfo unavailable: %w", err)
	}
	if err := stabilityProcGetProcessTimes.Find(); err != nil {
		return stabilityProcessStats{}, fmt.Errorf("GetProcessTimes unavailable: %w", err)
	}

	handle, _, _ := stabilityProcGetCurrentProcess.Call()
	counters := stabilityMemoryCounters{cb: uint32(unsafe.Sizeof(stabilityMemoryCounters{}))}
	if result, _, errno := stabilityProcGetProcessMemoryInfo.Call(
		handle,
		uintptr(unsafe.Pointer(&counters)),
		uintptr(unsafe.Sizeof(counters)),
	); result == 0 {
		return stabilityProcessStats{}, fmt.Errorf("GetProcessMemoryInfo failed: %w", errno)
	}

	var creationTime, exitTime, kernelTime, userTime syscall.Filetime
	if result, _, errno := stabilityProcGetProcessTimes.Call(
		handle,
		uintptr(unsafe.Pointer(&creationTime)),
		uintptr(unsafe.Pointer(&exitTime)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	); result == 0 {
		return stabilityProcessStats{}, fmt.Errorf("GetProcessTimes failed: %w", errno)
	}
	cpuTotal := time.Duration(kernelTime.Nanoseconds()) + time.Duration(userTime.Nanoseconds())
	var goMemStats runtime.MemStats
	runtime.ReadMemStats(&goMemStats)

	return stabilityProcessStats{
		workingSetBytes: uint64(counters.workingSetSize),
		heapAllocBytes:  goMemStats.HeapAlloc,
		privateBytes:    uint64(counters.privateUsage),
		cpuTotal:        cpuTotal,
	}, nil
}
