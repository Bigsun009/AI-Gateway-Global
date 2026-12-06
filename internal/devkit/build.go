package devkit

import (
	"aigateway/internal/toolchain"
	"context"
	"debug/pe"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Project is operator-selected at process startup, not accepted from MCP.
func Project(root, path string) (string, error) {
	p, e := ProjectDirectory(root, path)
	if e != nil {
		return "", e
	}
	if e = regular(filepath.Join(p, "go.mod")); e != nil {
		return "", fmt.Errorf("project must contain a regular go.mod: %w", e)
	}
	return p, nil
}

type BuildReport struct {
	Result    toolchain.Result `json:"result"`
	Artifact  string           `json:"artifact,omitempty"`
	Workspace string           `json:"workspace,omitempty"`
}

func Build(root, project string) (report BuildReport, err error) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return report, fmt.Errorf("Windows x64 required")
	}
	project, e := Project(root, project)
	if e != nil {
		return report, e
	}
	// Persistent lock intentionally survives abrupt process termination. No
	// auto-retry or recovery from an unconfirmed external operation.
	lock, e := statePath(root, "build.lock")
	if e != nil {
		return report, e
	}
	if e = os.Mkdir(lock, 0700); e != nil {
		return report, fmt.Errorf("build lock unavailable: %w", e)
	}
	release := true
	defer func() {
		if release {
			if e := os.Remove(lock); e != nil && err == nil {
				err = e
			}
		}
	}()
	base, e := componentDir(root, "go")
	if e != nil {
		return report, e
	}
	b, e := read(filepath.Join(base, "active.txt"), 128)
	if e != nil {
		return report, e
	}
	ver := strings.TrimSpace(string(b))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m, actual, e := verifiedPath(ctx, root, "go", ver, false, false)
	if e != nil {
		return report, e
	}
	if m.Entry != "go/bin/go.exe" {
		return report, fmt.Errorf("unsupported Go component layout")
	}
	work, e := newWorkspace(root)
	if e != nil {
		return report, e
	}
	report.Workspace = work
	release = false
	report.Result = toolchain.DevKitGoBuild(ctx, actual, project, work)
	// A job accounting record is required before another build can start.
	if report.Result.Error != "" || report.Result.Job == nil || report.Result.Job.Accounting == nil {
		return report, fmt.Errorf("build outcome not confirmed; inspect build.lock and workspace before recovery")
	}
	release = true
	for _, d := range []string{"temp", "cache", "modules", "gopath", "appdata", "localappdata"} {
		if e = os.RemoveAll(filepath.Join(work, d)); e != nil {
			return report, e
		}
	}
	if report.Result.ExitCode != 0 {
		return report, fmt.Errorf("Go build failed: exit %d", report.Result.ExitCode)
	}
	artifact := filepath.Join(work, "application.exe")
	if e = regular(artifact); e != nil {
		return report, e
	}
	obj, e := pe.Open(artifact)
	if e != nil {
		return report, fmt.Errorf("not a Windows executable: %w", e)
	}
	defer obj.Close()
	if obj.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || obj.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 || obj.Characteristics&pe.IMAGE_FILE_DLL != 0 {
		return report, fmt.Errorf("expected Windows x64 executable")
	}
	report.Artifact = artifact
	return report, nil
}
