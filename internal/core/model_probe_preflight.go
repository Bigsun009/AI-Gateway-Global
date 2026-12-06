package core

import (
	"aigateway/internal/core/subengine/resource"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/toolpolicy"
	"math"
	"path/filepath"
	"strings"
)

// ProbePreflight is a non-executable reference for a first CPU-only diagnostic.
// A positive result is not a measured footprint, a grant or an inference certificate.
// No process is started and no profile is registered by this calculation.
const ProbeContextTokens uint64 = 512

type ProbePreflight struct {
	Status              string              `json:"status"`
	ContextTokens       uint64              `json:"context_tokens"`
	FileBytes           uint64              `json:"file_bytes"`
	KVReferenceBytes    uint64              `json:"kv_reference_bytes"`
	ReferenceBytes      uint64              `json:"reference_bytes"`
	RAM                 resource.MemoryPool `json:"ram"`
	JobCommitLimitBytes uint64              `json:"job_commit_limit_bytes"`
}

// PlainTextCPUReference shares the conservative metadata contract with the
// placement planner. It deliberately omits working buffers and runtime costs.
func PlainTextCPUReference(m modelregistry.Entry, tokens uint64) (uint64, uint64, bool) {
	c, p := m.Summary.Composition, m.Summary.MemoryProfile
	if m.ParserRevision != modelregistry.ParserRevision || m.Fingerprint.Size <= 0 || tokens == 0 || tokens > 1048576 || m.Summary.Kind != modelinspect.InspectionFile || m.Summary.RuntimeCandidate != "llama.cpp" || c.Components != 1 || !containsMain(c.Roles) || c.Embedding || c.Reranker || c.Projector || c.Vision || c.Audio || c.Draft || c.ExternalMTP || c.IntegratedMTP || c.Speculative != "" || p.KVBytesPerTokenF16 == 0 || p.ContextLimit < tokens || p.KVBytesPerTokenF16 > math.MaxUint64/tokens {
		return 0, 0, false
	}
	kv := p.KVBytesPerTokenF16 * tokens
	size := uint64(m.Fingerprint.Size)
	if kv > math.MaxUint64-size {
		return 0, 0, false
	}
	return size, kv, true
}

// Caller must freshly revalidate both file fingerprints before asking for
// preflight. Evidence records only a self-reported version; DLLs and CLI
// capabilities still need qualification. RAM and job commit are separate.
func AssessModelProbe(m modelregistry.Entry, r modelregistry.RuntimeEntry, mem *telemetry.Memory, reserve uint64, limits toolpolicy.Limits) ProbePreflight {
	p := ProbePreflight{Status: "unsupported_pair", ContextTokens: ProbeContextTokens}
	if mem != nil {
		p.RAM = resource.Pool(&resource.MemoryObservation{Total: mem.Total, Free: mem.Available}, reserve)
	} else {
		p.RAM = resource.Pool(nil, reserve)
	}
	if limits.Validate() != nil {
		p.Status = "invalid_limits"
		return p
	}
	p.JobCommitLimitBytes = uint64(limits.MemoryMiB) << 20
	if r.Platform != "windows/amd64" || r.Family != "llama.cpp" || m.Summary.RuntimeCandidate != r.Family || !strings.EqualFold(filepath.Base(r.Path), "llama-cli.exe") || !strings.EqualFold(filepath.Ext(m.Path), ".gguf") {
		return p
	}
	file, kv, ok := PlainTextCPUReference(m, ProbeContextTokens)
	if !ok {
		p.Status = "unsupported_metadata"
		return p
	}
	p.FileBytes, p.KVReferenceBytes, p.ReferenceBytes = file, kv, file+kv
	v := r.VersionProbe
	if v.Revision != modelregistry.VersionProbeRevision || v.Binary != r.Fingerprint || v.Status != "version_reported" || v.ReportedVersion == "" || v.ObservedAt.IsZero() || v.ObservedAt.Before(r.ObservedAt) || v.ExitCode != 0 || v.OutputTruncated {
		p.Status = "version_probe_required"
		return p
	}
	if !p.RAM.Known {
		p.Status = "ram_unknown"
		return p
	}
	// A reference exceeding the diagnostic budget is excluded from this narrow
	// trial design, not classified as impossible for mmap or another runtime.
	if p.ReferenceBytes > p.JobCommitLimitBytes {
		p.Status = "reference_exceeds_job_budget"
		return p
	}
	if p.JobCommitLimitBytes > p.RAM.Available {
		p.Status = "insufficient_ram_for_job_budget"
		return p
	}
	p.Status = "reference_fits_unqualified"
	return p
}
