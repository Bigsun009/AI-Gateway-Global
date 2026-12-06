package core

import (
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/toolpolicy"
	"math"
	"testing"
	"time"
)

func TestProbePreflight(t *testing.T) {
	now := time.Now().UTC()
	m := modelregistry.Entry{Path: "model.gguf", ParserRevision: modelregistry.ParserRevision, Fingerprint: modelinspect.Fingerprint{Size: 100 << 20}, Summary: modelregistry.Summary{Kind: modelinspect.InspectionFile, RuntimeCandidate: "llama.cpp", Composition: modelinspect.Composition{Roles: "model", Components: 1}, MemoryProfile: modelinspect.MemoryProfile{ContextLimit: 4096, KVBytesPerTokenF16: 1024}}}
	r := modelregistry.RuntimeEntry{Path: "llama-cli.exe", Family: "llama.cpp", Platform: "windows/amd64", Fingerprint: modelinspect.Fingerprint{Size: 100, SHA256: "test"}, ObservedAt: now}
	r.VersionProbe = modelregistry.VersionEvidence{Revision: modelregistry.VersionProbeRevision, ObservedAt: now, Binary: r.Fingerprint, Status: "version_reported", ReportedVersion: "1234"}
	mem := &telemetry.Memory{Total: 8 << 30, Available: 6 << 30}
	limits := toolpolicy.Default()
	run := func(want string) {
		t.Helper()
		p := AssessModelProbe(m, r, mem, 1<<30, limits)
		if p.Status != want {
			t.Fatalf("want %s, got %+v", want, p)
		}
	}
	run("reference_fits_unqualified")
	original := r.VersionProbe
	r.VersionProbe.Binary.Size++
	run("version_probe_required")
	r.VersionProbe = original
	r.VersionProbe.ObservedAt = now.Add(-time.Second)
	run("version_probe_required")
	r.VersionProbe = original
	r.Path = "llama-server.exe"
	run("unsupported_pair")
	r.Path = "llama-cli.exe"
	m.Summary.Composition.IntegratedMTP = true
	run("unsupported_metadata")
	m.Summary.Composition.IntegratedMTP = false
	m.Summary.MemoryProfile.KVBytesPerTokenF16 = math.MaxUint64
	run("unsupported_metadata")
	m.Summary.MemoryProfile.KVBytesPerTokenF16 = 1024
	m.Fingerprint.Size = 3 << 30
	run("reference_exceeds_job_budget")
	m.Fingerprint.Size = 100 << 20
	mem.Available = 2 << 30
	run("insufficient_ram_for_job_budget")
	mem = nil
	run("ram_unknown")
	limits.MemoryMiB = 0
	run("invalid_limits")
}
