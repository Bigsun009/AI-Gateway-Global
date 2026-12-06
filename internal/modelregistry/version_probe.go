package modelregistry

import (
	"aigateway/internal/modelinspect"
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"time"
)

// VersionEvidence records a bounded process probe, not model inference or
// publisher authentication. It is historical and never authorizes loading.
const VersionProbeRevision = "llama-version-1"

type VersionEvidence struct {
	Revision           string                   `json:"revision"`
	ObservedAt         time.Time                `json:"observed_at"`
	Binary             modelinspect.Fingerprint `json:"binary"`
	Status             string                   `json:"status"`
	ReportedVersion    string                   `json:"reported_version,omitempty"`
	ExitCode           uint32                   `json:"exit_code"`
	OutputTruncated    bool                     `json:"output_truncated"`
	DurationMS         uint64                   `json:"duration_ms"`
	PeakJobCommitBytes uint64                   `json:"peak_job_commit_bytes,omitempty"`
	Limits             toolpolicy.Limits        `json:"limits"`
}

// llama.cpp reports e.g. 'version: 1234 (abcdef12)'. Accept a narrow
// self-reported banner; never persist arbitrary output or environment paths.
var llamaVersion = regexp.MustCompile(`(?m)^\s*version:[ \t]+([bB]?[0-9]{1,12}(?:[ \t]+\([0-9a-fA-F]{7,64}\))?)[ \t]*\r?$`)

func ReportedLlamaVersion(output string) string {
	m := llamaVersion.FindStringSubmatch(output)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}
func validVersionEvidence(e RuntimeEntry) bool {
	v := e.VersionProbe
	if v == (VersionEvidence{}) {
		return true
	}
	if e.Family != "llama.cpp" || e.Platform != "windows/amd64" || v.Revision != VersionProbeRevision || v.Binary != e.Fingerprint || v.ObservedAt.IsZero() || v.ObservedAt.Before(e.ObservedAt) || v.DurationMS > 60000 || v.Limits.Validate() != nil {
		return false
	}
	switch v.Status {
	case "version_reported":
		return v.ExitCode == 0 && !v.OutputTruncated && v.ReportedVersion != "" && ReportedLlamaVersion("version: "+v.ReportedVersion) == v.ReportedVersion
	case "version_unrecognized":
		return v.ExitCode == 0 && !v.OutputTruncated && v.ReportedVersion == ""
	case "exit_failed":
		return v.ExitCode != 0 && v.ReportedVersion == ""
	case "output_truncated":
		return v.ExitCode == 0 && v.OutputTruncated && v.ReportedVersion == ""
	}
	return false
}

// WithRuntimeArtifact requires a fresh complete fingerprint match before and
// after the fixed diagnostic action; no execution is admitted here.
func WithRuntimeArtifact(ctx context.Context, e RuntimeEntry, action func() error, progress func(modelinspect.InspectionProgress)) error {
	if !validRuntime(e) || e.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return fmt.Errorf("invalid runtime identity")
	}
	return modelinspect.WithVerifiedLocalArtifact(ctx, e.Path, e.Fingerprint, MaxRuntimeBinaryBytes, func(r io.ReaderAt, n int64) error { return nativeHeader(r, n, e.Platform) }, action, progress)
}

const runtimeProbeFile = "runtime-probes.v1.json"
const maxRuntimeProbeCatalogBytes = 256 << 10

type runtimeProbeRecord struct {
	ID           string          `json:"id"`
	RegisteredAt time.Time       `json:"registered_at"`
	Evidence     VersionEvidence `json:"evidence"`
}
type runtimeProbeSnapshot struct {
	Version int                  `json:"version"`
	Records []runtimeProbeRecord `json:"records"`
}

