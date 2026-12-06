package core

import (
	"aigateway/internal/core/subengine/resource"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/modelregistry"
	"fmt"
	"strings"
	"time"
)

// ModelPlan is a storage-size reference for an explicitly selected set, not a
// load admission decision. GPU/CPU placement, KV cache, runtime buffers and
// alternative package variants require actual runtime qualification.
type ModelPlan struct {
	Budget          *resource.PlacementBudget `json:"placement_budget,omitempty"`
	Residency       *resource.PlacementPlan   `json:"residency_plan,omitempty"`
	CPUReference    *resource.PlacementPlan   `json:"cpu_reference,omitempty"`
	ContextTokens   uint64                    `json:"context_tokens"`
	KVBytesKnown    uint64                    `json:"kv_bytes_known"`
	KVUnknownModels int                       `json:"kv_unknown_models"`
	RoleCounts      RoleCounts                `json:"role_counts"`
	Count           int                       `json:"count"`
	StoredBytes     uint64                    `json:"stored_bytes"`
	RAMAvailable    uint64                    `json:"ram_available"`
	RAMReserve      uint64                    `json:"ram_reserve"`
	RAMReference    string                    `json:"ram_reference"`
	Qualification   string                    `json:"qualification"`
}

type RoleCounts struct{ Main, Embedding, Reranker, Other int }

func PlanModels(catalog modelregistry.Snapshot, ids []string, ramAvailable, reserve uint64) (ModelPlan, error) {
	return PlanModelsContext(catalog, ids, ramAvailable, reserve, 4096)
}

func PlanModelsContext(catalog modelregistry.Snapshot, ids []string, ramAvailable, reserve, contextTokens uint64) (ModelPlan, error) {
	r := ModelPlan{ContextTokens: contextTokens, RAMAvailable: ramAvailable, RAMReserve: reserve, Qualification: "not_tested", RAMReference: "unknown"}
	if contextTokens == 0 || contextTokens > 1048576 {
		return r, fmt.Errorf("контекст: 1–1048576 токенов")
	}
	if len(ids) == 0 || len(ids) > modelregistry.MaxModels {
		return r, fmt.Errorf("выберите модели")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return r, fmt.Errorf("повтор модели")
		}
		seen[id] = true
		found := false
		for _, v := range catalog.Models {
			if v.ID == id {
				found = true
				if v.Fingerprint.Size <= 0 || v.ParserRevision != modelregistry.ParserRevision {
					return r, fmt.Errorf("требуется повторная идентификация")
				}
				size := uint64(v.Fingerprint.Size)
				if ^uint64(0)-r.StoredBytes < size {
					return r, fmt.Errorf("переполнение размера")
				}
				r.StoredBytes += size
				r.Count++
				c := v.Summary.Composition
				switch {
				case c.Embedding:
					r.RoleCounts.Embedding++
				case c.Reranker:
					r.RoleCounts.Reranker++
				case v.Summary.RuntimeCandidate == "llama.cpp" && (containsMain(c.Roles)):
					r.RoleCounts.Main++
				default:
					r.RoleCounts.Other++
				}
				p := v.Summary.MemoryProfile
				if p.KVBytesPerTokenF16 == 0 || p.ContextLimit == 0 || contextTokens > p.ContextLimit || c.Embedding || c.Reranker || c.Draft || c.IntegratedMTP {
					r.KVUnknownModels++
				} else {
					if p.KVBytesPerTokenF16 > ^uint64(0)/contextTokens {
						return r, fmt.Errorf("переполнение KV")
					}
					n := p.KVBytesPerTokenF16 * contextTokens
					if n > ^uint64(0)-r.KVBytesKnown {
						return r, fmt.Errorf("переполнение KV")
					}
					r.KVBytesKnown += n
				}
				break
			}
		}
		if !found {
			return r, fmt.Errorf("модель не найдена")
		}
	}
	if ramAvailable > 0 {
		r.RAMReference = "stored_bytes_exceed_ram"
		if reserve <= ramAvailable && r.StoredBytes <= ramAvailable-reserve {
			r.RAMReference = "stored_bytes_within_ram"
		}
	}
	return r, nil
}

