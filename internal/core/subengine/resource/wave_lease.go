package resource

import (
	"sort"
	"time"
)

// MaxPlacementObservationAge bounds the lifetime of a memory observation used
// for a logical reservation. A new measurement is still needed before loading.
const MaxPlacementObservationAge = 5 * time.Second

type DeviceReservation struct {
	Index uint32 `json:"index"`
	Bytes uint64 `json:"bytes"`
}

func freshPlacement(t, now time.Time) bool {
	return !t.IsZero() && !t.After(now) && now.Sub(t) <= MaxPlacementObservationAge
}

func validPool(p MemoryPool) bool {
	return p.Known && p == Pool(&MemoryObservation{Total: p.Total, Free: p.Free}, p.Reserve)
}

// ReserveWave reserves one wave atomically in the existing Manager. It does
// not establish model qualification or OS quotas; only a future Core caller
// with qualified profiles and explicit static limits may use it for execution.
// The observation is already net of resident allocations: subtracting all
// outstanding leases again is intentionally conservative until ownership and
// physical consumption can be reconciled. Unknown aggregate limits remain
// fail-closed. The caller must never pass a hypothetical CPU reference.
func (m *Manager) ReserveWave(id string, deadline, now time.Time, budget PlacementBudget, wave Wave) error {
	if id == "" || len(id) > 64 || len(wave.Models) == 0 || len(wave.Models) > MaxPlacementModels || len(wave.VRAM) > MaxPlacementDevices || len(budget.GPUs) > MaxPlacementDevices {
		return ErrInvalid
	}
	if !deadline.IsZero() && !now.Before(deadline) {
		return ErrExpired
	}
	if !freshPlacement(budget.ObservedAt, now) || !validPool(budget.RAM) {
		return ErrCapacity
	}
	// Never trust aggregate totals supplied with a wave. Derive and verify them.
	var demand Budget
	demand[Model] = 1
	byDevice := map[int]uint64{}
	seen := map[string]bool{}
	for _, p := range wave.Models {
		if p.ModelID == "" || len(p.ModelID) > 128 || seen[p.ModelID] || p.ID == "" || len(p.ID) > 128 || p.GPUIndex < -1 || (p.GPUIndex == -1) != (p.VRAM == 0) || (p.RAM == 0 && p.VRAM == 0) {
			return ErrInvalid
		}
		seen[p.ModelID] = true
		if p.RAM > ^uint64(0)-demand[RAMBytes] || p.VRAM > ^uint64(0)-demand[VRAMBytes] {
			return ErrInvalid
		}
		demand[RAMBytes] += p.RAM
		demand[VRAMBytes] += p.VRAM
		if p.GPUIndex >= 0 {
			if uint64(p.GPUIndex) > uint64(^uint32(0)) {
				return ErrInvalid
			}
			byDevice[p.GPUIndex] += p.VRAM // bounded by aggregate above
		}
	}
	if demand[RAMBytes] != wave.RAM || len(byDevice) != len(wave.VRAM) {
		return ErrInvalid
	}
	for i, n := range byDevice {
		if wave.VRAM[i] != n {
			return ErrInvalid
		}
	}
	pools := map[int]MemoryPool{}
	for _, g := range budget.GPUs {
		if _, ok := pools[int(g.Index)]; ok {
			return ErrInvalid
		}
		pools[int(g.Index)] = g.Memory
	}
	if len(byDevice) > 0 && (!freshPlacement(budget.GPUObservedAt, now) || (budget.GPUState != "observed" && budget.GPUState != "partial")) {
		return ErrCapacity
	}
	devices := make([]DeviceReservation, 0, len(byDevice))
	for i, n := range byDevice {
		p, ok := pools[i]
		if !ok || !validPool(p) {
			return ErrCapacity
		}
		devices = append(devices, DeviceReservation{Index: uint32(i), Bytes: n})
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Index < devices[j].Index })
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used[RAMBytes] > budget.RAM.Available || demand[RAMBytes] > budget.RAM.Available-m.used[RAMBytes] {
		return ErrCapacity
	}
	for _, d := range devices {
		free := pools[int(d.Index)].Available
		for _, e := range m.entries {
			if e.id == "" {
				continue
			}
			if e.demand[VRAMBytes] > 0 && len(e.devices) == 0 {
				return ErrCapacity
			}
			for _, ed := range e.devices {
				if ed.Index == d.Index {
					if ed.Bytes > free {
						return ErrCapacity
					}
					free -= ed.Bytes
				}
			}
		}
		if d.Bytes > free {
			return ErrCapacity
		}
	}
	oldest := budget.ObservedAt
	if len(devices) > 0 && budget.GPUObservedAt.Before(oldest) {
		oldest = budget.GPUObservedAt
	}
	return m.reserveLocked(id, deadline, demand, devices, now, oldest.Add(MaxPlacementObservationAge))
}