// Keep the original strict runtimes.v1.json schema unchanged so older builds
// can still read registrations. Historical probes have a separate checksum
// envelope and are reused only for the exact registration and fingerprint.
func withoutVersionEvidence(s RuntimeSnapshot) RuntimeSnapshot {
	s.Runtimes = append([]RuntimeEntry{}, s.Runtimes...)
	for i := range s.Runtimes {
		s.Runtimes[i].VersionProbe = VersionEvidence{}
	}
	return s
}
func validateProbeSnapshot(s runtimeProbeSnapshot) error {
	if s.Version != 1 || s.Records == nil || len(s.Records) > MaxRuntimes {
		return fmt.Errorf("invalid runtime probe catalog")
	}
	seen := map[string]bool{}
	for _, r := range s.Records {
		v := r.Evidence
		if !hexID(r.ID, 16) || seen[r.ID] || r.RegisteredAt.IsZero() || v == (VersionEvidence{}) || !hexID(v.Binary.SHA256, 32) || v.Binary.Size <= 0 || v.Binary.Size > MaxRuntimeBinaryBytes || !validVersionEvidence(RuntimeEntry{Family: "llama.cpp", Platform: "windows/amd64", Fingerprint: v.Binary, ObservedAt: r.RegisteredAt, VersionProbe: v}) {
			return fmt.Errorf("invalid runtime probe record")
		}
		seen[r.ID] = true
	}
	return nil
}
func (r *RuntimeRegistry) loadVersionProbes() error {
	r.probes = runtimeProbeSnapshot{1, []runtimeProbeRecord{}}
	if err := readCatalog(r.dir, runtimeProbeFile, maxRuntimeProbeCatalogBytes, &r.probes); err != nil {
		return err
	}
	if err := validateProbeSnapshot(r.probes); err != nil {
		return err
	}
	for i := range r.data.Runtimes {
		e := &r.data.Runtimes[i]
		if e.VersionProbe != (VersionEvidence{}) {
			return fmt.Errorf("unexpected evidence in legacy runtime catalog")
		}
		for _, p := range r.probes.Records {
			if e.ID == p.ID && e.ObservedAt.Equal(p.RegisteredAt) && e.Fingerprint == p.Evidence.Binary && e.Platform == "windows/amd64" && e.Family == "llama.cpp" {
				e.VersionProbe = p.Evidence
				break
			}
		}
	}
	return nil
}
func (r *RuntimeRegistry) RecordVersionProbe(id string, v VersionEvidence) (RuntimeEntry, error) {
	if r.failed {
		return RuntimeEntry{}, fmt.Errorf("runtime catalog requires reopening")
	}
	e, ok := r.Find(id)
	if !ok || v == (VersionEvidence{}) {
		return RuntimeEntry{}, fmt.Errorf("invalid runtime version evidence")
	}
	if !e.VersionProbe.ObservedAt.IsZero() && v.ObservedAt.Before(e.VersionProbe.ObservedAt) {
		return RuntimeEntry{}, fmt.Errorf("older runtime version evidence")
	}
	e.VersionProbe = v
	if !validRuntime(e) {
		return RuntimeEntry{}, fmt.Errorf("invalid runtime version evidence")
	}
	// Drop only obsolete internal evidence, not registrations or user files.
	next := runtimeProbeSnapshot{1, []runtimeProbeRecord{}}
	for _, p := range r.probes.Records {
		current, exists := r.Find(p.ID)
		if p.ID != id && exists && current.ObservedAt.Equal(p.RegisteredAt) && current.Fingerprint == p.Evidence.Binary {
			next.Records = append(next.Records, p)
		}
	}
	next.Records = append(next.Records, runtimeProbeRecord{id, e.ObservedAt, v})
	if err := validateProbeSnapshot(next); err != nil {
		return RuntimeEntry{}, err
	}
	if err := saveCatalog(r.dir, runtimeProbeFile, "runtime-probes.v1.tmp", maxRuntimeProbeCatalogBytes, next); err != nil {
		r.failed = true
		return RuntimeEntry{}, err
	}
	r.probes = next
	for i := range r.data.Runtimes {
		if r.data.Runtimes[i].ID == id {
			r.data.Runtimes[i] = e
			break
		}
	}
	return e, nil
}
