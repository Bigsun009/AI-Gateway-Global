package devkit

import (
	"aigateway/internal/toolchain"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// CheckTypeScript uses only explicit operator permission, verified active
// SDKs and a fixed tsconfig.json. The trusted project may import external
// paths through tsconfig; Job Objects are not a filesystem sandbox.
func CheckTypeScript(root, project string) (report BuildReport, err error) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return report, fmt.Errorf("Windows x64 required")
	}
	p, e := ProjectDirectory(root, project)
	if e != nil {
		return report, e
	}
	if e = regular(filepath.Join(p, "tsconfig.json")); e != nil {
		return report, fmt.Errorf("tsconfig.json required: %w", e)
	}
	lock, e := statePath(root, "build.lock")
	if e != nil {
		return report, e
	}
	if e = os.Mkdir(lock, 0700); e != nil {
		return report, fmt.Errorf("DevKit busy or recovery required: %w", e)
	}
	release := true
	defer func() {
		if release {
			if e := os.Remove(lock); e != nil && err == nil {
				err = e
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	node, e := activePath(ctx, root, "node", false)
	if e != nil {
		return report, e
	}
	ts, e := activePath(ctx, root, "typescript", false)
	if e != nil {
		return report, e
	}
	if filepath.Base(node) != "node.exe" || filepath.Base(ts) != "tsc.js" || filepath.Base(filepath.Dir(ts)) != "lib" {
		return report, fmt.Errorf("unsupported Node or TypeScript layout")
	}
	work, e := newWorkspace(root)
	if e != nil {
		return report, e
	}
	report.Workspace = work
	release = false
	report.Result = toolchain.DevKitTypeScriptCheck(ctx, filepath.Dir(node), ts, p, work)
	if report.Result.Error != "" || report.Result.Job == nil || report.Result.Job.Accounting == nil {
		return report, fmt.Errorf("check outcome not confirmed; inspect build.lock and workspace before recovery")
	}
	release = true
	for _, d := range []string{"temp", "appdata", "localappdata"} {
		if e = os.RemoveAll(filepath.Join(work, d)); e != nil {
			return report, e
		}
	}
	if report.Result.ExitCode != 0 {
		return report, fmt.Errorf("TypeScript check failed: exit %d", report.Result.ExitCode)
	}
	return report, nil
}
