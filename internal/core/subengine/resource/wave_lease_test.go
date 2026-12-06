package resource

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waveLimits() Limits {
	var l Limits
	l[Model] = Limit{true, 64}
	l[RAMBytes] = Limit{true, 1000}
	l[VRAMBytes] = Limit{true, 1000}
	return l
}
func waveBudget(now time.Time) PlacementBudget {
	return PlacementBudget{ObservedAt: now, GPUObservedAt: now, GPUState: "observed", RAM: Pool(&MemoryObservation{100, 100}, 0), GPUs: []DevicePool{{Index: 0, Memory: Pool(&MemoryObservation{100, 100}, 0)}, {Index: 1, Memory: Pool(&MemoryObservation{100, 100}, 0)}}}
}
func waveAt(gpu int, ram, vram uint64) Wave {
	w := Wave{Models: []Placement{{ModelID: "main", Footprint: Footprint{ID: "p", RAM: ram, VRAM: vram, GPUIndex: gpu}}}, RAM: ram, VRAM: map[int]uint64{}}
	if gpu >= 0 {
		w.VRAM[gpu] = vram
	}
	return w
}
func TestWaveLeaseIndependentDevicesAndQuarantine(t *testing.T) {
	now := time.Now()
	b := waveBudget(now)
	m := New(waveLimits())
	if e := m.ReserveWave("a", now.Add(time.Second), now, b, waveAt(0, 20, 60)); e != nil {
		t.Fatal(e)
	}
	if e := m.ReserveWave("b", time.Time{}, now, b, waveAt(1, 20, 60)); e != nil {
		t.Fatal(e)
	}
	if e := m.ReserveWave("c", time.Time{}, now, b, waveAt(0, 1, 29)); !errors.Is(e, ErrCapacity) {
		t.Fatal(e)
	}
	if e := m.ReserveWave("d", time.Time{}, now, b, waveAt(-1, 49, 0)); !errors.Is(e, ErrCapacity) {
		t.Fatal(e)
	}
	var raw Budget
	raw[VRAMBytes] = 1
	if !errors.Is(m.Reserve("generic", time.Time{}, now, raw), ErrCapacity) {
		t.Fatal("unassigned VRAM accepted")
	}
	raw = Budget{}
	raw[RAMBytes] = 1
	if !errors.Is(m.Reserve("generic-ram", time.Time{}, now, raw), ErrCapacity) {
		t.Fatal("generic RAM bypassed wave budget")
	}
	s := m.Snapshot(now)
	if len(s.Leases) != 2 || s.Dimensions[VRAMBytes].Reserved != 120 || s.Leases[1].GPUVRAM[0].Index != 1 {
		t.Fatal(s)
	}
	s.Leases[0].GPUVRAM[0].Bytes = 0
	if m.Snapshot(now).Leases[0].GPUVRAM[0].Bytes != 60 {
		t.Fatal("snapshot alias")
	}
	if !m.Dispatch("a", now) || !m.Settle("a", true) || m.Settle("a", false) || m.AcknowledgeQuarantine() {
		t.Fatal("quarantine")
	}
	if !m.Settle("b", false) || !m.AcknowledgeQuarantine() {
		t.Fatal("recovery")
	}
	if e := m.ReserveWave("c", time.Time{}, now, b, waveAt(0, 1, 88)); e != nil {
		t.Fatal(e)
	}
}
func TestWaveLeaseFailsClosed(t *testing.T) {
	now := time.Now()
	b := waveBudget(now)
	w := waveAt(0, 10, 10)
	if !errors.Is(New(LegacyLimits()).ReserveWave("a", time.Time{}, now, b, w), ErrCapacity) {
		t.Fatal("unknown static limits")
	}
	m := New(waveLimits())
	old := b
	old.GPUObservedAt = now.Add(-6 * time.Second)
	if !errors.Is(m.ReserveWave("a", time.Time{}, now, old, w), ErrCapacity) {
		t.Fatal("stale GPU")
	}
	old = b
	old.ObservedAt = now.Add(time.Second)
	if !errors.Is(m.ReserveWave("a", time.Time{}, now, old, w), ErrCapacity) {
		t.Fatal("future host")
	}
	forged := b
	forged.RAM.Available++
	if !errors.Is(m.ReserveWave("a", time.Time{}, now, forged, w), ErrCapacity) {
		t.Fatal("forged pool")
	}
	wrong := waveAt(0, 10, 10)
	wrong.VRAM[0] = 9
	if !errors.Is(m.ReserveWave("a", time.Time{}, now, b, wrong), ErrInvalid) {
		t.Fatal("bad total")
	}
	var raw Budget
	raw[VRAMBytes] = 1
	if e := m.Reserve("generic", time.Time{}, now, raw); e != nil {
		t.Fatal(e)
	}
	if !errors.Is(m.ReserveWave("a", time.Time{}, now, b, w), ErrCapacity) {
		t.Fatal("unassigned VRAM already reserved")
	}
	if len(m.Snapshot(now).Leases) != 1 {
		t.Fatal("failed attempt mutated ledger")
	}
}
func TestWaveLeaseConcurrentNoOverbooking(t *testing.T) {
	now := time.Now()
	b := waveBudget(now)
	m := New(waveLimits())
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if m.ReserveWave(fmt.Sprint(i), time.Time{}, now, b, waveAt(0, 1, 10)) == nil {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 8 || m.Snapshot(now).Dimensions[VRAMBytes].Reserved != 80 {
		t.Fatal(accepted.Load(), m.Snapshot(now))
	}
}

func TestWaveLeaseObservationExpiresBeforeDispatch(t *testing.T) {
	now := time.Now()
	b := waveBudget(now)
	b.GPUObservedAt = now.Add(-4 * time.Second)
	m := New(waveLimits())
	if e := m.ReserveWave("a", time.Time{}, now, b, waveAt(0, 5, 5)); e != nil {
		t.Fatal(e)
	}
	if !m.Snapshot(now).Leases[0].ObservationExpires.Equal(now.Add(time.Second)) {
		t.Fatal("wrong expiry")
	}
	if m.Dispatch("a", now.Add(-time.Millisecond)) || m.Dispatch("a", now.Add(2*time.Second)) {
		t.Fatal("stale dispatch")
	}
	if len(m.Snapshot(now.Add(2*time.Second)).Leases) != 1 || !m.Settle("a", false) {
		t.Fatal("stale observation reclaimed lease")
	}
	if e := m.ReserveWave("b", time.Time{}, now, b, waveAt(0, 5, 5)); e != nil || !m.Dispatch("b", now.Add(time.Second)) {
		t.Fatal(e)
	}
	if len(m.Snapshot(now.Add(time.Hour)).Leases) != 1 {
		t.Fatal("running lease expired")
	}
}
