package core

import (
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"testing"
	"time"
)

func TestModelPlanNoLoadAdmission(t *testing.T) {
	c := modelregistry.Snapshot{Models: []modelregistry.Entry{{ID: "main", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 100}}, {ID: "embed", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 20}}, {ID: "rerank", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 30}}}}
	p, e := PlanModels(c, []string{"main", "embed", "rerank"}, 200, 60)
	if e != nil || p.Count != 3 || p.StoredBytes != 150 || p.RAMReference != "stored_bytes_exceed_ram" || p.Qualification != "not_tested" {
		t.Fatal(p, e)
	}
	p, e = PlanModels(c, []string{"main", "embed", "rerank"}, 200, 40)
	if e != nil || p.RAMReference != "stored_bytes_within_ram" || p.Qualification != "not_tested" {
		t.Fatal(p, e)
	}
	if _, e = PlanModels(c, []string{"main", "main"}, 200, 0); e == nil {
		t.Fatal("duplicate accepted")
	}
	c.Models[0].ParserRevision = "old"
	if _, e = PlanModels(c, []string{"main"}, 200, 0); e == nil {
		t.Fatal("old parser accepted")
	}
}

func TestPlanObservedNoRuntimeAdmission(t *testing.T) {
	s := modelregistry.Summary{Kind: modelinspect.InspectionFile, RuntimeCandidate: "llama.cpp", Composition: modelinspect.Composition{Roles: "model", Components: 1}, MemoryProfile: modelinspect.MemoryProfile{ContextLimit: 8192, KVBytesPerTokenF16: 1}}
	c := modelregistry.Snapshot{Models: []modelregistry.Entry{{ID: "main", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 100}, Summary: s}, {ID: "second", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 100}, Summary: s}}}
	ram := &telemetry.Memory{Total: 1000, Available: 700}
	g := gpu.Snapshot{ObservedAt: time.Now(), Report: gpu.Report{State: "partial", DeviceCount: 2, Devices: []gpu.Device{{Index: 0, VRAM: &gpu.Memory{Total: 100, Used: 40, Free: 50}}, {Index: 1}}}}
	p, e := PlanModelsObserved(c, []string{"main", "second"}, ram, g, 100, 150)
	if e != nil || p.Budget.RAM.Available != 480 || len(p.Budget.GPUs) != 2 || p.Budget.GPUs[0].Memory.Available != 38 || p.Budget.GPUs[1].Memory.Known || p.Residency.State != "profiles_missing" || len(p.Residency.Waves) != 0 || p.CPUReference.State != "fits_in_waves" || len(p.CPUReference.Waves) != 2 || p.Qualification != "not_tested" {
		t.Fatal(p, e)
	}
	stale := g
	stale.ObservedAt = time.Now().Add(-time.Minute)
	q, e := PlanModelsObserved(c, []string{"main"}, ram, stale, 100, 150)
	if e != nil || q.Budget.GPUState != "stale" || len(q.Budget.GPUs) != 0 {
		t.Fatal(q, e)
	}
	c.Models[1].Summary.Composition.Embedding = true
	p, e = PlanModelsObserved(c, []string{"main", "second"}, ram, g, 100, 150)
	if e != nil || p.CPUReference.State != "profiles_missing" || len(p.CPUReference.Waves) != 0 {
		t.Fatal(p, e)
	}
}
