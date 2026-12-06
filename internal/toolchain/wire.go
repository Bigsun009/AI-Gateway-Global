package toolchain

import (
	"aigateway/internal/agp"
	"aigateway/internal/toolpolicy"
)

func PutLimits(e *agp.Encoder, l toolpolicy.Limits) {
	e.PutU32(l.CPUPercent)
	e.PutU32(l.MemoryMiB)
	e.PutU32(l.Processes)
}
func GetLimits(d *agp.Decoder) toolpolicy.Limits {
	l := toolpolicy.Limits{CPUPercent: d.U32(), MemoryMiB: d.U32(), Processes: d.U32()}
	d.Require(l.Validate() == nil, "invalid tool limits")
	return l
}

// One schema shared by the holon and the desktop control client.
func PutSmokeReport(e *agp.Encoder, r SmokeReport) {
	e.PutU32(2) // schema: legacy boolean 0/1 cannot be mistaken for this version
	e.PutBool(r.RequestedLimits != nil)
	if r.RequestedLimits != nil {
		PutLimits(e, *r.RequestedLimits)
	}
	e.PutBool(r.Passed)
	e.PutU32(uint32(r.FilesVerified))
	e.PutString(r.Issue)
	e.PutU32(uint32(len(r.Results)))
	for _, v := range r.Results {
		e.PutString(v.Name)
		e.PutU32(v.ExitCode)
		e.PutString(v.Output)
		e.PutString(v.Error)
		e.PutBool(v.Truncated)
		putJob(e, v.Job)
	}
}
func GetSmokeReport(d *agp.Decoder) SmokeReport {
	d.Require(d.U32() == 2, "unsupported smoke report schema")
	var l *toolpolicy.Limits
	if d.Bool() {
		v := GetLimits(d)
		l = &v
	}
	r := SmokeReport{RequestedLimits: l, Passed: d.Bool(), FilesVerified: int(d.U32()), Issue: d.String(32768), Results: []Result{}}
	d.Require(r.FilesVerified <= maxFiles, "invalid files verified count")
	for range d.Count(18) {
		r.Results = append(r.Results, Result{Name: d.String(256), ExitCode: d.U32(), Output: d.String(65536), Error: d.String(32768), Truncated: d.Bool(), Job: getJob(d)})
	}
	return r
}

func putMetric(e *agp.Encoder, v *uint64) {
	e.PutBool(v != nil)
	if v != nil {
		e.PutU64(*v)
	}
}
func getMetric(d *agp.Decoder) *uint64 {
	if !d.Bool() {
		return nil
	}
	v := d.U64()
	return &v
}
func putJob(e *agp.Encoder, j *JobMetrics) {
	e.PutBool(j != nil)
	if j == nil {
		return
	}
	e.PutBool(j.Accounting != nil)
	if a := j.Accounting; a != nil {
		e.PutU64(a.CPUTime100ns)
		e.PutU32(a.TotalProcesses)
		e.PutU32(a.LimitTerminatedProcesses)
		e.PutU64(a.ReadBytes)
		e.PutU64(a.WriteBytes)
		e.PutU64(a.OtherBytes)
	}
	putMetric(e, j.PeakProcessMemoryBytes)
	putMetric(e, j.PeakJobMemoryBytes)
}
func getJob(d *agp.Decoder) *JobMetrics {
	if !d.Bool() {
		return nil
	}
	j := &JobMetrics{}
	if d.Bool() {
		a := &JobUsage{CPUTime100ns: d.U64(), TotalProcesses: d.U32(), LimitTerminatedProcesses: d.U32(), ReadBytes: d.U64(), WriteBytes: d.U64(), OtherBytes: d.U64()}
		d.Require(a.TotalProcesses > 0 && a.LimitTerminatedProcesses <= a.TotalProcesses, "invalid job counters")
		j.Accounting = a
	}
	j.PeakProcessMemoryBytes = getMetric(d)
	j.PeakJobMemoryBytes = getMetric(d)
	d.Require(j.Accounting != nil || j.PeakProcessMemoryBytes != nil || j.PeakJobMemoryBytes != nil, "empty job telemetry")
	return j
}
