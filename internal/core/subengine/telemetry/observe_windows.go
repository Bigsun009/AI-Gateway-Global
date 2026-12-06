package telemetry

import (
	"golang.org/x/sys/windows"
	"math"
	"unsafe"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var psapi = windows.NewLazySystemDLL("psapi.dll")
var systemTimes = kernel.NewProc("GetSystemTimes")
var memoryStatus = kernel.NewProc("GlobalMemoryStatusEx")
var processMemory = psapi.NewProc("GetProcessMemoryInfo")
var performanceInfo = psapi.NewProc("GetPerformanceInfo")
var processHandleCount = kernel.NewProc("GetProcessHandleCount")

// PERFORMANCE_INFORMATION, native pointer-sized SIZE_T fields.
type performanceInformation struct {
	Size                                                                                                                                    uint32
	CommitTotal, CommitLimit, CommitPeak, PhysicalTotal, PhysicalAvailable, SystemCache, KernelTotal, KernelPaged, KernelNonpaged, PageSize uintptr
	HandleCount, ProcessCount, ThreadCount                                                                                                  uint32
}

type memoryStatusEx struct {
	Length, Load                                                                          uint32
	TotalPhys, AvailPhys, TotalPage, AvailPage, TotalVirtual, AvailVirtual, AvailExtended uint64
}
type processMemoryCounters struct {
	Size, Faults                                                                                                                   uint32
	PeakWorkingSet, WorkingSet, QuotaPeakPaged, QuotaPaged, QuotaPeakNonPaged, QuotaNonPaged, Pagefile, PeakPagefile, PrivateUsage uintptr
}

func ticks(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
func readOS() raw {
	var r raw
	var idle, kernelTime, user windows.Filetime
	if systemTimes.Find() == nil {
		ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernelTime)), uintptr(unsafe.Pointer(&user)))
		k, u, i := ticks(kernelTime), ticks(user), ticks(idle)
		if ok != 0 && k <= math.MaxUint64-u && i <= k {
			r.total = k + u
			r.idle = i
			r.cpuOK = r.total > 0
		}
	}
	r.ram = readHostMemory()
	p := processMemoryCounters{}
	p.Size = uint32(unsafe.Sizeof(p))
	if processMemory.Find() == nil {
		ok, _, _ := processMemory.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&p)), uintptr(p.Size))
		if ok != 0 {
			v := uint64(p.WorkingSet)
			r.rss = &v
			peakRSS, private, peakCommit := uint64(p.PeakWorkingSet), uint64(p.PrivateUsage), uint64(p.PeakPagefile)
			r.metrics.PeakRSS = &peakRSS
			r.metrics.PrivateCommit = &private
			r.metrics.PeakCommit = &peakCommit
		}
	}
	var perf performanceInformation
	perf.Size = uint32(unsafe.Sizeof(perf))
	if performanceInfo.Find() == nil {
		if ok, _, _ := performanceInfo.Call(uintptr(unsafe.Pointer(&perf)), uintptr(perf.Size)); ok != 0 {
			r.commit = commitPages(uint64(perf.CommitTotal), uint64(perf.CommitLimit), uint64(perf.CommitPeak), uint64(perf.PageSize))
		}
	}
	if processHandleCount.Find() == nil {
		var count uint32
		if ok, _, _ := processHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&count))); ok != 0 {
			n := uint64(count)
			r.metrics.Handles = &n
		}
	}
	var created, exited windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernelTime, &user) == nil {
		k, u := ticks(kernelTime), ticks(user)
		if k <= math.MaxUint64-u && k+u <= math.MaxUint64/100 {
			v := (k + u) * 100
			r.process = &v
		}
	}
	return r
}

func readHostMemory() *Memory {
	m := memoryStatusEx{}
	m.Length = uint32(unsafe.Sizeof(m))
	if memoryStatus.Find() == nil {
		ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m)))
		if ok != 0 && m.TotalPhys > 0 && m.AvailPhys <= m.TotalPhys {
			return &Memory{m.TotalPhys, m.AvailPhys}
		}
	}
	return nil
}
