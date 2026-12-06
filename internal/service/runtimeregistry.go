package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/toolpolicy"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

type RuntimeCatalog struct {
	Catalog          modelregistry.RuntimeSnapshot `json:"catalog"`
	RecoveryRequired bool                          `json:"recovery_required"`
	Status           string                        `json:"status"`
}
type RuntimeVerification struct {
	ID            string                   `json:"id"`
	Status        string                   `json:"status"`
	Observed      modelinspect.Fingerprint `json:"observed"`
	Qualification string                   `json:"qualification"`
}
type RuntimeMatch struct {
	ProbePreflight  *core.ProbePreflight     `json:"probe_preflight,omitempty"`
	ModelID         string                   `json:"model_id"`
	RuntimeID       string                   `json:"runtime_id"`
	Status          string                   `json:"status"`
	ModelCandidate  string                   `json:"model_candidate"`
	RuntimeFamily   string                   `json:"declared_runtime_family"`
	ModelObserved   modelinspect.Fingerprint `json:"model_observed"`
	RuntimeObserved modelinspect.Fingerprint `json:"runtime_observed"`
	Qualification   string                   `json:"qualification"`
	LaunchAllowed   bool                     `json:"launch_allowed"`
	MemoryEstimate  string                   `json:"memory_estimate"`
}

func ListRuntimes(configPath string) (RuntimeCatalog, error) {
	var v RuntimeCatalog
	e := withOfflineStateView(configPath, func(dirty bool, dir string) error {
		r, e := modelregistry.OpenRuntimes(dir)
		if e != nil {
			return e
		}
		v = RuntimeCatalog{r.Snapshot(), dirty, "historical_not_revalidated"}
		return nil
	})
	return v, e
}
func RegisterRuntime(ctx context.Context, configPath, path, family, expected string, progress func(modelinspect.InspectionProgress)) (modelregistry.RuntimeEntry, error) {
	var entry modelregistry.RuntimeEntry
	if e := ctx.Err(); e != nil {
		return entry, e
	}
	path = filepath.Clean(path)
	expected = strings.ToLower(strings.TrimSpace(expected))
	e := withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		r, e := modelregistry.OpenRuntimes(dir)
		if e != nil {
			return e
		}
		pin, e := r.Prepare(path, family, expected)
		if e != nil {
			return e
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		e = c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			fp, err := modelregistry.ObserveRuntime(taskCtx, path, progress)
			if err != nil {
				opErr = err
				return true
			}
			if opErr = taskCtx.Err(); opErr != nil {
				return true
			}
			entry, opErr = r.Upsert(path, family, pin, fp)
			return !errors.Is(opErr, modelregistry.ErrPublicationUnknown)
		})
		if e != nil {
			return e
		}
		return opErr
	})
	if e != nil {
		return modelregistry.RuntimeEntry{}, e
	}
	return entry, nil
}
func currentPlatform(e modelregistry.RuntimeEntry) bool {
	return e.Platform == runtime.GOOS+"/"+runtime.GOARCH
}
func VerifyRuntime(ctx context.Context, configPath, id string, progress func(modelinspect.InspectionProgress)) (RuntimeVerification, error) {
	var v RuntimeVerification
	if e := ctx.Err(); e != nil {
		return v, e
	}
	e := withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		r, e := modelregistry.OpenRuntimes(dir)
		if e != nil {
			return e
		}
		entry, ok := r.Find(id)
		if !ok || !currentPlatform(entry) {
			return fmt.Errorf("рантайм не зарегистрирован для текущей платформы")
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		e = c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			fp, err := modelregistry.ObserveRuntime(taskCtx, entry.Path, progress)
			opErr = err
			if err != nil {
				return true
			}
			v = RuntimeVerification{id, "content_changed", fp, "not_tested"}
			if fp == entry.Fingerprint {
				v.Status = "content_match"
			}
			return true
		})
		if e != nil {
			return e
		}
		return opErr
	})
	if e != nil {
		return RuntimeVerification{}, e
	}
	return v, nil
}

// MatchRuntime is a local advisory observation of two files. No process starts,
// no model weights are loaded, and the observation is not a launch certificate.
func MatchRuntime(ctx context.Context, configPath, modelID, runtimeID string, progress func(modelinspect.InspectionProgress)) (RuntimeMatch, error) {
	var v RuntimeMatch
	if e := ctx.Err(); e != nil {
		return v, e
	}
	e := withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		models, e := modelregistry.Open(dir)
		if e != nil {
			return e
		}
		runtimes, e := modelregistry.OpenRuntimes(dir)
		if e != nil {
			return e
		}
		m, mok := models.Find(modelID)
		r, rok := runtimes.Find(runtimeID)
		if !mok || !rok || !currentPlatform(r) {
			return fmt.Errorf("модель или рантайм текущей платформы не зарегистрированы")
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		e = c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			v = RuntimeMatch{ModelID: m.ID, RuntimeID: r.ID, ModelCandidate: m.Summary.RuntimeCandidate, RuntimeFamily: r.Family, Qualification: "not_tested", MemoryEstimate: "unknown"}
			v.ModelObserved, opErr = modelinspect.FingerprintModel(taskCtx, m.Path, progress)
			if opErr != nil {
				return true
			}
			if v.ModelObserved != m.Fingerprint {
				v.Status = "model_content_changed"
				return true
			}
			if m.ParserRevision != modelregistry.ParserRevision {
				v.Status = "model_parser_changed"
				return true
			}
			v.RuntimeObserved, opErr = modelregistry.ObserveRuntime(taskCtx, r.Path, progress)
			if opErr != nil {
				return true
			}
			if v.RuntimeObserved != r.Fingerprint {
				v.Status = "runtime_content_changed"
				return true
			}
			if opErr = taskCtx.Err(); opErr != nil {
				return true
			}
			switch {
			case !modelregistry.KnownRuntime(m.Summary.RuntimeCandidate):
				v.Status = "unknown_candidate"
			case m.Summary.RuntimeCandidate != r.Family:
				v.Status = "declared_family_mismatch"
			default:
				v.Status = "candidate_match_unqualified"
				p := core.AssessModelProbe(m, r, telemetry.ReadHostMemory(), uint64(cfg.HostRAMFloorMiB)<<20, toolpolicy.Effective(cfg.ToolLimits))
				v.ProbePreflight = &p
			}
			return true
		})
		if e != nil {
			return e
		}
		return opErr
	})
	if e != nil {
		return RuntimeMatch{}, e
	}
	return v, nil
}
