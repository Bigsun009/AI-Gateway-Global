package telemetry

import (
	"runtime"
	"testing"
	"time"
)

func TestSamplerDeltaCacheAndCopies(t *testing.T) {
	n := 0
	s := &Sampler{read: func() raw {
		n++
		v := uint64(42)
		return raw{total: uint64(n) * 100, idle: uint64(n) * 25, cpuOK: true, ram: &Memory{100, 60}, rss: &v, process: &v}
	}}
	a := s.Sample()
	if a.CPU.Utilization != nil || a.RAM == nil {
		t.Fatal(a)
	}
	a.RAM.Total = 0
	*a.ProcessRSS = 0
	b := s.Sample()
	if n != 1 || b.RAM.Total != 100 || *b.ProcessRSS != 42 {
		t.Fatal(b, n)
	}
	s.at = time.Now().Add(-2 * time.Second)
	c := s.Sample()
	if c.CPU.Utilization == nil || *c.CPU.Utilization != 75 || n != 2 {
		t.Fatal(c, n)
	}
	*c.CPU.Utilization = 0
	if *s.Sample().CPU.Utilization != 75 {
		t.Fatal("aliased cache")
	}
	s.at = time.Now().Add(-2 * time.Second)
	s.read = func() raw { return raw{total: 1, idle: 0, cpuOK: true} }
	d := s.Sample()
	if d.CPU.Utilization != nil || d.RAM != nil || d.GPU != "not_observed" || d.VRAM != "not_observed" {
		t.Fatal(d)
	}
}
func TestOSSnapshot(t *testing.T) {
	s := New().Sample()
	if s.Version != 1 || s.CPU.Logical < 1 || s.ObservedAt.IsZero() || s.Source != runtime.GOOS || s.GPU != "not_observed" || s.VRAM != "not_observed" {
		t.Fatal(s)
	}
	if runtime.GOOS == "linux" && (s.RAM == nil || s.RAM.Total == 0 || s.RAM.Available > s.RAM.Total || s.ProcessRSS == nil || s.CPU.ProcessTimeNS == nil) {
		t.Fatal(s)
	}
}

func TestCommitPagesAndMetricCopies(t *testing.T) {
	if got := commitPages(2, 4, 5, 4096); got == nil || *got != (Commit{Limit: 16384, Used: 8192, Peak: 20480}) {
		t.Fatal(got)
	}
	for _, x := range [][4]uint64{{1, 0, 1, 1}, {2, 1, 2, 1}, {2, 4, 1, 1}, {1, 4, 1, 0}, {1, ^uint64(0), 1, 2}, {1, 4, ^uint64(0), 2}} {
		if commitPages(x[0], x[1], x[2], x[3]) != nil {
			t.Fatal(x)
		}
	}
	x := uint64(23)
	a := Snapshot{Commit: &Commit{Limit: 100, Used: 30, Peak: 40}, Process: ProcessMetrics{PrivateCommit: &x, PeakCommit: &x, PeakRSS: &x, Handles: &x}}
	b := clone(a)
	b.Commit.Used = 0
	*b.Process.Handles = 0
	*b.Process.PrivateCommit = 0
	*b.Process.PeakCommit = 0
	*b.Process.PeakRSS = 0
	if a.Commit.Used != 30 || x != 23 {
		t.Fatal(a, x)
	}
}
func TestProcessCPUDeltaAndReset(t *testing.T) {
	n := uint64(1)
	s := &Sampler{read: func() raw { v := n; return raw{process: &v} }}
	if s.Sample().Process.CPUPercent != nil {
		t.Fatal("first measurement known")
	}
	n += 1000000000
	s.at = time.Now().Add(-2 * time.Second)
	a := s.Sample()
	if a.Process.CPUPercent == nil || *a.Process.CPUPercent <= 0 || *a.Process.CPUPercent > 100 {
		t.Fatal(a)
	}
	*a.Process.CPUPercent = -1
	if *s.Sample().Process.CPUPercent <= 0 {
		t.Fatal("aliased CPU")
	}
	n = 0
	s.at = time.Now().Add(-2 * time.Second)
	if s.Sample().Process.CPUPercent != nil {
		t.Fatal("counter reset")
	}
}
