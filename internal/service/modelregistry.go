package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ModelCatalog struct {
	Catalog          modelregistry.Snapshot `json:"catalog"`
	RecoveryRequired bool                   `json:"recovery_required"`
	Status           string                 `json:"status"`
}
type ModelVerification struct {
	ID                   string                   `json:"id"`
	Status               string                   `json:"status"`
	Observed             modelinspect.Fingerprint `json:"observed"`
	Cached               *modelregistry.Entry     `json:"cached_inspection,omitempty"`
	RuntimeQualification string                   `json:"runtime_qualification"`
}

func stateLocation(configPath string) (config.Config, string, error) {
	p, err := filepath.Abs(configPath)
	if err != nil {
		return config.Config{}, "", err
	}
	// First-run catalog inventory does not require an inference endpoint.
	// Only an absent configuration is allowed; corrupt/unreadable config fails.
	if _, err = os.Lstat(p); os.IsNotExist(err) {
		parent, e := filepath.EvalSymlinks(filepath.Dir(p))
		if e != nil {
			return config.Config{}, "", e
		}
		return config.Config{}, filepath.Join(parent, "gateway-state"), nil
	} else if err != nil {
		return config.Config{}, "", err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return config.Config{}, "", err
	}
	cfg, err := config.Read(p)
	return cfg, filepath.Join(filepath.Dir(p), "gateway-state"), err
}

func withOfflineStateView(configPath string, fn func(bool, string) error) error {
	_, dir, err := stateLocation(configPath)
	if err != nil {
		return err
	}
	return checkpoint.View(dir, func(dirty bool) error { return fn(dirty, dir) })
}

// Mutations hold the checkpoint owner lock and use the offline Core.
func withOfflineModelState(configPath string, fn func(*checkpoint.Store, bool, config.Config, string) error) error {
	cfg, dir, e := stateLocation(configPath)
	if e != nil {
		return e
	}
	s, dirty, e := checkpoint.Open(dir)
	if e != nil {
		return fmt.Errorf("остановите локальный API: %w", e)
	}
	defer s.Close()
	return fn(s, dirty, cfg, dir)
}
func withModelRegistry(configPath string, fn func(*checkpoint.Store, bool, config.Config, *modelregistry.Registry) error) error {
	return withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		reg, e := modelregistry.Open(dir)
		if e != nil {
			return e
		}
		return fn(s, dirty, cfg, reg)
	})
}
func ListModels(configPath string) (ModelCatalog, error) {
	var v ModelCatalog
	e := withOfflineStateView(configPath, func(dirty bool, dir string) error {
		r, err := modelregistry.Open(dir)
		if err != nil {
			return err
		}
		v = ModelCatalog{r.Snapshot(), dirty, "historical_not_revalidated"}
		return nil
	})
	return v, e
}
func RegisterModel(ctx context.Context, configPath, path, expected string, progress func(modelinspect.InspectionProgress)) (modelregistry.Entry, error) {
	var entry modelregistry.Entry
	if e := ctx.Err(); e != nil {
		return entry, e
	}
	path = filepath.Clean(path)
	if e := modelinspect.ValidateRegistryPath(path); e != nil {
		return entry, e
	}
	expected = strings.ToLower(strings.TrimSpace(expected))
	e := withModelRegistry(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, r *modelregistry.Registry) error {
		if e := r.CanRegister(path); e != nil {
			return e
		}
		if old, ok := r.ByPath(path); ok && expected == "" {
			expected = old.ExpectedSHA256
		}
		if expected != "" {
			if len(expected) != 64 || strings.Trim(expected, "0123456789abcdef") != "" || !strings.EqualFold(filepath.Ext(path), ".omodel") {
				return fmt.Errorf("ожидался SHA-256 для .omodel")
			}
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		e := c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			report, fp, err := modelinspect.InspectFingerprint(taskCtx, path, expected, progress)
			if err != nil {
				opErr = err
				return true
			}
			if err = taskCtx.Err(); err != nil {
				opErr = err
				return true
			}
			// Publication is inside the journaled task. A write failure may be
			// ambiguous; do not mark it as a definitive successful settlement.
			entry, opErr = r.Upsert(path, expected, fp, report)
			return !errors.Is(opErr, modelregistry.ErrPublicationUnknown)
		})
		if e != nil {
			if opErr != nil {
				return fmt.Errorf("%w: %v", e, opErr)
			}
			return e
		}
		return opErr
	})
	if e != nil {
		return modelregistry.Entry{}, e
	}
	return entry, nil
}

// VerifyModel performs a full SHA-256 read under admission, not a cheap stat.
// A match makes the historical structural summary reusable only at this
// observation; it grants no load permission and says nothing about runtime.
func VerifyModel(ctx context.Context, configPath, id string, progress func(modelinspect.InspectionProgress)) (ModelVerification, error) {
	var v ModelVerification
	if e := ctx.Err(); e != nil {
		return v, e
	}
	e := withModelRegistry(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, r *modelregistry.Registry) error {
		entry, ok := r.Find(id)
		if !ok {
			return fmt.Errorf("модель не зарегистрирована")
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var opErr error
		e := c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
			var fp modelinspect.Fingerprint
			fp, opErr = modelinspect.FingerprintModel(taskCtx, entry.Path, progress)
			if opErr != nil {
				return true
			}
			v = ModelVerification{ID: id, Observed: fp, Status: "content_changed", RuntimeQualification: "not_tested"}
			if fp == entry.Fingerprint {
				if entry.ParserRevision != modelregistry.ParserRevision {
					v.Status = "parser_changed"
				} else {
					v.Status = "content_match"
					v.Cached = &entry
				}
			}
			return true
		})
		if e != nil {
			return e
		}
		return opErr
	})
	if e != nil {
		return ModelVerification{}, e
	}
	return v, nil
}
