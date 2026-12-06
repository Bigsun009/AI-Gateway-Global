package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"math"
	"time"
)

// Dashboard is a bounded, comparable projection of existing OS telemetry.
// A missing measurement is never represented as zero utilization.
type Dashboard struct {
	ObservedAt                                       time.Time
	CPUKnown                                         bool
	CPUPermille                                      uint32
	RAMTotal, RAMAvailable                           uint64
	MetricsMask                                      uint32
	RSS, PeakRSS, PrivateCommit, PeakCommit, Handles uint64
	ProcessCPUPermille                               uint32
	CommitLimit, CommitUsed, CommitPeak              uint64
}

const (
	MetricRSS uint32 = 1 << iota
	MetricPeakRSS
	MetricPrivateCommit
	MetricPeakCommit
	MetricHandles
	MetricProcessCPU
	MetricSystemCommit
	metricAll = (1 << iota) - 1
)

type GPUDeviceView struct {
	Name              string
	Index             uint32
	BusyKnown         bool
	Busy, MemoryBusy  uint32
	Total, Used, Free uint64
}
type GPUView struct {
	ObservedAt time.Time
	State      string
	// Only report an aggregate if every enumerated device has valid VRAM data.
	Total, Used uint64
	DeviceCount uint32
	Count       uint32
	Devices     [gpu.MaxDevices]GPUDeviceView
}

