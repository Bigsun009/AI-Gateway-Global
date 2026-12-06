package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/durable"
	"aigateway/internal/modelinspect"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const modelDirectoryFile = "models-location.txt"

// A connection is published only after a successful bounded inventory. The
// existing checkpoint owner and Core admission protect the local read path.
func ModelDirectory(ctx context.Context, configPath, path string) (modelinspect.DirectoryCatalog, error) {
	var r modelinspect.DirectoryCatalog
	e := withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, dir string) error {
		loc := filepath.Join(dir, modelDirectoryFile)
		explicit := path != ""
		if !explicit {
			st, e := os.Lstat(loc)
			if os.IsNotExist(e) {
				return nil
			}
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() {
				return fmt.Errorf("недопустимый файл каталога моделей")
			}
			f, e := os.Open(loc)
			if e != nil {
				return e
			}
			b, e := io.ReadAll(io.LimitReader(f, 4098))
			f.Close()
			if e != nil {
				return e
			}
			if len(b) > 4097 {
				return fmt.Errorf("путь каталога превышает лимит")
			}
			path = strings.TrimSuffix(string(b), "\n")
		}
		if len(path) > 4096 {
			return fmt.Errorf("путь каталога превышает лимит")
		}
		if e := modelinspect.ValidateModelDirectory(path); e != nil {
			return e
		}
		c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
		var scanErr error
		e := c.RunModelInspection(ctx, func(q context.Context) bool { r, scanErr = modelinspect.DiscoverDirectory(q, path); return true })
		if e != nil {
			return e
		}
		if scanErr != nil {
			return scanErr
		}
		if !explicit {
			return nil
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		f, e := os.CreateTemp(dir, ".models-location-*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		_, e = f.WriteString(path + "\n")
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e == nil {
			e = ce
		}
		if e != nil {
			return e
		}
		if e = durable.ReplaceFile(f.Name(), loc); e != nil {
			return e
		}
		return durable.SyncDir(dir)
	})
	return r, e
}

// ConfirmOfflineModelIdle is the existing Core recovery transition, invoked
// only on explicit operator confirmation via the private GUI channel. It does
// not infer a clean state from a missing provider or a failed inspection.
func ConfirmOfflineModelIdle(configPath string) error {
	return withOfflineModelState(configPath, func(s *checkpoint.Store, dirty bool, cfg config.Config, _ string) error {
		if !dirty {
			return nil
		}
		return core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB).Recover()
	})
}
func PlanLocalModels(configPath string, ids []string, ram, contextTokens uint64) (core.ModelPlan, error) {
	cfg, _, e := stateLocation(configPath)
	if e != nil {
		return core.ModelPlan{}, e
	}
	r, e := ListModels(configPath)
	if e != nil {
		return core.ModelPlan{}, e
	}
	if r.RecoveryRequired {
		return core.ModelPlan{}, fmt.Errorf("требуется подтверждение завершения прежних заданий")
	}
	return core.PlanModelsContext(r.Catalog, ids, ram, uint64(cfg.HostRAMFloorMiB)<<20, contextTokens)
}

// PlanLocalModelsObserved is read-only and reuses the established registry owner
// and recovery gate. RAM and GPU observations are not admission grants.
func PlanLocalModelsObserved(configPath string, ids []string, ram *telemetry.Memory, gpuView gpu.Snapshot, contextTokens uint64) (core.ModelPlan, error) {
	cfg, _, e := stateLocation(configPath)
	if e != nil {
		return core.ModelPlan{}, e
	}
	r, e := ListModels(configPath)
	if e != nil {
		return core.ModelPlan{}, e
	}
	if r.RecoveryRequired {
		return core.ModelPlan{}, fmt.Errorf("требуется подтверждение завершения прежних заданий")
	}
	return core.PlanModelsObserved(r.Catalog, ids, ram, gpuView, uint64(cfg.HostRAMFloorMiB)<<20, contextTokens)
}
