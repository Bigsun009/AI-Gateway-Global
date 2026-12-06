package main

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/components"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/devkit"
	"aigateway/internal/modelinspect"
	"aigateway/internal/release"
	"aigateway/internal/service"
	"aigateway/internal/workspace"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"
)

const version = release.Version

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--gpu-probe" {
		if gpu.Run(os.Stdin) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--gui" {
		if guiChild(version) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--stack-holon" {
		os.Exit(1)
	}
	if len(os.Args) == 1 && desktopSupported() {
		if err := desktopRun(version); err != nil {
			desktopError(err)
			os.Exit(1)
		}
		return
	}
	attachConsole()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) >= 2 && os.Args[1] == "devkit" {
		return runDevKit(os.Args[2:])
	}
	if len(os.Args) >= 2 && os.Args[1] == "mcp-client" {
		return runMCPClient(os.Args[2:])
	}
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version)
		return nil
	}
	if len(os.Args) == 4 && os.Args[1] == "migrate-config" {
		if e := config.MigrateV2(os.Args[2], os.Args[3]); e != nil {
			return e
		}
		fmt.Println("Создан новый конфиг v2. Исходный v1 сохранён.")
		return nil
	}
	// Explicit offline rollback: only a pristine, clean v2 migration.
	if len(os.Args) == 4 && os.Args[1] == "rollback-checkpoint" && os.Args[3] == "--confirmed-idle" {
		path, e := filepath.Abs(os.Args[2])
		if e != nil {
			return e
		}
		path, e = filepath.EvalSymlinks(path)
		if e != nil {
			return e
		}
		if e = checkpoint.RollbackV1(filepath.Join(filepath.Dir(path), "gateway-state")); e != nil {
			return e
		}
		fmt.Println("Восстановлен исходный idle checkpoint v1; журнал v2 не содержал операций.")
		return nil
	}
	// Offline engineering fallback: only explicit project operations, no agent dispatch.
	if len(os.Args) >= 3 {
		var cmd workspace.Command
		switch os.Args[1] {
		case "projects":
			if len(os.Args) == 3 {
				cmd.Op = workspace.CatalogView
			}
		case "project-register", "project-create":
			if len(os.Args) == 5 {
				cmd = workspace.Command{Op: workspace.RegisterProject, Name: os.Args[3], Path: os.Args[4]}
				if os.Args[1] == "project-create" {
					cmd.Op = workspace.CreateProject
				}
			}
		case "workspace-root":
			if len(os.Args) == 4 {
				cmd = workspace.Command{Op: workspace.SetManagedRoot, Path: os.Args[3]}
			}
		case "workspace-root-clear":
			if len(os.Args) == 4 && os.Args[3] == "--confirmed" {
				cmd = workspace.Command{Op: workspace.ClearManagedRoot}
			}
		case "workspace-import":
			if len(os.Args) == 5 {
				cmd = workspace.Command{Op: workspace.ImportAttachment, ID: os.Args[3], Path: os.Args[4]}
			}
		case "project-select":
			if len(os.Args) == 4 {
				cmd = workspace.Command{Op: workspace.SelectProject, ID: os.Args[3]}
			}
		}
		if cmd.Op != "" {
			r, e := service.OfflineProjects(os.Args[2], cmd)
			if e != nil {
				return e
			}
			if cmd.Op == workspace.ImportAttachment {
				return printJSON(map[string]string{"path": r.Text})
			}
			return printJSON(r.Catalog)
		}
	}
	if len(os.Args) == 3 && os.Args[1] == "runtimes" {
		r, e := service.ListRuntimes(os.Args[2])
		if e != nil {
			return e
		}
		return printJSON(r)
	}
	if (len(os.Args) == 5 || len(os.Args) == 6) && os.Args[1] == "runtime-register" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		expected := ""
		if len(os.Args) == 6 {
			expected = os.Args[5]
		}
		r, e := service.RegisterRuntime(ctx, os.Args[2], os.Args[4], os.Args[3], expected, modelProgress())
		if e != nil {
			return e
		}
		return printJSON(r)
	}
	if len(os.Args) == 4 && os.Args[1] == "runtime-verify" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		r, e := service.VerifyRuntime(ctx, os.Args[2], os.Args[3], modelProgress())
		if e != nil {
			return e
		}
		if e = printJSON(r); e != nil {
			return e
		}
		if r.Status != "content_match" {
			return fmt.Errorf("исполняемый компонент изменился")
		}
		return nil
	}
	if len(os.Args) == 6 && os.Args[1] == "runtime-probe-version" && os.Args[5] == "--confirmed-trusted" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		v, err := service.ProbeRuntimeVersion(ctx, os.Args[2], os.Args[3], os.Args[4], true, modelProgress())
		if err != nil {
			return err
		}
		if err = printJSON(v); err != nil {
			return err
		}
		if v.Status != "version_reported" {
			return fmt.Errorf("runtime version was not confirmed")
		}
		return nil
	}
	if len(os.Args) == 5 && os.Args[1] == "runtime-match" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		r, e := service.MatchRuntime(ctx, os.Args[2], os.Args[3], os.Args[4], modelProgress())
		if e != nil {
			return e
		}
		if e = printJSON(r); e != nil {
			return e
		}
		if r.Status != "candidate_match_unqualified" {
			return fmt.Errorf("соответствие кандидатов не подтверждено")
		}
		return nil
	}
	if len(os.Args) == 3 && os.Args[1] == "models" {
		r, e := service.ListModels(os.Args[2])
		if e != nil {
			return e
		}
		return printJSON(r)
	}
	if len(os.Args) == 4 && os.Args[1] == "model-verify" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		r, e := service.VerifyModel(ctx, os.Args[2], os.Args[3], modelProgress())
		if e != nil {
			return e
		}
		if e = printJSON(r); e != nil {
			return e
		}
		if r.Status != "content_match" {
			return fmt.Errorf("сохранённый отчёт неактуален; требуется повторная регистрация")
		}
		return nil
	}
	if (len(os.Args) == 4 || len(os.Args) == 5) && (os.Args[1] == "model-inspect" || os.Args[1] == "model-register") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		expected := ""
		if len(os.Args) == 5 {
			expected = os.Args[4]
		}
		if os.Args[1] == "model-register" {
			r, e := service.RegisterModel(ctx, os.Args[2], os.Args[3], expected, modelProgress())
			if e != nil {
				return e
			}
			return printJSON(r)
		}
		r, e := service.InspectModel(ctx, os.Args[2], os.Args[3], expected, modelProgress())
		if e != nil {
			return e
		}
		report := r.Report()
		if e = printJSON(report); e != nil {
			return e
		}
		if !report.Accepted() {
			return fmt.Errorf("проверка выявила недопустимую структуру, целостность или несоответствие ожидаемому SHA-256")
		}
		return nil
	}
	if len(os.Args) == 2 && os.Args[1] == "gpu-info" {
		return printJSON(gpu.New().Sample(context.Background()))
	}
	if len(os.Args) == 2 && os.Args[1] == "discover" {
		return printJSON(components.Discover())
	}
	if (len(os.Args) == 2 || len(os.Args) == 3) && os.Args[1] == "devkit-location" {
		if len(os.Args) == 3 {
			if _, err := devkit.Connect(context.Background(), os.Args[2]); err != nil {
				return err
			}
		}
		root, err := devkit.Location()
		if err != nil {
			return fmt.Errorf("%s: %w; укажите папку через devkit-location", root, err)
		}
		return printJSON(map[string]string{"root": root})
	}
	if len(os.Args) == 2 && os.Args[1] == "devkit-status" {
		return printJSON(devkit.InspectConnection(context.Background()))
	}
	if len(os.Args) == 3 && os.Args[1] == "devkit-deploy" {
		root, e := devkit.Root()
		if e != nil {
			return e
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return devkit.DeployAdjacent(ctx, filepath.Dir(root), os.Args[2], func(s string) { fmt.Fprintln(os.Stdout, s) })
	}
	if len(os.Args) == 2 && os.Args[1] == "devkit-check" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
		defer cancel()
		r, err := devkit.CheckInstalled(ctx, func(done, total int, id string) {
			fmt.Fprintf(os.Stderr, "%d/%d %s\n", done, total, id)
		})
		if err != nil {
			return err
		}
		if err = printJSON(r); err != nil {
			return err
		}
		if !r.Passed {
			return fmt.Errorf("проверка DevKit выявила ошибки")
		}
		return nil
	}
	if len(os.Args) == 2 && os.Args[1] == "devkit-inventory" {
		r, e := devkit.Query(context.Background())
		if e != nil {
			return e
		}
		return printJSON(r)
	}
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "seal-toolchain", "verify-toolchain", "smoke-toolchain", "inventory":
			return fmt.Errorf("MSYS2 отключён; используйте devkit-inventory")
		}
	}
	if !(len(os.Args) == 3 && (os.Args[1] == "serve" || os.Args[1] == "doctor") || len(os.Args) == 4 && (os.Args[1] == "inspect-run" || os.Args[1] == "prepare")) {
		fmt.Println("AI Gateway", version, "\nAI-Gateway.exe doctor gateway.cfg\nAI-Gateway.exe devkit-inventory\nAI-Gateway.exe devkit-status\nAI-Gateway.exe devkit-check\nAI-Gateway.exe devkit COMMAND [ARGS]\nAI-Gateway.exe devkit-location [ABSOLUTE_DIRECTORY]\nAI-Gateway.exe devkit-deploy SHA256\nAI-Gateway.exe discover\nAI-Gateway.exe gpu-info\nAI-Gateway.exe model-inspect gateway.cfg ABSOLUTE_MODEL_PATH [EXPECTED_SHA256]\nAI-Gateway.exe model-register gateway.cfg ABSOLUTE_MODEL_PATH [EXPECTED_SHA256]\nAI-Gateway.exe models gateway.cfg\nAI-Gateway.exe model-verify gateway.cfg MODEL_ID\nAI-Gateway.exe runtimes gateway.cfg\nAI-Gateway.exe runtime-register gateway.cfg FAMILY ABSOLUTE_EXE_PATH [EXPECTED_SHA256]\nAI-Gateway.exe runtime-verify gateway.cfg RUNTIME_ID\nAI-Gateway.exe runtime-probe-version gateway.cfg RUNTIME_ID SHA256 --confirmed-trusted\nAI-Gateway.exe runtime-match gateway.cfg MODEL_ID RUNTIME_ID\nAI-Gateway.exe projects gateway.cfg\nAI-Gateway.exe project-register gateway.cfg NAME ABSOLUTE_PATH\nAI-Gateway.exe project-create gateway.cfg NAME ABSOLUTE_PATH\nAI-Gateway.exe project-select gateway.cfg ID\nAI-Gateway.exe workspace-root gateway.cfg ABSOLUTE_PATH\nAI-Gateway.exe workspace-import gateway.cfg ID ABSOLUTE_FILE_PATH\nAI-Gateway.exe workspace-root-clear gateway.cfg --confirmed\nAI-Gateway.exe prepare gateway.example.cfg gateway.cfg\nAI-Gateway.exe inspect-run gateway.cfg run_ID\nAI-Gateway.exe serve gateway.cfg\nAI-Gateway.exe migrate-config gateway.cfg gateway.v2.cfg\nAI-Gateway.exe rollback-checkpoint gateway.cfg --confirmed-idle\nAI-Gateway.exe mcp-client list URL|devkit\nAI-Gateway.exe mcp-client call URL|devkit TOOL ARGUMENTS.json\nAI-Gateway.exe version")
		return nil
	}
	cfg, err := config.Load(os.Args[2])
	if err != nil {
		return err
	}
	c := core.New(cfg)
	if os.Args[1] == "doctor" || os.Args[1] == "inspect-run" || os.Args[1] == "prepare" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if os.Args[1] == "inspect-run" {
			v, err := c.InspectRun(ctx, os.Args[3])
			if err != nil {
				return err
			}
			return printJSON(v)
		}
		if os.Args[1] == "prepare" {
			report := c.Inspect(ctx)
			prepared, err := core.PrepareConfig(cfg.Config, report)
			if err != nil {
				_ = printJSON(report)
				return err
			}
			if _, err = config.Resolve(prepared); err != nil {
				return err
			}
			if err = config.WriteNew(os.Args[3], prepared); err != nil {
				return err
			}
			fmt.Println("Created configuration:", os.Args[3])
			return nil
		}
		a := c.Inspect(ctx)
		b, er := devkit.Query(ctx)
		issue := ""
		if er != nil {
			issue = er.Error()
		}
		v := struct {
			API         core.Inspection `json:"api"`
			DevKit      devkit.Report   `json:"devkit"`
			DevKitIssue string          `json:"devkit_issue,omitempty"`
		}{a, b, issue}
		if err = printJSON(v); err != nil {
			return err
		}
		if !a.CatalogsReady || er != nil {
			return fmt.Errorf("diagnostic checks failed")
		}
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	srv, err := service.Open(os.Args[2], cfg)
	if err != nil {
		return err
	}
	fmt.Printf("AI Gateway %s listening on %s\n", version, cfg.Listen)
	return srv.Run(ctx)
}

func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func modelProgress() func(modelinspect.InspectionProgress) {
	var last time.Time
	var phase string
	labels := map[string]string{"container_initial": "первичный SHA-256 контейнера", "payload_hash": "SHA-256 и CRC компонентов", "container_final": "повторный SHA-256 контейнера", "registry_initial": "первичный SHA-256 файла", "registry_final": "повторный SHA-256 файла", "registry_verify": "проверка SHA-256 зарегистрированного файла", "runtime_initial": "первичный SHA-256 рантайма", "runtime_final": "повторный SHA-256 рантайма"}
	return func(p modelinspect.InspectionProgress) {
		if p.Phase == "runtime_version" {
			fmt.Fprintln(os.Stderr, "Running the runtime version probe…")
			phase = p.Phase
			last = time.Now()
			return
		}
		now := time.Now()
		if p.Phase != phase || now.Sub(last) >= time.Second || p.Bytes == p.Total {
			fmt.Fprintf(os.Stderr, "Проверка (%s): %d / %d байт\n", labels[p.Phase], p.Bytes, p.Total)
			last = now
			phase = p.Phase
		}
	}
}
