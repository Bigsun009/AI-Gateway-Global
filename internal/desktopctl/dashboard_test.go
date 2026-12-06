package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"math"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashboardMeasurement(t *testing.T) {
	now := time.Now().UTC()
	cpu := 24.56
	v := dashboard(telemetry.Snapshot{ObservedAt: now, CPU: telemetry.CPU{Utilization: &cpu}, RAM: &telemetry.Memory{Total: 100, Available: 58}})
	if !v.CPUKnown || v.CPUPermille != 246 || v.RAMTotal != 100 || v.RAMAvailable != 58 {
		t.Fatal(v)
	}
	var e agp.Encoder
	putDashboard(&e, v)
	b, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := agp.Decode(b)
	if got := getDashboard(&d); got != v || d.End() != nil {
		t.Fatal(got, d.End())
	}
	for _, x := range []float64{math.NaN(), math.Inf(1), -1, 101} {
		v = dashboard(telemetry.Snapshot{CPU: telemetry.CPU{Utilization: &x}, RAM: &telemetry.Memory{Total: 1, Available: 2}})
		if v.CPUKnown || v.RAMTotal != 0 {
			t.Fatal(v)
		}
	}
	v = dashboard(telemetry.Snapshot{})
	if v.CPUKnown || v.RAMTotal != 0 {
		t.Fatal(v)
	}
	e = agp.Encoder{}
	putDashboard(&e, Dashboard{CPUKnown: true, CPUPermille: 1001})
	b, _ = e.Bytes()
	d = agp.Decode(b)
	getDashboard(&d)
	if d.End() == nil {
		t.Fatal("accepted invalid percent")
	}
}
func TestGPUViewMeasurement(t *testing.T) {
	now := time.Now().UTC()
	r := gpu.Snapshot{ObservedAt: now, Report: gpu.Report{State: "observed", DeviceCount: 2, Devices: []gpu.Device{{VRAM: &gpu.Memory{Total: 100, Used: 75}}, {VRAM: &gpu.Memory{Total: 200, Used: 25}}}}}
	v := gpuView(r)
	if v.Total != 300 || v.Used != 100 {
		t.Fatal(v)
	}
	var e agp.Encoder
	putGPUView(&e, v)
	b, _ := e.Bytes()
	d := agp.Decode(b)
	if got := getGPUView(&d); got != v || d.End() != nil {
		t.Fatal(got, d.End())
	}
	r.Devices[1].VRAM = nil
	if v = gpuView(r); v.Total != 0 || v.Used != 0 {
		t.Fatal(v)
	}
	r.Devices[1].VRAM = &gpu.Memory{Total: math.MaxUint64, Used: 0}
	if v = gpuView(r); v.Total != 0 || v.Used != 0 {
		t.Fatal(v)
	}
	r.DeviceCount = 3
	if v = gpuView(r); v.Total != 0 {
		t.Fatal(v)
	}
}

func TestDashboardThroughPrivateSession(t *testing.T) {
	u, h := httptest.NewServer(models("model")), httptest.NewServer(models("agent"))
	defer u.Close()
	defer h.Close()
	o, _, _ := setup(t, u.URL, h.URL)
	c, _ := peer(t, o)
	st, err := c.Status()
	if err != nil || st.Running || st.Dashboard.ObservedAt.IsZero() {
		t.Fatal(st, err)
	}
	// Passive GPU observation is independent of the model API lifecycle.
	g, err := c.GPUView()
	if err != nil || g.ObservedAt.IsZero() {
		t.Fatal(g, err)
	}
	// The read-only command must not kill the authenticated connection.
	next, err := c.Status()
	if err != nil || next.Running || next.Serial <= st.Serial || next.Dashboard.ObservedAt.IsZero() {
		t.Fatal(next, err)
	}
}

func TestExtendedTelemetryWire(t *testing.T) {
	x := uint64(0)
	y := uint64(100)
	cpu := 1.5
	v := dashboard(telemetry.Snapshot{ProcessRSS: &x, Process: telemetry.ProcessMetrics{PrivateCommit: &y, Handles: &x, CPUPercent: &cpu}, Commit: &telemetry.Commit{Limit: 1000, Used: 200, Peak: 400}})
	if v.MetricsMask != MetricRSS|MetricPrivateCommit|MetricHandles|MetricProcessCPU|MetricSystemCommit || v.ProcessCPUPermille != 15 {
		t.Fatal(v)
	}
	var e agp.Encoder
	putDashboard(&e, v)
	b, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := agp.Decode(b)
	if getDashboard(&d) != v || d.End() != nil {
		t.Fatal("roundtrip")
	}
	for i := range b {
		d = agp.Decode(b[:i])
		getDashboard(&d)
		if d.End() == nil {
			t.Fatal("truncated dashboard", i)
		}
	}
	v.MetricsMask = 0
	e = agp.Encoder{}
	putDashboard(&e, v)
	b, _ = e.Bytes()
	d = agp.Decode(b)
	getDashboard(&d)
	if d.End() == nil {
		t.Fatal("unknown metric data")
	}
}
func TestGPUIndividualPartialWire(t *testing.T) {
	zero, busy := uint32(0), uint32(71)
	v := gpuView(gpu.Snapshot{Report: gpu.Report{State: "partial", DeviceCount: 2, Devices: []gpu.Device{{Index: 0, Name: "A", BusyPercent: &zero, MemoryBusyPercent: &busy, VRAM: &gpu.Memory{Total: 100, Used: 20, Free: 70}}, {Index: 1, Name: "B"}}}})
	if v.Count != 2 || v.Total != 0 || !v.Devices[0].BusyKnown || v.Devices[0].Busy != 0 || v.Devices[0].Free != 70 || v.Devices[1].BusyKnown {
		t.Fatal(v)
	}
	var e agp.Encoder
	putGPUView(&e, v)
	b, _ := e.Bytes()
	d := agp.Decode(b)
	if getGPUView(&d) != v || d.End() != nil {
		t.Fatal("roundtrip")
	}
	for i := range b {
		d = agp.Decode(b[:i])
		getGPUView(&d)
		if d.End() == nil {
			t.Fatal("truncated GPU", i)
		}
	}
}
