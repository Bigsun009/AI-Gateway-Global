package main

import (
	"aigateway/internal/devkit"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"time"
)

func runDevKit(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: AI Gateway.exe devkit COMMAND [ARGS]")
	}
	if len(args) == 1 && args[0] == "version" {
		fmt.Println(devkit.Version)
		return nil
	}
	root, e := devkit.Location()
	if e != nil {
		return e
	}
	if (len(args) == 1 || len(args) == 2) && (args[0] == "mcp-config" || args[0] == "mcp-web-config" || args[0] == "mcp-check-config" || args[0] == "mcp-analyze-config") {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		command := []string{"devkit", "mcp"}
		if len(args) == 2 {
			p, e := devkit.ProjectDirectory(root, args[1])
			if e != nil {
				return e
			}
			command = []string{"devkit", "mcp-project", p}
			if args[0] == "mcp-check-config" {
				command = []string{"devkit", "mcp-check", p}
			} else if args[0] == "mcp-web-config" {
				command = []string{"devkit", "mcp-web", p}
			} else if _, e := devkit.Project(root, p); e == nil && args[0] == "mcp-config" {
				command = []string{"devkit", "mcp-build", p}
			}
		}
		if (args[0] == "mcp-web-config" || args[0] == "mcp-check-config" || args[0] == "mcp-analyze-config") && len(args) != 2 {
			return fmt.Errorf("project directory required")
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"mcpServers": map[string]any{"ai-devkit": map[string]any{"command": exe, "args": command}}})
	}
	if len(args) == 1 {
		switch args[0] {
		case "mcp":
			return devkit.MCP(os.Stdin, os.Stdout, root)
		case "recommendations":
			r, e := devkit.Recommendations(root, []string{"*"})
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "research-status":
			r, e := devkit.ResearchStatus(root)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "research-list":
			r, e := devkit.ReadResearch(root)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "research-enable", "research-disable":
			return devkit.SetResearch(root, args[0] == "research-enable")
		case "research-refresh":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			return devkit.RefreshResearch(ctx, root)
		case "stack":
			r, e := devkit.Stack(root)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "versions":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			r, e := devkit.Versions(ctx, root)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "inventory":
			r, e := devkit.Inventory(root)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		}
	}
	if len(args) == 2 {
		switch args[0] {
		case "plan":
			r, e := devkit.Plan(root, args[1])
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "analyze":
			r, e := devkit.Analyze(root, args[1])
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(r)
		case "mcp-project", "mcp-web", "mcp-check":
			p, e := devkit.ProjectDirectory(root, args[1])
			if e != nil {
				return e
			}
			if args[0] == "mcp-check" {
				return devkit.MCPCheck(os.Stdin, os.Stdout, root, p)
			}
			if args[0] == "mcp-web" {
				return devkit.MCPWeb(os.Stdin, os.Stdout, root, p)
			}
			return devkit.MCPAnalyze(os.Stdin, os.Stdout, root, p)
		case "ts-check":
			r, e := devkit.CheckTypeScript(root, args[1])
			if er := json.NewEncoder(os.Stdout).Encode(r); er != nil {
				return er
			}
			return e
		case "web-package":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			r, e := devkit.PackageWeb(ctx, root, args[1])
			if er := json.NewEncoder(os.Stdout).Encode(r); er != nil {
				return er
			}
			return e
		}
	}
	if len(args) == 2 && (args[0] == "mcp-build" || args[0] == "go-build") {
		project, e := devkit.Project(root, args[1])
		if e != nil {
			return e
		}
		if args[0] == "mcp-build" {
			return devkit.MCPProject(os.Stdin, os.Stdout, root, project)
		}
		r, e := devkit.Build(root, project)
		if er := json.NewEncoder(os.Stdout).Encode(r); er != nil {
			return er
		}
		return e
	}
	if len(args) == 2 && args[0] == "sdk-path" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
		defer cancel()
		p, e := devkit.ActivePath(ctx, root, args[1])
		if e != nil {
			return e
		}
		fmt.Println(p)
		return nil
	}
	if len(args) == 3 && args[0] == "recommendations-import" {
		return devkit.ImportRecommendations(root, args[1], args[2])
	}
	if len(args) == 3 && (args[0] == "verify" || args[0] == "activate") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
		defer cancel()
		if args[0] == "activate" {
			if e = devkit.Activate(ctx, root, args[1], args[2]); e != nil {
				return e
			}
			fmt.Println("Activated", args[1], args[2])
			return nil
		}
		m, e := devkit.Verify(ctx, root, args[1], args[2])
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}
	return fmt.Errorf("AI Gateway.exe devkit: inventory | versions | stack | recommendations | recommendations-import FILE SHA256 | research-status | research-list | research-enable | research-disable | research-refresh | plan PROFILE | analyze PROJECT | mcp | mcp-project PROJECT | mcp-build PROJECT | mcp-web SITE | mcp-check PROJECT | mcp-config [PROJECT] | mcp-analyze-config PROJECT | mcp-web-config SITE | mcp-check-config PROJECT | ts-check PROJECT | go-build PROJECT | web-package SITE | sdk-path ID | verify ID VERSION | activate ID VERSION | version")
}
