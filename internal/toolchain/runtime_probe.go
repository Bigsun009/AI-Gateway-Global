package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProbeLlamaVersion uses the same bounded Job Object executor as SDK probes.
// This is an explicit trusted local executable operation, not a sandbox.
// It accepts no model path, server flags or arbitrary user arguments.
// definite is false when process termination cannot be established.
func ProbeLlamaVersion(ctx context.Context, path, workParent string, limits toolpolicy.Limits) (r Result, definite bool) {
	p := Probe{Name: "llama.cpp --version", Path: filepath.Base(path), Args: []string{"--version"}}
	fail := func(err error) (Result, bool) { return errorResult(p, err), true }
	if !supported() {
		return fail(fmt.Errorf("runtime version probe requires Windows"))
	}
	if err := limits.Validate(); err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsAbs(workParent) || filepath.Clean(workParent) != workParent {
		return fail(fmt.Errorf("absolute local paths required"))
	}
	if err := os.MkdirAll(workParent, 0700); err != nil {
		return fail(err)
	}
	resolved, err := filepath.EvalSymlinks(workParent)
	if err != nil || !strings.EqualFold(resolved, workParent) {
		return fail(fmt.Errorf("probe workspace must not redirect"))
	}
	// Bound enumeration even when the shared diagnostic directory contains
	// unexpectedly many entries. Do not retain an unbounded directory listing.
	f, err := os.Open(workParent)
	if err != nil {
		return fail(err)
	}
	stale, visited := 0, 0
	for {
		entries, readErr := f.ReadDir(64)
		for _, e := range entries {
			visited++
			if strings.HasPrefix(e.Name(), "runtime-probe-") {
				stale++
			}
		}
		if stale >= 3 || visited > 4096 {
			f.Close()
			return fail(fmt.Errorf("runtime probe workspace limit reached; inspect gateway-work"))
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close()
			return fail(readErr)
		}
		if err := ctx.Err(); err != nil {
			f.Close()
			return fail(err)
		}
	}
	if err = f.Close(); err != nil {
		return fail(err)
	}
	work, err := os.MkdirTemp(workParent, "runtime-probe-")
	if err != nil {
		return fail(err)
	}
	// Retain ambiguous workspaces, never delete an existing user's directory.
	definite = true
	defer func() {
		if definite {
			if err := os.RemoveAll(work); err != nil && r.Error == "" {
				r.Error = fmt.Sprintf("probe workspace cleanup failed: %v", err)
			}
		}
	}()
	systemRoot := os.Getenv("SystemRoot")
	if !filepath.IsAbs(systemRoot) {
		return fail(fmt.Errorf("SystemRoot unavailable"))
	}
	root := filepath.Dir(path)
	env := []string{"SystemRoot=" + systemRoot, "WINDIR=" + systemRoot, "PATH=" + root + ";" + filepath.Join(systemRoot, "System32") + ";" + systemRoot, "TEMP=" + work, "TMP=" + work, "HOME=" + work, "USERPROFILE=" + work, "APPDATA=" + work, "LOCALAPPDATA=" + work}
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	definite = false
	r = runWithLimits(probeCtx, p, root, work, env, limits)
	definite = r.Error == ""
	return r, definite
}
