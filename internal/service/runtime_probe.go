package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/resource"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/toolchain"
	"aigateway/internal/toolpolicy"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"time"
)

// ProbeRuntimeVersion is local-operator-only; it is deliberately not exposed
// through the agent MCP or HTTP API. The operator must trust the binary and
// adjacent DLLs. A successful version probe does not qualify inference.
func ProbeRuntimeVersion(ctx context.Context, configPath, id, expectedSHA string, confirmed bool, progress func(modelinspect.InspectionProgress)) (modelregistry.VersionEvidence, error) {
	var v modelregistry.VersionEvidence
	if !confirmed {
		return v, fmt.Errorf("explicit trust confirmation required")
	}
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return v, fmt.Errorf("runtime version probe requires Windows x64")
	}
	if err := ctx.Err(); err != nil {
		return v, err
	}
	err := withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		r, err := modelregistry.OpenRuntimes(dir)
		if err != nil {
			return err
		}
		entry, ok := r.Find(id)
		if !ok || !currentPlatform(entry) || entry.Family != "llama.cpp" {
			return fmt.Errorf("select a registered local llama.cpp runtime")
		}
		if expectedSHA == "" || entry.Fingerprint.SHA256 != expectedSHA {
			return fmt.Errorf("confirmed SHA-256 does not match the current runtime registration")
		}
		limits := toolpolicy.Effective(cfg.ToolLimits)
		if err = limits.Validate(); err != nil {
			return err
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		err = c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			definite := true
			opErr = modelregistry.WithRuntimeArtifact(taskCtx, entry, func() error {
				// Use a fresh physical RAM sample immediately before dispatch.
				mem := telemetry.ReadHostMemory()
				if mem == nil || !probeMemoryFits(mem, cfg.HostRAMFloorMiB, limits.MemoryMiB) {
					return core.ErrHostRAM
				}
				if progress != nil {
					progress(modelinspect.InspectionProgress{Phase: "runtime_version", Bytes: 0, Total: 1})
				}
				start := time.Now()
				result, terminal := toolchain.ProbeLlamaVersion(taskCtx, entry.Path, filepath.Join(filepath.Dir(dir), "gateway-work"), limits)
				definite = terminal
				if result.Error != "" {
					return fmt.Errorf("runtime probe: %s", result.Error)
				}
				v = versionObservation(entry.Fingerprint, limits, result, time.Now().UTC(), time.Since(start))
				return nil
			}, progress)
			if opErr != nil {
				return definite
			}
			if opErr = taskCtx.Err(); opErr != nil {
				return true
			}
			_, opErr = r.RecordVersionProbe(id, v)
			return !errors.Is(opErr, modelregistry.ErrPublicationUnknown)
		})
		if err != nil {
			if opErr != nil {
				return fmt.Errorf("%w: %v", err, opErr)
			}
			return err
		}
		return opErr
	})
	if err != nil {
		return modelregistry.VersionEvidence{}, err
	}
	return v, nil
}

func versionObservation(fp modelinspect.Fingerprint, limits toolpolicy.Limits, r toolchain.Result, at time.Time, elapsed time.Duration) modelregistry.VersionEvidence {
	v := modelregistry.VersionEvidence{Revision: modelregistry.VersionProbeRevision, ObservedAt: at, Binary: fp, ExitCode: r.ExitCode, OutputTruncated: r.Truncated, DurationMS: uint64(max(0, elapsed.Milliseconds())), Limits: limits}
	if r.Job != nil && r.Job.PeakJobMemoryBytes != nil {
		v.PeakJobCommitBytes = *r.Job.PeakJobMemoryBytes
	}
	switch {
	case r.ExitCode != 0:
		v.Status = "exit_failed"
	case r.Truncated:
		v.Status = "output_truncated"
	default:
		v.ReportedVersion = modelregistry.ReportedLlamaVersion(r.Output)
		v.Status = "version_unrecognized"
		if v.ReportedVersion != "" {
			v.Status = "version_reported"
		}
	}
	return v
}

func probeMemoryFits(mem *telemetry.Memory, floor, limit uint32) bool {
	if mem == nil {
		return false
	}
	p := resource.Pool(&resource.MemoryObservation{Total: mem.Total, Free: mem.Available}, uint64(floor)<<20)
	return p.Known && p.Available >= uint64(limit)<<20
}