func dashboard(v telemetry.Snapshot) Dashboard {
	d := Dashboard{ObservedAt: v.ObservedAt}
	if p := v.CPU.Utilization; p != nil && !math.IsNaN(*p) && *p >= 0 && *p <= 100 {
		d.CPUKnown = true
		d.CPUPermille = uint32(math.Round(*p * 10))
	}
	if m := v.RAM; m != nil && m.Total > 0 && m.Available <= m.Total {
		d.RAMTotal = m.Total
		d.RAMAvailable = m.Available
	}
	for _, m := range []struct {
		bit uint32
		src *uint64
		dst *uint64
	}{
		{MetricRSS, v.ProcessRSS, &d.RSS}, {MetricPeakRSS, v.Process.PeakRSS, &d.PeakRSS}, {MetricPrivateCommit, v.Process.PrivateCommit, &d.PrivateCommit}, {MetricPeakCommit, v.Process.PeakCommit, &d.PeakCommit}, {MetricHandles, v.Process.Handles, &d.Handles},
	} {
		if m.src != nil {
			d.MetricsMask |= m.bit
			*m.dst = *m.src
		}
	}
	if x := v.Process.CPUPercent; x != nil && !math.IsNaN(*x) && *x >= 0 && *x <= 100 {
		d.MetricsMask |= MetricProcessCPU
		d.ProcessCPUPermille = uint32(math.Round(*x * 10))
	}
	if c := v.Commit; c != nil && c.Limit > 0 && c.Used <= c.Limit && c.Peak >= c.Used {
		d.MetricsMask |= MetricSystemCommit
		d.CommitLimit = c.Limit
		d.CommitUsed = c.Used
		d.CommitPeak = c.Peak
	}
	return d
}
func gpuView(v gpu.Snapshot) GPUView {
	d := GPUView{ObservedAt: v.ObservedAt, State: v.State, DeviceCount: v.DeviceCount}
	for i, x := range v.Devices {
		if i >= gpu.MaxDevices || uint32(i) >= v.DeviceCount {
			break
		}
		q := GPUDeviceView{Name: x.Name, Index: uint32(i)}
		if x.BusyPercent != nil && x.MemoryBusyPercent != nil && *x.BusyPercent <= 100 && *x.MemoryBusyPercent <= 100 {
			q.BusyKnown = true
			q.Busy = *x.BusyPercent
			q.MemoryBusy = *x.MemoryBusyPercent
		}
		if m := x.VRAM; m != nil && m.Total > 0 && m.Used <= m.Total && m.Free <= m.Total-m.Used {
			q.Total = m.Total
			q.Used = m.Used
			q.Free = m.Free
		}
		d.Devices[i] = q
		d.Count++
	}
	if v.DeviceCount == 0 || len(v.Devices) != int(v.DeviceCount) || v.DeviceCount > gpu.MaxDevices {
		return d
	}
	// The optional aggregate is only a display summary, not a memory pool.
	for i := uint32(0); i < d.Count; i++ {
		m := d.Devices[i]
		if m.Total == 0 || math.MaxUint64-d.Total < m.Total || math.MaxUint64-d.Used < m.Used {
			d.Total = 0
			d.Used = 0
			return d
		}
		d.Total += m.Total
		d.Used += m.Used
	}
	return d
}
func putDashboard(e *agp.Encoder, v Dashboard) {
	putTime(e, v.ObservedAt)
	e.PutBool(v.CPUKnown)
	e.PutU32(v.CPUPermille)
	e.PutU64(v.RAMTotal)
	e.PutU64(v.RAMAvailable)
	e.PutU32(v.MetricsMask)
	for _, x := range []uint64{v.RSS, v.PeakRSS, v.PrivateCommit, v.PeakCommit, v.Handles, v.CommitLimit, v.CommitUsed, v.CommitPeak} {
		e.PutU64(x)
	}
	e.PutU32(v.ProcessCPUPermille)
}
func getDashboard(d *agp.Decoder) Dashboard {
	v := Dashboard{ObservedAt: getTime(d), CPUKnown: d.Bool(), CPUPermille: d.U32(), RAMTotal: d.U64(), RAMAvailable: d.U64()}
	v.MetricsMask = d.U32()
	for _, x := range []*uint64{&v.RSS, &v.PeakRSS, &v.PrivateCommit, &v.PeakCommit, &v.Handles, &v.CommitLimit, &v.CommitUsed, &v.CommitPeak} {
		*x = d.U64()
	}
	v.ProcessCPUPermille = d.U32()
	d.Require(v.MetricsMask & ^uint32(metricAll) == 0 && v.ProcessCPUPermille <= 1000 && (v.MetricsMask&MetricProcessCPU != 0 || v.ProcessCPUPermille == 0), "invalid process telemetry")
	for _, m := range []struct {
		bit uint32
		x   uint64
	}{{MetricRSS, v.RSS}, {MetricPeakRSS, v.PeakRSS}, {MetricPrivateCommit, v.PrivateCommit}, {MetricPeakCommit, v.PeakCommit}, {MetricHandles, v.Handles}} {
		d.Require(v.MetricsMask&m.bit != 0 || m.x == 0, "unexpected process metric")
	}
	d.Require((v.MetricsMask&MetricSystemCommit == 0 && v.CommitLimit == 0 && v.CommitUsed == 0 && v.CommitPeak == 0) || (v.MetricsMask&MetricSystemCommit != 0 && v.CommitLimit > 0 && v.CommitUsed <= v.CommitLimit && v.CommitPeak >= v.CommitUsed), "invalid commit telemetry")
	d.Require(v.CPUPermille <= 1000 && (v.CPUKnown || v.CPUPermille == 0) && v.RAMAvailable <= v.RAMTotal, "invalid host telemetry")
	return v
}
func putGPUView(e *agp.Encoder, v GPUView) {
	putTime(e, v.ObservedAt)
	e.PutString(v.State)
	e.PutU64(v.Total)
	e.PutU64(v.Used)
	e.PutU32(v.DeviceCount)
	e.PutU32(v.Count)
	for i := uint32(0); i < min(v.Count, uint32(gpu.MaxDevices)); i++ {
		x := v.Devices[i]
		e.PutString(x.Name)
		e.PutU32(x.Index)
		e.PutBool(x.BusyKnown)
		e.PutU32(x.Busy)
		e.PutU32(x.MemoryBusy)
		e.PutU64(x.Total)
		e.PutU64(x.Used)
		e.PutU64(x.Free)
	}
}
func getGPUView(d *agp.Decoder) GPUView {
	v := GPUView{ObservedAt: getTime(d), State: d.String(64), Total: d.U64(), Used: d.U64(), DeviceCount: d.U32()}
	n := d.Count(gpu.MaxDevices)
	v.Count = uint32(n)
	for i := 0; i < n; i++ {
		x := GPUDeviceView{Name: d.String(128), Index: d.U32(), BusyKnown: d.Bool(), Busy: d.U32(), MemoryBusy: d.U32(), Total: d.U64(), Used: d.U64(), Free: d.U64()}
		d.Require(x.Index == uint32(i) && x.Busy <= 100 && x.MemoryBusy <= 100 && (x.BusyKnown || x.Busy == 0 && x.MemoryBusy == 0) && x.Used <= x.Total && x.Free <= x.Total-x.Used, "invalid device telemetry")
		v.Devices[i] = x
	}
	d.Require(v.Count <= v.DeviceCount, "invalid device count")
	d.Require(v.Used <= v.Total && (v.Total == 0 || (v.DeviceCount > 0 && v.DeviceCount <= gpu.MaxDevices && v.Count == v.DeviceCount)), "invalid GPU telemetry")
	if v.Total > 0 {
		var sumTotal, sumUsed uint64
		for i := uint32(0); i < v.Count; i++ {
			x := v.Devices[i]
			if x.Total == 0 || math.MaxUint64-sumTotal < x.Total || math.MaxUint64-sumUsed < x.Used {
				d.Require(false, "invalid aggregate GPU telemetry")
				break
			}
			sumTotal += x.Total
			sumUsed += x.Used
		}
		d.Require(sumTotal == v.Total && sumUsed == v.Used, "inconsistent aggregate GPU telemetry")
	}
	return v
}
