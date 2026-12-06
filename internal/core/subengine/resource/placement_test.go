package resource

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestPoolUnknownReserveOverflow(t *testing.T) {
	if Pool(nil, 5).Known || Pool(&MemoryObservation{10, 11}, 0).Known {
		t.Fatal("unknown accepted")
	}
	p := Pool(&MemoryObservation{100, 80}, 10)
	if !p.Known || p.Available != 58 || p.Headroom != 12 {
		t.Fatal(p)
	}
	p = Pool(&MemoryObservation{100, 10}, math.MaxUint64)
	if p.Available != 0 {
		t.Fatal(p)
	}
	p = Pool(&MemoryObservation{math.MaxUint64, math.MaxUint64}, 0)
	if p.Headroom != 2213609288845146194 || p.Available+p.Headroom != math.MaxUint64 {
		t.Fatal(p)
	}
}
func TestWavesAndIndependentGPU(t *testing.T) {
	b := PlacementBudget{RAM: MemoryPool{Known: true, Available: 20}, GPUs: []DevicePool{{Index: 0, Memory: MemoryPool{Known: true, Available: 8}}, {Index: 1, Memory: MemoryPool{Known: true, Available: 8}}}}
	r := []PlacementRequest{{"main", []Footprint{{"split", 10, 7, 0}}}, {"embed", []Footprint{{"gpu", 2, 3, 0}, {"cpu", 4, 0, -1}}}, {"rerank", []Footprint{{"gpu", 2, 6, 1}}}}
	p, e := BuildWaves(b, r)
	if e != nil || p.State != "fits_together" || p.Waves[0].Models[1].ID != "cpu" || p.Waves[0].RAM != 16 {
		t.Fatal(p, e)
	}
	again, _ := BuildWaves(b, r)
	if !reflect.DeepEqual(p, again) {
		t.Fatal("not deterministic")
	}
	r[1].Options = r[1].Options[:1]
	p, e = BuildWaves(b, r)
	if e != nil || p.State != "fits_in_waves" || len(p.Waves) != 2 {
		t.Fatal(p, e)
	}
	r[0].Options[0].VRAM = 9
	p, e = BuildWaves(b, r)
	if e != nil || p.State != "no_fitting_profile" || len(p.Waves) != 0 {
		t.Fatal(p, e)
	}
	r[0].Options = nil
	p, e = BuildWaves(b, r)
	if e != nil || p.State != "profiles_missing" || len(p.Waves) != 0 {
		t.Fatal(p, e)
	}
}
func TestPlacementRejectsInvalidAndUnknown(t *testing.T) {
	b := PlacementBudget{RAM: MemoryPool{Known: true, Available: 10}}
	r := []PlacementRequest{{"m", []Footprint{{"gpu", 1, 1, 0}}}}
	p, e := BuildWaves(b, r)
	if e != nil || p.State != "no_fitting_profile" {
		t.Fatal(p, e)
	}
	r[0].Options[0].GPUIndex = -1
	if _, e = BuildWaves(b, r); e == nil {
		t.Fatal("invalid accepted")
	}
	r[0].Options[0].VRAM = 0
	if _, e = BuildWaves(b, append(r, r[0])); e == nil {
		t.Fatal("duplicate accepted")
	}
	b.RAM.Known = false
	p, e = BuildWaves(b, r)
	if e != nil || p.State != "ram_unknown" {
		t.Fatal(p, e)
	}
}

func TestReconsiderEarlierProfileBeforeNewWave(t *testing.T) {
	b := PlacementBudget{RAM: MemoryPool{Known: true, Available: 20}, GPUs: []DevicePool{{Index: 0, Memory: MemoryPool{Known: true, Available: 8}}}}
	r := []PlacementRequest{{"main", []Footprint{{"gpu", 4, 7, 0}, {"cpu", 12, 0, -1}}}, {"embed", []Footprint{{"gpu", 2, 4, 0}}}}
	p, e := BuildWaves(b, r)
	if e != nil || p.State != "fits_together" || p.Waves[0].Models[0].ID != "cpu" || p.SearchSteps == 0 || p.SearchLimited {
		t.Fatal(p, e)
	}
	again, e := BuildWaves(b, r)
	if e != nil || !reflect.DeepEqual(p, again) {
		t.Fatal(again, e)
	}
}

func TestAlternativeSearchBoundedFallback(t *testing.T) {
	b := PlacementBudget{RAM: MemoryPool{Known: true, Available: 16}}
	r := make([]PlacementRequest, 0, 17)
	for i := 0; i < 16; i++ {
		r = append(r, PlacementRequest{fmt.Sprint(i), []Footprint{{"a", 1, 0, -1}, {"b", 1, 0, -1}}})
	}
	r = append(r, PlacementRequest{"last", []Footprint{{"only", 1, 0, -1}}})
	p, e := BuildWaves(b, r)
	if e != nil || !p.SearchLimited || p.SearchSteps != MaxPlacementSearchSteps || len(p.Waves) != 2 || len(p.Waves[0].Models) != 16 || len(p.Waves[1].Models) != 1 {
		t.Fatal(p, e)
	}
}
