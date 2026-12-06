//go:build windows

package service

import (
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelregistry"
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Native acceptance fixture only. This is not llama.cpp and the resulting
// evidence must never be treated as a model execution test.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("version: 1234 (abcdef12)")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func TestRuntimeVersionNativeFixture(t *testing.T) {
	cfg, _, _ := registryFixture(t)
	if !probeMemoryFits(telemetry.ReadHostMemory(), 0, toolpolicy.Default().MemoryMiB) {
		t.Skip("insufficient available RAM for native diagnostic")
	}
	path, _ := runtimeFixture(t, filepath.Dir(cfg))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := RegisterRuntime(ctx, cfg, path, "llama.cpp", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ProbeRuntimeVersion(ctx, cfg, r.ID, "", true, nil); err == nil {
		t.Fatal("missing trust fingerprint accepted")
	}
	v, err := ProbeRuntimeVersion(ctx, cfg, r.ID, r.Fingerprint.SHA256, true, nil)
	if err != nil || v.Status != "version_reported" || v.ReportedVersion != "1234 (abcdef12)" {
		t.Fatal(v, err)
	}
	list, err := ListRuntimes(cfg)
	if err != nil || len(list.Catalog.Runtimes) != 1 || list.Catalog.Runtimes[0].Qualification != "not_tested" || list.Catalog.Runtimes[0].VersionProbe.Revision != modelregistry.VersionProbeRevision {
		t.Fatal(list, err)
	}
}
