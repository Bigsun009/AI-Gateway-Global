package telemetry

import (
	"testing"
	"unsafe"
)

func TestWindowsMetricABIAndCounters(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(performanceInformation{}) != 104 || unsafe.Sizeof(processMemoryCounters{}) != 80 || unsafe.Sizeof(memoryStatusEx{}) != 64) {
		t.Fatal("unexpected Windows x64 metric ABI")
	}
	r := readOS()
	if r.ram == nil || r.rss == nil || r.commit == nil || r.metrics.PrivateCommit == nil || r.metrics.PeakRSS == nil || r.metrics.PeakCommit == nil || r.metrics.Handles == nil {
		t.Fatalf("missing Windows system metrics: %+v", r)
	}
	if r.commit.Used > r.commit.Limit || r.commit.Peak < r.commit.Used || *r.metrics.PeakRSS < *r.rss || *r.metrics.Handles == 0 {
		t.Fatal("inconsistent counters", r)
	}
}
