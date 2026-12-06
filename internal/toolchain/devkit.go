package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// DevKitGoBuild reuses the suspended Windows Job Object executor. Arguments
// are fixed by the controller, never supplied by an agent. This is not a sandbox.
func DevKitGoBuild(ctx context.Context, sdk, project, work string) Result {
	p := Probe{Name: "Go build", Path: "go/bin/go.exe", Args: []string{"build", "-mod=vendor", "-p=2", "-trimpath", "-buildvcs=false", "-o", filepath.Join(work, "application.exe"), "."}}
	if !supported() {
		return errorResult(p, fmt.Errorf("Windows required"))
	}
	sys := os.Getenv("SystemRoot")
	if !filepath.IsAbs(sys) {
		return errorResult(p, fmt.Errorf("SystemRoot unavailable"))
	}
	for _, d := range []string{"temp", "cache", "modules", "gopath", "appdata", "localappdata"} {
		if e := os.Mkdir(filepath.Join(work, d), 0700); e != nil {
			return errorResult(p, e)
		}
	}
	w := func(s string) string { return filepath.Join(work, s) }
	env := []string{"SystemRoot=" + sys, "WINDIR=" + sys, "PATH=" + filepath.Join(sdk, "go", "bin") + ";" + filepath.Join(sys, "System32"), "COMSPEC=" + filepath.Join(sys, "System32", "cmd.exe"), "HOME=" + work, "USERPROFILE=" + work, "APPDATA=" + w("appdata"), "LOCALAPPDATA=" + w("localappdata"), "TEMP=" + w("temp"), "TMP=" + w("temp"), "GOROOT=" + filepath.Join(sdk, "go"), "GOCACHE=" + w("cache"), "GOMODCACHE=" + w("modules"), "GOPATH=" + w("gopath"), "GOENV=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOFLAGS=", "GOVCS=*:off", "GOTELEMETRY=off", "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64", "GOAMD64=v1", "GOMAXPROCS=2", "GO111MODULE=on"}
	sort.Strings(env)
	return runWithLimits(ctx, p, sdk, project, env, toolpolicy.Default())
}

// DevKitTypeScriptCheck invokes the pinned compiler through the same Job
// Object executor. No npm, package scripts, emitting, or agent arguments.
func DevKitTypeScriptCheck(ctx context.Context, node, compiler, project, work string) Result {
	p := Probe{Name: "TypeScript check", Path: "node.exe", Args: []string{compiler, "--project", filepath.Join(project, "tsconfig.json"), "--noEmit", "--incremental", "false", "--pretty", "false"}}
	if !supported() {
		return errorResult(p, fmt.Errorf("Windows required"))
	}
	sys := os.Getenv("SystemRoot")
	if !filepath.IsAbs(sys) {
		return errorResult(p, fmt.Errorf("SystemRoot unavailable"))
	}
	for _, d := range []string{"temp", "appdata", "localappdata"} {
		if e := os.Mkdir(filepath.Join(work, d), 0700); e != nil {
			return errorResult(p, e)
		}
	}
	env := []string{"SystemRoot=" + sys, "WINDIR=" + sys, "PATH=" + node + ";" + filepath.Join(sys, "System32"), "HOME=" + work, "USERPROFILE=" + work, "APPDATA=" + filepath.Join(work, "appdata"), "LOCALAPPDATA=" + filepath.Join(work, "localappdata"), "TEMP=" + filepath.Join(work, "temp"), "TMP=" + filepath.Join(work, "temp"), "NO_COLOR=1"}
	sort.Strings(env)
	return runWithLimits(ctx, p, node, project, env, toolpolicy.Default())
}
