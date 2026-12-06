package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/diagnostics"
	"aigateway/internal/stackholon"
	"aigateway/internal/toolchain"
	"aigateway/internal/toolpolicy"
	"context"
	"errors"
	"path/filepath"
)

// Smoke holds the same ownership lock as the HTTP service. Never reset a dirty
// checkpoint to run tools, and never run beside a serving Core in this folder.
func Smoke(ctx context.Context, configPath, override string, progress func(int, int, string)) toolchain.SmokeReport {
	fail := func(s string) toolchain.SmokeReport {
		return toolchain.SmokeReport{Issue: s, Results: []toolchain.Result{}}
	}
	p, e := filepath.Abs(configPath)
	if e != nil {
		return fail(e.Error())
	}
	p, e = filepath.EvalSymlinks(p)
	if e != nil {
		return fail("Сохраните конфигурацию и проверьте завершение внешних задач: " + e.Error())
	}
	cfg, e := config.Read(p)
	if e != nil {
		return fail(e.Error())
	}
	limits := toolpolicy.Effective(cfg.ToolLimits)
	dir := filepath.Dir(p)
	root, e := diagnostics.Root(p, override)
	if e != nil {
		return fail(e.Error())
	}
	s, dirty, e := checkpoint.Open(filepath.Join(dir, "gateway-state"))
	if e != nil {
		return fail("Остановите локальный API: " + e.Error())
	}
	defer s.Close()
	if dirty {
		return fail("Допуск не подтверждён: проверьте внешние задачи, восстановите допуск в GUI и остановите API штатно.")
	}
	c := core.NewOfflineToolCoreWithPolicy(s, dirty, cfg.HostRAMFloorMiB)
	var report toolchain.SmokeReport
	observed, publish := holdToolCompletion(progress)
	e = c.RunToolTask(ctx, func(taskCtx context.Context) bool {
		var definite bool
		report, definite = stackholon.SmokeCheckedWithLimits(taskCtx, root, filepath.Join(dir, "gateway-work"), limits, observed)
		return definite
	})
	if e != nil {
		issue := "Диагностика не подтверждена: " + e.Error()
		// Only provisional error text; do not publish a terminal success or
		// tool output if durable settlement failed.
		if errors.Is(e, core.ErrUncertain) {
			detail := report.Issue
			if detail == "" {
				for _, r := range report.Results {
					if r.Error != "" {
						detail = r.Name + ": " + r.Error
						break
					}
				}
			}
			if detail != "" {
				issue += ". Причина: " + detail
			}
		}
		return fail(issue)
	}
	if report.Passed {
		publish()
	}
	return report
}

// The terminal progress label is part of successful publication too. The
// holon calls progress serially; no extra worker or buffer is needed.
func holdToolCompletion(progress func(int, int, string)) (func(int, int, string), func()) {
	if progress == nil {
		return nil, func() {}
	}
	var completed bool
	var total int
	var name string
	return func(n, limit int, label string) {
			if n == limit {
				completed = true
				total = limit
				name = label
				return
			}
			progress(n, limit, label)
		}, func() {
			if completed {
				completed = false
				progress(total, total, name)
			}
		}
}
