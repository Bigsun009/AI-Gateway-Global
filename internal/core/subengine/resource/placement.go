package resource

import (
	"fmt"
	"time"
)

// Model placement: adapted from OmniLoom 2.0.1 ПАМ-03/04/07-09,
// БЛН-03/05/07/08 and АСМ-02. A plan is not a reservation or permission
// to execute. The only caller allowed to consume a real plan is Core.
const MaxPlacementModels = 128
const MaxPlacementOptions = 32
const MaxPlacementDevices = 16

type MemoryObservation struct {
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}
type MemoryPool struct {
	Known     bool   `json:"known"`
	Total     uint64 `json:"total"`
	Free      uint64 `json:"free"`
	Reserve   uint64 `json:"reserve"`
	Headroom  uint64 `json:"headroom"`
	Available uint64 `json:"available"`
}

// 12% physical headroom, rounded up without overflow. Free is already net
// of resident processes; subtract only future reserve and headroom.
func Pool(o *MemoryObservation, reserve uint64) MemoryPool {
	p := MemoryPool{Reserve: reserve}
	if o == nil || o.Total == 0 || o.Free > o.Total {
		return p
	}
	p.Known = true
	p.Total = o.Total
	p.Free = o.Free
	p.Headroom = (o.Total/100)*12 + ((o.Total%100)*12+99)/100
	if reserve <= p.Free && p.Headroom <= p.Free-reserve {
		p.Available = p.Free - reserve - p.Headroom
	}
	return p
}

type DevicePool struct {
	Index  uint32     `json:"index"`
	Name   string     `json:"name"`
	Memory MemoryPool `json:"memory"`
}
type PlacementBudget struct {
	ObservedAt    time.Time    `json:"observed_at"`
	GPUObservedAt time.Time    `json:"gpu_observed_at,omitzero"`
	RAM           MemoryPool   `json:"ram"`
	GPUState      string       `json:"gpu_state"`
	GPUs          []DevicePool `json:"gpus"`
}

// Footprint includes peak incremental RAM/VRAM, not file size. Options are
// ordered by the caller's preference (quality, then measured latency).
// CPU-only uses GPUIndex=-1 and zero VRAM. A multi-GPU split is not inferred.
type Footprint struct {
	ID       string `json:"id"`
	RAM      uint64 `json:"ram"`
	VRAM     uint64 `json:"vram"`
	GPUIndex int    `json:"gpu_index"`
}
type PlacementRequest struct {
	ModelID string      `json:"model_id"`
	Options []Footprint `json:"options"`
}
type Placement struct {
	ModelID string `json:"model_id"`
	Footprint
}
type Wave struct {
	Models []Placement    `json:"models"`
	RAM    uint64         `json:"ram"`
	VRAM   map[int]uint64 `json:"vram"`
}
type PlacementPlan struct {
	State   string   `json:"state"`
	Blocked []string `json:"blocked"`
	Waves   []Wave   `json:"waves"`
}

// BuildWaves is a bounded deterministic greedy planner, preserving input
// order. It never silently drops a required model. Waves assume previous
// allocations have been confirmed released; no active model is evicted here.
// A caller must separately verify fresh measurements and acquire leases.
func BuildWaves(b PlacementBudget, requests []PlacementRequest) (PlacementPlan, error) {
	p := PlacementPlan{State: "not_planned", Blocked: []string{}, Waves: []Wave{}}
	if len(requests) == 0 || len(requests) > MaxPlacementModels || len(b.GPUs) > MaxPlacementDevices {
		return p, fmt.Errorf("invalid placement bounds")
	}
	devices := map[int]MemoryPool{}
	for _, g := range b.GPUs {
		if _, ok := devices[int(g.Index)]; ok {
			return p, fmt.Errorf("duplicate GPU")
		}
		devices[int(g.Index)] = g.Memory
	}
	seen := map[string]bool{}
	for _, r := range requests {
		if r.ModelID == "" || len(r.ModelID) > 128 || seen[r.ModelID] || len(r.Options) > MaxPlacementOptions {
			return p, fmt.Errorf("invalid model placement request")
		}
		seen[r.ModelID] = true
		options := map[string]bool{}
		for _, o := range r.Options {
			if o.ID == "" || len(o.ID) > 128 || options[o.ID] || o.GPUIndex < -1 || (o.GPUIndex == -1) != (o.VRAM == 0) || (o.RAM == 0 && o.VRAM == 0) {
				return p, fmt.Errorf("invalid footprint")
			}
			options[o.ID] = true
		}
		if len(r.Options) == 0 {
			p.Blocked = append(p.Blocked, r.ModelID)
		}
	}
	if len(p.Blocked) > 0 {
		p.State = "profiles_missing"
		return p, nil
	}
	if !b.RAM.Known {
		p.State = "ram_unknown"
		return p, nil
	}
	newWave := func() Wave { return Wave{Models: []Placement{}, VRAM: map[int]uint64{}} }
	fits := func(w Wave, o Footprint) bool {
		if w.RAM > b.RAM.Available || o.RAM > b.RAM.Available-w.RAM {
			return false
		}
		if o.GPUIndex < 0 {
			return true
		}
		g, ok := devices[o.GPUIndex]
		used := w.VRAM[o.GPUIndex]
		return ok && g.Known && used <= g.Available && o.VRAM <= g.Available-used
	}
	pick := func(w *Wave, r PlacementRequest) bool {
		for _, o := range r.Options {
			if fits(*w, o) {
				w.RAM += o.RAM
				if o.GPUIndex >= 0 {
					w.VRAM[o.GPUIndex] += o.VRAM
				}
				w.Models = append(w.Models, Placement{r.ModelID, o})
				return true
			}
		}
		return false
	}
	w := newWave()
	for _, r := range requests {
		if pick(&w, r) {
			continue
		}
		if len(w.Models) > 0 {
			p.Waves = append(p.Waves, w)
			w = newWave()
		}
		if !pick(&w, r) {
			p.State = "no_fitting_profile"
			p.Blocked = append(p.Blocked, r.ModelID)
			p.Waves = []Wave{}
			return p, nil
		}
	}
	if len(w.Models) > 0 {
		p.Waves = append(p.Waves, w)
	}
	p.State = "fits_in_waves"
	if len(p.Waves) == 1 {
		p.State = "fits_together"
	}
	return p, nil
}