func containsMain(roles string) bool {
	for _, role := range strings.Split(roles, ", ") {
		if role == "main-model" || role == "model" {
			return true
		}
	}
	return false
}

// PlanModelsObserved extends the storage-only view with the current independent
// pools and an explicitly hypothetical CPU reference. Only runtime-qualified
// profiles may become real placement requests. No such profiles are available
// in this version, so Residency reports missing evidence and no runnable waves.
func PlanModelsObserved(catalog modelregistry.Snapshot, ids []string, ram *telemetry.Memory, observedGPU gpu.Snapshot, reserve, tokens uint64) (ModelPlan, error) {
	var avail uint64
	var m *resource.MemoryObservation
	if ram != nil && ram.Total > 0 && ram.Available <= ram.Total {
		avail = ram.Available
		m = &resource.MemoryObservation{Total: ram.Total, Free: ram.Available}
	}
	p, e := PlanModelsContext(catalog, ids, avail, reserve, tokens)
	if e != nil {
		return p, e
	}
	now := time.Now().UTC()
	b := resource.PlacementBudget{ObservedAt: now, RAM: resource.Pool(m, reserve), GPUState: observedGPU.State, GPUObservedAt: observedGPU.ObservedAt, GPUs: []resource.DevicePool{}}
	freshGPU := gpu.Fresh(observedGPU.ObservedAt, now)
	if !freshGPU && (b.GPUState == "observed" || b.GPUState == "partial") {
		b.GPUState = "stale"
	}
	if freshGPU && (observedGPU.State == "observed" || observedGPU.State == "partial") && observedGPU.DeviceCount > 0 && observedGPU.DeviceCount <= gpu.MaxDevices && len(observedGPU.Devices) == int(observedGPU.DeviceCount) {
		for _, d := range observedGPU.Devices {
			var v *resource.MemoryObservation
			if d.VRAM != nil && d.VRAM.Total > 0 && d.VRAM.Used <= d.VRAM.Total && d.VRAM.Free <= d.VRAM.Total-d.VRAM.Used {
				v = &resource.MemoryObservation{Total: d.VRAM.Total, Free: d.VRAM.Free}
			}
			b.GPUs = append(b.GPUs, resource.DevicePool{Index: d.Index, Name: d.Name, Memory: resource.Pool(v, 0)})
		}
	}
	p.Budget = &b
	real := make([]resource.PlacementRequest, 0, len(ids))
	refs := make([]resource.PlacementRequest, 0, len(ids))
	for _, id := range ids {
		real = append(real, resource.PlacementRequest{ModelID: id})
		r := resource.PlacementRequest{ModelID: id}
		for _, v := range catalog.Models {
			if v.ID == id {
				c, mp := v.Summary.Composition, v.Summary.MemoryProfile
				// A narrow plain-text standalone GGUF reference only. Unknown buffers,
				// projector/draft/alternative payloads and special contexts are excluded.
				if v.Summary.Kind == "file" && v.Summary.RuntimeCandidate == "llama.cpp" && c.Components == 1 && containsMain(c.Roles) && !c.Embedding && !c.Reranker && !c.Projector && !c.Vision && !c.Audio && !c.Draft && !c.ExternalMTP && !c.IntegratedMTP && c.Speculative == "" && mp.KVBytesPerTokenF16 > 0 && mp.ContextLimit >= tokens && mp.KVBytesPerTokenF16 <= ^uint64(0)/tokens {
					kv := mp.KVBytesPerTokenF16 * tokens
					size := uint64(v.Fingerprint.Size)
					if kv <= ^uint64(0)-size {
						r.Options = []resource.Footprint{{ID: "file_plus_kv_f16_cpu_reference", RAM: size + kv, GPUIndex: -1}}
					}
				}
				break
			}
		}
		refs = append(refs, r)
	}
	actual, e := resource.BuildWaves(b, real)
	if e != nil {
		return p, e
	}
	p.Residency = &actual
	ref, e := resource.BuildWaves(b, refs)
	if e != nil {
		return p, e
	}
	p.CPUReference = &ref
	return p, nil
}
