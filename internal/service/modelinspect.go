package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/modelinspect"
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// InspectModel is a local operator command, never exposed via HTTP/MCP. It
// owns the same checkpoint lock as the service and tool holon. Synchronous
// read-only parser work has no external process or side effect after return.
func InspectModel(ctx context.Context, configPath, path, expected string, progress func(modelinspect.InspectionProgress)) (modelinspect.Inspection, error) {
	if e := ctx.Err(); e != nil {
		return modelinspect.Inspection{}, e
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !filepath.IsAbs(path) || (ext != ".gguf" && ext != ".omodel") {
		return modelinspect.Inspection{}, fmt.Errorf("требуется абсолютный путь к GGUF или .omodel")
	}
	p, e := filepath.Abs(configPath)
	if e != nil {
		return modelinspect.Inspection{}, e
	}
	p, e = filepath.EvalSymlinks(p)
	if e != nil {
		return modelinspect.Inspection{}, e
	}
	cfg, e := config.Read(p)
	if e != nil {
		return modelinspect.Inspection{}, e
	}
	s, dirty, e := checkpoint.Open(filepath.Join(filepath.Dir(p), "gateway-state"))
	if e != nil {
		return modelinspect.Inspection{}, fmt.Errorf("остановите локальный API: %w", e)
	}
	defer s.Close()
	c := core.NewOfflineModelCore(s, dirty, cfg.HostRAMFloorMiB)
	var result modelinspect.Inspection
	var parseErr error
	e = c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
		result, parseErr = modelinspect.InspectModelFile(taskCtx, path, expected, progress)
		return true // synchronous read-only parser has definitively returned
	})
	if e != nil {
		return modelinspect.Inspection{}, e
	}
	if parseErr != nil {
		return modelinspect.Inspection{}, parseErr
	}
	return result, nil
}
