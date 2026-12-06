package toolchain

import (
	"aigateway/internal/agp"
	"aigateway/internal/toolpolicy"
	"math"
	"reflect"
	"testing"
)

func TestCheckedJobUsage(t *testing.T) {
	a := checkedJobUsage(math.MaxInt64, math.MaxInt64, 9, 0, 2, 100, 200, 300)
	if a == nil || a.CPUTime100ns != math.MaxUint64-1 || a.ReadBytes != 100 || a.TotalProcesses != 9 {
		t.Fatal(a)
	}
	for _, a := range []*JobUsage{checkedJobUsage(-1, 1, 1, 0, 0, 0, 0, 0), checkedJobUsage(1, -1, 1, 0, 0, 0, 0, 0), checkedJobUsage(1, 1, 0, 0, 0, 0, 0, 0), checkedJobUsage(1, 1, 1, 1, 0, 0, 0, 0), checkedJobUsage(1, 1, 1, 0, 2, 0, 0, 0)} {
		if a != nil {
			t.Fatal(a)
		}
	}
}
func TestJobWireRoundtripAndTruncation(t *testing.T) {
	l := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 768, Processes: 3}
	peak := uint64(123456)
	report := SmokeReport{RequestedLimits: &l, Results: []Result{{Name: "none"}, {Name: "full", Job: &JobMetrics{Accounting: checkedJobUsage(1, 2, 2, 0, 1, 40, 50, 60), PeakProcessMemoryBytes: &peak}}, {Name: "partial", Job: &JobMetrics{PeakJobMemoryBytes: &peak}}}}
	var e agp.Encoder
	PutSmokeReport(&e, report)
	b, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := agp.Decode(b)
	got := GetSmokeReport(&d)
	if err = d.End(); err != nil || !reflect.DeepEqual(got, report) {
		t.Fatal(got, err)
	}
	for i := range b {
		d := agp.Decode(b[:i])
		_ = GetSmokeReport(&d)
		if d.End() == nil {
			t.Fatalf("accepted truncated report %d", i)
		}
	}
	for _, j := range []*JobMetrics{{}, {Accounting: &JobUsage{TotalProcesses: 1, LimitTerminatedProcesses: 2}}} {
		var e agp.Encoder
		PutSmokeReport(&e, SmokeReport{Results: []Result{{Job: j}}})
		b, _ := e.Bytes()
		d := agp.Decode(b)
		_ = GetSmokeReport(&d)
		if d.End() == nil {
			t.Fatal("invalid counters accepted")
		}
	}
}
