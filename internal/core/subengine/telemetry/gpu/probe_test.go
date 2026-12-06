package gpu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--gpu-probe" {
		if filepath.Base(os.Args[0]) == "hung-probe" {
			time.Sleep(time.Hour)
			os.Exit(1)
		}
		if Run(os.Stdin) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func exampleReport() Report {
	a, b := uint32(0), uint32(100)
	return Report{State: "observed", Source: "nvml_system32", DeviceCount: 1, Devices: []Device{{Index: 0, Name: "NVIDIA GPU", State: "observed", BusyPercent: &a, MemoryBusyPercent: &b, VRAM: &Memory{Total: 100, Used: 60, Free: 40}}}}
}
func TestWireRoundtripAndEveryTruncation(t *testing.T) {
	r := exampleReport()
	b, err := encode(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode(b)
	if err != nil || !reflect.DeepEqual(r, got) {
		t.Fatal(got, err)
	}
	for i := range b {
		if _, err = decode(b[:i]); err == nil {
			t.Fatalf("accepted truncation %d", i)
		}
	}
	if _, err = decode(append(b, 0)); err == nil {
		t.Fatal("trailing bytes accepted")
	}
	for _, state := range []string{"no_devices", "driver_unavailable", "driver_api_unavailable", "init_failed", "enumeration_failed", "cleanup_failed"} {
		r := empty(state, "nvml_system32")
		b, err := encode(r)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decode(b)
		if err != nil || !reflect.DeepEqual(r, got) {
			t.Fatal(got, err)
		}
	}
}
func TestRejectFalseMeasurements(t *testing.T) {
	for i, mutate := range []func(*Report){
		func(r *Report) { r.DeviceCount = 2 }, func(r *Report) { r.Devices[0].Index = 1 }, func(r *Report) { r.Devices[0].Name = "bad\nname" }, func(r *Report) { r.Devices[0].VRAM.Total = 0 }, func(r *Report) { r.Devices[0].VRAM.Free = 41 }, func(r *Report) { r.Devices[0].VRAM.Used = 101 }, func(r *Report) { *r.Devices[0].BusyPercent = 101 }, func(r *Report) { r.Devices[0].MemoryBusyPercent = nil }, func(r *Report) { r.Devices[0].State = "inaccessible" }, func(r *Report) { r.State = "partial" }, func(r *Report) { r.Source = "probe" }, func(r *Report) { r.State = "no_devices" },
	} {
		r := exampleReport()
		mutate(&r)
		if _, err := encode(r); err == nil {
			t.Fatalf("accepted bad report %d", i)
		}
	}
	r := exampleReport()
	r.State = "partial"
	r.Devices[0].State = "partial"
	r.Devices[0].VRAM = nil
	b, err := encode(r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode(b)
	if err != nil || got.Devices[0].VRAM != nil || got.Devices[0].BusyPercent == nil || *got.Devices[0].BusyPercent != 0 {
		t.Fatal(got, err)
	}
	r = empty("partial", "nvml_system32")
	r.DeviceCount = MaxDevices + 10
	for i := range MaxDevices {
		r.Devices = append(r.Devices, Device{Index: uint32(i), State: "inaccessible"})
	}
	if _, err = encode(r); err != nil {
		t.Fatal(err)
	}
}
func TestSamplerCacheAndIsolation(t *testing.T) {
	n := 0
	s := &Sampler{read: func(context.Context) (Report, error) { n++; return exampleReport(), nil }}
	a := s.Sample(context.Background())
	a.Devices[0].VRAM.Used = 0
	*a.Devices[0].BusyPercent = 99
	b := s.Sample(context.Background())
	if n != 1 || b.Devices[0].VRAM.Used != 60 || *b.Devices[0].BusyPercent != 0 || a.ObservedAt != b.ObservedAt {
		t.Fatal(b, n)
	}
	s.cachedAt = time.Now().Add(-6 * time.Second)
	s.Sample(context.Background())
	if n != 2 {
		t.Fatal(n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := s.Sample(ctx); got.State != "cancelled" {
		t.Fatal(got)
	}
}
func TestSamplerSingleFlightAndUnconfirmedCleanup(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := &Sampler{read: func(context.Context) (Report, error) { close(started); <-release; return Report{}, errUnconfirmedExit }}
	done := make(chan Snapshot, 1)
	go func() { done <- s.Sample(context.Background()) }()
	<-started
	if r := s.Sample(context.Background()); r.State != "busy" {
		t.Fatal(r)
	}
	close(release)
	if r := <-done; r.State != "probe_exit_unconfirmed" {
		t.Fatal(r)
	}
	if r := s.Sample(context.Background()); r.State != "probe_exit_unconfirmed" {
		t.Fatal(r)
	}
}
func TestSamplerFailureCachedWithoutFakeData(t *testing.T) {
	n := 0
	s := &Sampler{read: func(context.Context) (Report, error) { n++; return Report{}, errors.New("private path") }}
	for range 3 {
		r := s.Sample(context.Background())
		if r.State != "probe_failed" || len(r.Devices) != 0 {
			t.Fatal(r)
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
}
func TestRealProbeChild(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r, err := probeWithExe(context.Background(), exe)
	if err != nil || r.validate() != nil {
		t.Fatal(r, err)
	}
	if runtime.GOOS != "windows" && r.State != "unsupported" {
		t.Fatal(r)
	}
}
func TestHungProbeCancellation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process fault injection")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	hung := filepath.Join(t.TempDir(), "hung-probe")
	if err = os.Symlink(exe, hung); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = probeWithExe(ctx, hung)
	if err == nil || errors.Is(err, errUnconfirmedExit) || time.Since(start) > 3*time.Second {
		t.Fatal(err, time.Since(start))
	}
}
func FuzzDecodeGPU(f *testing.F) {
	b, _ := encode(exampleReport())
	f.Add(b)
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := decode(b)
		if err == nil {
			p, e := encode(r)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = decode(p); e != nil {
				t.Fatal(e)
			}
		}
	})
}

func TestCancelledProbeDoesNotBypassCooldown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	s := &Sampler{read: func(context.Context) (Report, error) { n++; cancel(); return Report{}, context.Canceled }}
	if r := s.Sample(ctx); r.State != "cancelled" {
		t.Fatal(r)
	}
	if r := s.Sample(context.Background()); r.State != "probe_cancelled" || len(r.Devices) != 0 || n != 1 {
		t.Fatal(r, n)
	}
}

func TestFreshObservation(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		at   time.Time
		want bool
	}{{time.Time{}, false}, {now, true}, {now.Add(-sampleTTL), true}, {now.Add(-sampleTTL - time.Nanosecond), false}, {now.Add(time.Nanosecond), false}} {
		if Fresh(tt.at, now) != tt.want {
			t.Fatal(tt)
		}
	}
}
